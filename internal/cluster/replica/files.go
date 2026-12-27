package replica

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// What is read and written in PostgreSQL's folder. The container writes there too, and this program is root on the host: all of
// it goes through os.Root, which no link leads out of.

const (
	ownFile    = "wata.conf"
	signalFile = "standby.signal"
	included   = "include_if_exists = 'wata.conf'"
)

// position is a place in what PostgreSQL writes down before anything else (its write-ahead log).
type position uint64

func readPosition(text string) (position, error) {
	high, low, is := strings.Cut(text, "/")
	a, err := strconv.ParseUint(high, 16, 32)
	b, wrong := strconv.ParseUint(low, 16, 32)
	if !is || err != nil || wrong != nil {
		return 0, fmt.Errorf("%q is no position in PostgreSQL's log.", text)
	}
	return position(a<<32 | b), nil
}

func (p position) String() string { return fmt.Sprintf("%X/%X", uint64(p)>>32, uint64(p)&0xffffffff) }

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// isCopy says whether a folder of data starts as a copy of another server.
func isCopy(data string) bool { return exists(filepath.Join(data, signalFile)) }

// HasOwn says whether a folder holds the data of a database that is no copy of another one.
func HasOwn(data string) bool { return exists(filepath.Join(data, "PG_VERSION")) && !isCopy(data) }

// put writes a file of the folder whole, its owner the folder's.
func put(data, name, text string) error {
	root, err := os.OpenRoot(data)
	if err != nil {
		return err
	}
	defer root.Close()
	at, err := root.Stat(".")
	if err != nil {
		return err
	}
	part := name + "." + rand.Text()
	file, err := root.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.WriteString(file, text)
	if owner, is := at.Sys().(*syscall.Stat_t); is {
		err = errors.Join(err, file.Chown(int(owner.Uid), int(owner.Gid)))
	}
	if err = errors.Join(err, file.Sync(), file.Close()); err == nil {
		err = root.Rename(part, name)
	}
	if err != nil {
		_ = root.Remove(part)
	}
	return err
}

func readIn(data, name string) (string, error) {
	root, err := os.OpenRoot(data)
	if err != nil {
		return "", err
	}
	defer root.Close()
	text, err := root.ReadFile(name)
	return string(text), err
}

// settings are what the agent sets of PostgreSQL.
type settings struct {
	name  string // this server's
	link  string // the folder of the socket that leads to the leader, as PostgreSQL sees it
	user  string
	waits string // the server each confirmed write waits for
}

func (s settings) text() string {
	names := ""
	if s.waits != "" {
		names = `FIRST 1 ("` + s.waits + `")`
	}
	return fmt.Sprintf(`# Written by watacluster: what is changed here is written over.
wal_level = replica
hot_standby = on
hot_standby_feedback = on
max_slot_wal_keep_size = '4GB'
wal_sender_timeout = '4s'
wal_receiver_timeout = '4s'
wal_receiver_status_interval = '1s'
wal_retrieve_retry_interval = '1s'
synchronous_commit = remote_write
synchronous_standby_names = '%s'
primary_conninfo = 'host=%s user=%s application_name=%s sslmode=disable gssencmode=disable connect_timeout=5'
primary_slot_name = '%s'
`, names, s.link, s.user, s.name, slot(s.name))
}

// slot is what the leader keeps for a server what it has not received yet under.
func slot(name string) string { return "wata_" + strings.ReplaceAll(name, "-", "_") }

// set writes the settings, and says whether they changed.
func (s settings) set(data string) (bool, error) {
	main, err := readIn(data, "postgresql.conf")
	if err != nil {
		return false, err
	}
	text := s.text()
	last, err := readIn(data, ownFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if last == text && strings.Contains(main, included) {
		return false, nil
	}
	if err := put(data, ownFile, text); err != nil {
		return false, err
	}
	if !strings.Contains(main, included) {
		return true, put(data, "postgresql.conf", strings.TrimRight(main, "\n")+"\n\n# WATA on several servers\n"+included+"\n")
	}
	return true, nil
}

// waitsIn reads back which server the writes of a folder's database wait for.
func waitsIn(data string) string {
	text, _ := readIn(data, ownFile)
	_, rest, _ := strings.Cut(text, `synchronous_standby_names = 'FIRST 1 ("`)
	name, _, is := strings.Cut(rest, `")'`)
	if !is {
		return ""
	}
	return name
}

// control is what PostgreSQL 16 says of its data as it stopped (global/pg_control).
type control struct {
	System     uint64   `json:"system"`
	Clean      bool     `json:"-"` // stopped in order, as the database and no copy
	Checkpoint position `json:"checkpoint"`
}

const (
	controlOf16   = 1300
	shutDown      = 1   // DB_SHUTDOWNED
	mostOfARecord = 114 // the record that a stop ends with
)

func controlOf(data string) (c control, err error) {
	text, err := readIn(data, "global/pg_control")
	if err != nil {
		return c, err
	}
	raw := []byte(text)
	if len(raw) < 40 || binary.LittleEndian.Uint32(raw[8:]) != controlOf16 {
		return c, errors.New("The data are not PostgreSQL 16's.")
	}
	return control{System: binary.LittleEndian.Uint64(raw), Clean: binary.LittleEndian.Uint32(raw[16:]) == shutDown,
		Checkpoint: position(binary.LittleEndian.Uint64(raw[32:]))}, nil
}

// all is where a server must have received everything to, once this one stopped.
func (c control) all() position { return c.Checkpoint + mostOfARecord }

// The folders beside the data's.
func (k *Keeper) beside(what string) string { return k.Data + "." + what }

// gave writes down that this database stopped with the next leader holding all of it: it may follow that one as it is.
func (k *Keeper) gave(c control) error {
	text, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return os.WriteFile(k.beside("given"), text, 0o600)
}

// mayFollow says whether the data are those given, untouched since.
func (k *Keeper) mayFollow() bool {
	text, err := os.ReadFile(k.beside("given"))
	var given control
	if err != nil || json.Unmarshal(text, &given) != nil {
		return false
	}
	now, err := controlOf(k.Data)
	return err == nil && now.Clean && now.System == given.System && now.Checkpoint == given.Checkpoint
}

// setAside makes room for a copy. Data that were a database's own are kept, the newest two; a copy is worth nothing.
func (k *Keeper) setAside(now time.Time) error {
	if !exists(k.Data) {
		return nil
	}
	if isCopy(k.Data) {
		if err := os.RemoveAll(k.beside("old")); err != nil {
			return err
		}
		return os.Rename(k.Data, k.beside("old"))
	}
	if err := os.Rename(k.Data, k.beside("before-"+now.UTC().Format("20060102-150405"))); err != nil {
		return err
	}
	kept, err := filepath.Glob(k.beside("before-*"))
	if err != nil {
		return err
	}
	slices.Sort(kept)
	for len(kept) > 2 {
		if err := os.RemoveAll(kept[0]); err != nil {
			return err
		}
		kept = kept[1:]
	}
	return nil
}
