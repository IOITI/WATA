// Package editor shows config.json and changes it, for the Configuration page and the others that set a part of it.
//
// Secrets are shown masked. What the page may not change is always taken from the file: when a change is saved as when an
// older version is put back, so that nothing sent by a browser can replace it. The services read the configuration at their
// start: a change applies the next time each of them starts. Each save keeps the version it replaces, and is written down key
// by key in a journal beside the file, from which the console tells what each service still runs with.
package editor

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	mostBackups = 20
	mostSaves   = 1000 // written down: the oldest are dropped past it
)

// Editor is that of one file.
type Editor struct {
	Path string
	// Checks are those of the sections that the services' shared one leaves alone: said here, rather than found by a service
	// that stays idle.
	Checks []func(*config.Config) error
	Log    *slog.Logger

	saving sync.Mutex
}

// file is the configuration as it is on the disk.
type file struct {
	config   *pyjson.Object
	content  []byte
	revision string // the sha256 of the file
}

func (e *Editor) read() (*file, error) {
	content, err := os.ReadFile(e.Path)
	if err != nil {
		return nil, err
	}
	config, err := object(content)
	if err != nil {
		return nil, err
	}
	return &file{config, content, revisionOf(content)}, nil
}

func object(content []byte) (*pyjson.Object, error) {
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, err
	}
	config, is := value.(*pyjson.Object)
	if !is {
		return nil, errors.New("the configuration is no JSON object")
	}
	return config, nil
}

func revisionOf(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// ModifiedAt is when the file was last written.
func (e *Editor) ModifiedAt() (time.Time, error) {
	about, err := os.Stat(e.Path)
	if err != nil {
		return time.Time{}, err
	}
	return about.ModTime(), nil
}

// Load is the configuration as the page is given it: its secrets masked, its revision, and what may be changed.
func (e *Editor) Load() (*pyjson.Object, error) {
	file, err := e.read()
	if err != nil {
		return nil, err
	}
	return pyjson.Obj(
		"config", Masked(file.config), "revision", file.revision, "editable_paths", editable, "protected_paths", protected,
	), nil
}

// candidate is what a save would write.
type candidate struct {
	*file

	before *file
}

// candidate merges what was sent in the file and has the services' own checks look at the whole.
func (e *Editor) candidate(sent *pyjson.Object, puttingBack bool) (*candidate, error) {
	before, err := e.read()
	if err != nil {
		return nil, err
	}
	merged, err := object(before.content) // the same again: what is merged must not change what it is compared with
	if err != nil {
		return nil, err
	}
	if err := merge(merged, before.config, sent, puttingBack); err != nil {
		return nil, err
	}
	content, err := pyjson.Marshal(merged, pyjson.Style{Indent: 2})
	if err != nil {
		return nil, err
	}
	content = append(content, '\n')
	checked, err := config.Parse(content)
	for _, check := range append(slices.Clip(e.Checks), checkOwn) {
		if err == nil {
			err = check(checked)
		}
	}
	if err != nil {
		return nil, invalid(err)
	}
	written, err := object(content)
	if err != nil {
		return nil, err
	}
	return &candidate{&file{written, content, revisionOf(content)}, before}, nil
}

// invalid is what the page is told of a configuration that a check refuses: its sentence, or the error it stopped on for a
// shape it does not even look at.
func invalid(err error) error {
	var crash *config.Crash
	if errors.As(err, &crash) {
		return refuse.Invalidf("Invalid configuration structure: %s(%s)", crash.Kind, pytext.Repr(crash.Said))
	}
	return refuse.Invalidf("%s", err)
}

// Preview says what a save would change, checked as a save is: each parameter, the services that must start again for it, the
// pages and the runs that read it, and what works against what, the indices a signal rule is live on included.
func (e *Editor) Preview(sent *pyjson.Object, live []string) (*pyjson.Object, error) {
	next, err := e.candidate(sent, false)
	if err != nil {
		return nil, err
	}
	changes := next.changes()
	warnings := []*pyjson.Object{}
	for _, one := range catalog.Warnings(next.config, live) {
		if one.SaidFor(changes) {
			warnings = append(warnings, one.Object())
		}
	}
	return pyjson.Obj("changes", objects(changes), "impact", catalog.ImpactOf(changes).Object(), "warnings", warnings), nil
}

func (c *candidate) changes() []catalog.Change {
	return catalog.Changes(Masked(c.before.config), Masked(c.config))
}

// As a list read back from JSON, so that what takes a preview or a save in this process reads it (pyjson's List).
func objects(changes []catalog.Change) []any {
	all := make([]any, len(changes))
	for i, one := range changes {
		all[i] = one.Object()
	}
	return all
}

// Saved is what a save did.
type Saved struct {
	Revision string
	Backup   string // the name of the version it replaced
	Restored string // that of the version it put back
	Changes  []catalog.Change
	Impact   catalog.Impact
}

// Object is how it is given.
func (s *Saved) Object() *pyjson.Object {
	object := pyjson.Obj("revision", s.Revision, "backup", s.Backup)
	if s.Restored != "" {
		object.Set("restored", s.Restored)
	}
	return object.Set("changes", objects(s.Changes)).Set("impact", s.Impact.Object())
}

// Save writes what was sent, if the file is still the one it was made from. by is who saves, "" for nobody known; as, what
// the journal says of it ("saved" for the page's own).
func (e *Editor) Save(sent *pyjson.Object, revision, by, as string) (*Saved, error) {
	e.saving.Lock()
	defer e.saving.Unlock()
	next, err := e.candidate(sent, false)
	if err != nil {
		return nil, err
	}
	backup, err := e.install(next, revision)
	if err != nil {
		return nil, err
	}
	e.Log.Info("Configuration saved, previous version kept as " + backup)
	return e.saved(next, backup, by, as), nil
}

func (e *Editor) saved(next *candidate, backup, by, as string) *Saved {
	changes := next.changes()
	e.writeDown(as, by, next, changes)
	return &Saved{Revision: next.revision, Backup: filepath.Base(backup), Changes: changes, Impact: catalog.ImpactOf(changes)}
}

// install makes a candidate the configuration, keeps the file it replaces, and gives the path of that.
func (e *Editor) install(next *candidate, revision string) (string, error) {
	if next.before.revision != revision {
		return "", refuse.NotPossiblef("The configuration file changed on the server since it was loaded")
	}
	path, err := e.beside(next.content)
	if err != nil {
		return "", err
	}
	backup, err := e.backUp()
	if err == nil {
		err = asTheOneBefore(path, e.Path)
	}
	if err == nil {
		err = os.Rename(path, e.Path)
	}
	if err != nil {
		return "", errors.Join(err, os.Remove(path))
	}
	return backup, e.prune()
}

// beside writes the candidate next to the configuration, on the same disk, so that it takes its place at once.
func (e *Editor) beside(content []byte) (string, error) {
	var drawn [8]byte
	_, _ = rand.Read(drawn[:])
	path := filepath.Join(filepath.Dir(e.Path), ".config.candidate-"+hex.EncodeToString(drawn[:])+".json")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, err = file.Write(content)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return "", errors.Join(err, os.Remove(path))
	}
	return path, nil
}

func asTheOneBefore(path, before string) error {
	about, err := os.Stat(before)
	if err != nil {
		return err
	}
	return os.Chmod(path, about.Mode().Perm())
}

// stamp is how a backup's name says when it was made.
const stamp = "20060102-150405"

// backUp copies the configuration under a name that is not taken, so that two saves in a second keep both versions.
func (e *Editor) backUp() (string, error) {
	content, err := os.ReadFile(e.Path)
	if err != nil {
		return "", err
	}
	about, err := os.Stat(e.Path)
	if err != nil {
		return "", err
	}
	for moment := time.Now(); ; moment = moment.Add(time.Second) {
		path := e.Path + ".bak-" + moment.Format(stamp)
		if _, err := os.Stat(path); err == nil {
			continue
		}
		if err := os.WriteFile(path, content, about.Mode().Perm()); err != nil {
			return "", err
		}
		// Made by a process whose umask may take some of its rights off.
		return path, errors.Join(os.Chmod(path, about.Mode().Perm()), os.Chtimes(path, about.ModTime(), about.ModTime()))
	}
}

// backups are the names of those kept beside the configuration, the oldest first: their moment sorts them.
func (e *Editor) backups() ([]string, error) {
	entries, err := os.ReadDir(filepath.Dir(e.Path))
	if err != nil {
		return nil, err
	}
	a := regexp.MustCompile(`^` + regexp.QuoteMeta(filepath.Base(e.Path)) + `\.bak-\d{8}-\d{6}$`)
	var names []string
	for _, one := range entries {
		if a.MatchString(one.Name()) {
			names = append(names, one.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

func (e *Editor) prune() error {
	names, err := e.backups()
	if err != nil {
		return err
	}
	for _, name := range names[:max(0, len(names)-mostBackups)] {
		if err := os.Remove(filepath.Join(filepath.Dir(e.Path), name)); err != nil {
			return err
		}
	}
	return nil
}

// Backups are the versions kept, the newest first.
func (e *Editor) Backups() ([]*pyjson.Object, error) {
	names, err := e.backups()
	if err != nil {
		return nil, err
	}
	kept := make([]*pyjson.Object, 0, len(names))
	for _, name := range slices.Backward(names) {
		about, err := os.Stat(filepath.Join(filepath.Dir(e.Path), name))
		if err != nil {
			return nil, err
		}
		made, err := madeAt(name)
		if err != nil {
			return nil, err
		}
		kept = append(kept, pyjson.Obj("name", name, "created_at", pytime.ISO(made.UTC()), "size", about.Size()))
	}
	return kept, nil
}

// madeAt is when a backup was made, to the second: it holds the configuration as it was just before.
func madeAt(name string) (time.Time, error) {
	return time.ParseInLocation(stamp, name[len(name)-len(stamp):], time.Local)
}

// AsOf is the configuration as it was at a moment, its secrets in it, and whether it is the file still: what a service that
// started then runs with. nil when that version is not kept: the file was changed on the server since, or saved too often.
func (e *Editor) AsOf(moment time.Time) (config *pyjson.Object, current bool) {
	if written, err := e.ModifiedAt(); err == nil && !written.After(moment) {
		file, err := e.read()
		if err != nil {
			return nil, false
		}
		return file.config, true
	}
	names, err := e.backups()
	if err != nil {
		return nil, false
	}
	for _, name := range slices.Backward(names) {
		// A backup was written when its own file says, and replaced when its name does.
		about, err := os.Stat(filepath.Join(filepath.Dir(e.Path), name))
		if err != nil || about.ModTime().After(moment) {
			continue
		}
		replaced, err := madeAt(name)
		if err != nil || !moment.Before(replaced.Add(time.Second)) {
			return nil, false
		}
		content, err := e.backup(name)
		if err != nil {
			return nil, false
		}
		config, err = object(content)
		if err != nil {
			return nil, false
		}
		return config, false
	}
	return nil, false
}

// backup reads one of them. Only a name of the list is ever joined to the folder.
func (e *Editor) backup(name string) ([]byte, error) {
	names, err := e.backups()
	if err != nil {
		return nil, err
	}
	if !slices.Contains(names, name) {
		return nil, refuse.NotFoundf("Backup not found")
	}
	return os.ReadFile(filepath.Join(filepath.Dir(e.Path), name))
}

// Backup is one of them as the page is given it.
func (e *Editor) Backup(name string) (*pyjson.Object, error) {
	content, err := e.backup(name)
	if err != nil {
		return nil, err
	}
	config, err := object(content)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("name", name, "config", Masked(config)), nil
}

// Restore puts back what the page may change of a backup. As a save, it only touches what the page may change: credentials,
// infrastructure and the console's own settings stay as they are in the file now, whatever the backup holds for them.
func (e *Editor) Restore(name, revision, by string) (*Saved, error) {
	e.saving.Lock()
	defer e.saving.Unlock()
	content, err := e.backup(name)
	if err != nil {
		return nil, err
	}
	read, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, refuse.Invalidf("This backup is not readable: %s", err)
	}
	backup, is := read.(*pyjson.Object)
	if !is {
		return nil, refuse.Invalidf("This backup is no longer a valid configuration: The configuration must be a JSON object")
	}
	next, err := e.candidate(backup, true)
	if refuse.Is(err, refuse.Invalid) {
		return nil, refuse.Invalidf("This backup is no longer a valid configuration: %s", err)
	}
	if err != nil {
		return nil, err
	}
	replaced, err := e.install(next, revision)
	if err != nil {
		return nil, err
	}
	e.Log.Info(fmt.Sprintf("Trading parameters restored from %s, previous version kept as %s", name, replaced))
	saved := e.saved(next, replaced, by, "restored "+name)
	saved.Restored = name
	return saved, nil
}

// sections are those that another page may read and save alone: the price recorder's and the Capital.com feed's.
var sections = []string{"trade.config.price_recorder", "trade.config.capital_feed"}

// Section is one of them as the file has it, nil when it has none, and the revision it was read at.
func (e *Editor) Section(path string) (*pyjson.Object, error) {
	if !slices.Contains(sections, path) {
		return nil, refuse.Invalidf("'%s' cannot be read alone", path)
	}
	file, err := e.read()
	if err != nil {
		return nil, err
	}
	section, _ := at(file.config, path)
	return pyjson.Obj("section", Masked(section), "revision", file.revision), nil
}

// SaveSection replaces one of them, and saves the whole as Save does.
func (e *Editor) SaveSection(path string, value any, revision, by string) (*Saved, error) {
	if !slices.Contains(sections, path) {
		return nil, refuse.Invalidf("'%s' cannot be saved alone", path)
	}
	file, err := e.read()
	if err != nil {
		return nil, err
	}
	if err := put(file.config, path, value); err != nil {
		return nil, err
	}
	return e.Save(file.config, revision, by, "saved "+path)
}

// ── the journal of the saves ──

func (e *Editor) journal() string { return e.Path + ".changes.jsonl" }

// writeDown writes what a save changed, values masked. The save is done, and its backup kept, whatever becomes of its note.
func (e *Editor) writeDown(action, by string, next *candidate, changes []catalog.Change) {
	var who any
	if by != "" {
		who = by
	}
	line, err := pyjson.Marshal(pyjson.Obj(
		"at", pytime.ISO(time.Now().UTC().Truncate(time.Microsecond)), "action", action, "by", who, "revision_before", next.before.revision,
		"revision_after", next.revision, "changes", objects(changes),
	), pyjson.Style{})
	if err == nil {
		err = e.append(line)
	}
	if err != nil {
		e.Log.Warn("Could not write down the configuration's changes: " + err.Error())
	}
}

func (e *Editor) append(line []byte) error {
	content, err := os.ReadFile(e.journal())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	lines := append(pytext.SplitLines(string(content)), string(line))
	lines = lines[max(0, len(lines)-mostSaves):]
	temporary := e.journal() + ".tmp"
	if err := os.WriteFile(temporary, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, e.journal())
}

// History are the saves written down, the newest first. A line that cannot be read is passed over.
func (e *Editor) History(most int) []any {
	saves := []any{}
	content, err := os.ReadFile(e.journal())
	if err != nil {
		return saves
	}
	for _, line := range slices.Backward(pytext.SplitLines(string(bytes.ToValidUTF8(content, nil)))) {
		if len(saves) >= most {
			break
		}
		if save, err := pyjson.UnmarshalString(line); err == nil {
			saves = append(saves, save)
		}
	}
	return saves
}
