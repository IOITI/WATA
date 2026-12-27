package replica

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/plain"
)

func TestAPosition(t *testing.T) {
	for text, is := range map[string]position{"0/0": 0, "0/3000060": 0x3000060, "1/A": 1<<32 | 10} {
		if at, err := readPosition(text); err != nil || at != is || at.String() != text {
			t.Errorf("%s: %s, %v", text, at, err)
		}
	}
	for _, text := range []string{"", "3", "x/y", "1/123456789"} {
		if _, err := readPosition(text); err == nil {
			t.Errorf("%q is taken", text)
		}
	}
}

func TestTheSettingsAreWrittenOnceAndThroughNoLink(t *testing.T) {
	data, outside := t.TempDir(), filepath.Join(t.TempDir(), "outside")
	for _, at := range []string{filepath.Join(data, "postgresql.conf"), outside} {
		if err := os.WriteFile(at, []byte("a = 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := settings{name: "srv-1", link: "/l", user: "wata", waits: "srv-2"}
	for i, wanted := range []bool{true, false} {
		if changed, err := s.set(data); err != nil || changed != wanted {
			t.Errorf("%d: %t, %v", i, changed, err)
		}
	}
	if waitsIn(data) != "srv-2" {
		t.Errorf("%q", waitsIn(data))
	}
	if s.waits = ""; true {
		if _, err := s.set(data); err != nil || waitsIn(data) != "" {
			t.Errorf("%v", err)
		}
	}
	// The container writes in that folder: a link it left there is replaced, or refused.
	if err := os.Remove(filepath.Join(data, ownFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(data, ownFile)); err != nil {
		t.Fatal(err)
	}
	_, _ = s.set(data)
	if text, _ := os.ReadFile(outside); string(text) != "a = 1\n" {
		t.Errorf("written through a link: %s", text)
	}
	// Nor is a database, whose settings cannot be read, said to wait for nobody any more.
	if err := errors.Join(os.Remove(filepath.Join(data, ownFile)), os.Mkdir(filepath.Join(data, ownFile), 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := WaitForNobody(data); err == nil {
		t.Error("settings that cannot be read are taken for settings that wait for nobody")
	}
	if err := WaitForNobody(t.TempDir()); err != nil {
		t.Errorf("a database that never was one of several: %v", err)
	}
	// One that waits for somebody to write in it would hold the keeper for good.
	if err := errors.Join(os.Remove(filepath.Join(data, "postgresql.conf")), unix.Mkfifo(filepath.Join(data, "postgresql.conf"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.set(data); !errors.Is(err, plain.ErrNot) {
		t.Errorf("a pipe is read: %v", err)
	}
}

// The containers of WATA's programs write in the folder that the data's stands in.
func TestNoLinkLeadsToAnotherFolderOfData(t *testing.T) {
	base := t.TempDir()
	at := func(parts ...string) string { return filepath.Join(append([]string{base}, parts...)...) }
	for _, name := range []string{at("keys", "data", "global"), at("lib", "pg", "real", "global")} {
		if err := errors.Join(os.MkdirAll(name, 0o700), os.WriteFile(filepath.Join(name, "../postgresql.conf"), []byte("a = 1\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	for name, to := range map[string]string{"postgresql": "../keys", "nowhere": "none", "beside": "pg", "pg/data": "real"} {
		if err := os.Symlink(to, at("lib", name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, data := range []string{at("lib", "postgresql", "data"), at("lib", "nowhere", "data"), at("lib", "beside", "data"), at("lib", "pg", "data")} {
		k := &Keeper{Place: Place{Data: data}}
		_, set := settings{name: "srv-1"}.set(data)
		_, read := controlOf(data)
		if !errors.Is(set, plain.ErrNoFolder) || !errors.Is(read, plain.ErrNoFolder) || !errors.Is(put(data, signalFile, ""), plain.ErrNoFolder) {
			t.Errorf("%s: %v, %v", data, set, read)
		}
		if in, err := k.around(); (err == nil) != (data == at("lib", "pg", "data")) {
			t.Errorf("%s: %v", data, err)
		} else if err == nil {
			_ = in.Close()
		}
	}
	if _, err := os.Lstat(at("lib", "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a folder was made behind a link: %v", err)
	}
}

// What the agent remembers of its data is in its own folder: beside the data, a container could have written it, or have left a
// link there to be written through.
func TestWhatIsRememberedOfTheDataIsTheAgentsOwn(t *testing.T) {
	folder, own := t.TempDir(), t.TempDir()
	k := &Keeper{Place: Place{Data: filepath.Join(folder, "data"), Kept: own}}
	raw := make([]byte, 8192)
	binary.LittleEndian.PutUint64(raw, 77)
	binary.LittleEndian.PutUint32(raw[8:], controlOf16)
	binary.LittleEndian.PutUint32(raw[16:], shutDown)
	if err := errors.Join(os.MkdirAll(filepath.Join(k.Data, "global"), 0o700), os.WriteFile(filepath.Join(k.Data, "global/pg_control"), raw, 0o600)); err != nil {
		t.Fatal(err)
	}
	c, err := controlOf(k.Data)
	if err != nil {
		t.Fatal(err)
	}
	text, _ := json.Marshal(c)
	if err := os.WriteFile(k.beside("given"), text, 0o600); err != nil {
		t.Fatal(err)
	}
	if k.mayFollow() {
		t.Error("it believes what anybody may have written")
	}
	if err := k.gave(c); err != nil || !k.mayFollow() {
		t.Errorf("%v", err)
	}
	if text, _ := os.ReadFile(filepath.Join(own, givenFile)); len(text) == 0 {
		t.Error("it is nowhere")
	}
	if err := errors.Join(k.givesNoMore(), k.givesNoMore()); err != nil || k.mayFollow() {
		t.Errorf("%v", err)
	}
}

func TestTheDataOfADatabaseAreKeptAndThoseOfACopyAreNot(t *testing.T) {
	k := &Keeper{Place: Place{Data: filepath.Join(t.TempDir(), "data")}}
	in, err := k.around()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	made := func(copied bool) {
		if err := os.Mkdir(k.Data, 0o700); err != nil {
			t.Fatal(err)
		}
		if copied {
			if err := put(k.Data, signalFile, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := range 4 {
		made(false)
		if err := k.setAside(in, time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	made(true)
	if err := errors.Join(k.setAside(in, time.Now()), k.setAside(in, time.Now())); err != nil { // the second one finds nothing
		t.Fatal(err)
	}
	kept, _ := filepath.Glob(k.Data + ".before-*")
	if len(kept) != 2 || filepath.Base(kept[1]) != "data.before-20260104-000000" || exists(k.Data) || !exists(k.beside("old")) {
		t.Errorf("%v", kept)
	}
}

func TestACopyThatSaysNothingIsNotInStep(t *testing.T) {
	k := &Keeper{Place: Place{Data: t.TempDir()}, replies: map[string]reply{}}
	now := time.Now()
	for _, one := range []struct {
		after time.Duration
		said  string
		is    string
	}{
		{0, "srv-2|0|10:00:00", "srv-2"},
		{1 * time.Second, "srv-2|0|10:00:00", "srv-2"},
		{2 * time.Second, "srv-2|0|10:00:00", ""}, // still connected, and heard of no more
		{3 * time.Second, "srv-2|0|10:00:03", "srv-2"},
		{4 * time.Second, "srv-2|99999999|10:00:04", ""},
		{5 * time.Second, "srv-2 copying|0|10:00:05", ""},
		{6 * time.Second, "", ""},
	} {
		k.facts.Follower = ""
		if k.hears(one.said, now.Add(one.after)); k.facts.Follower != one.is {
			t.Errorf("after %s: %q, not %q", one.after, k.facts.Follower, one.is)
		}
	}
}

// PostgreSQL says that a copy streams as soon as it was let in: one that asks for what the leader has no more is let in each
// second, and refused.
func TestACopyThatIsRefusedReceivesNothing(t *testing.T) {
	type look struct {
		after    time.Duration
		receiver string
		replayed string
	}
	for _, one := range []struct {
		what   string
		looks  []look
		well   time.Duration // when it last received
		steady bool
	}{
		{"nothing at all", []look{{1, "", "0/1"}, {9, "", "0/1"}}, 0, false},
		{"let in, and refused each time", []look{{1, "7 streaming", "0/1"}, {2, "", "0/1"}, {3, "8 streaming", "0/1"}, {4, "8 waiting", "0/1"}, {5, "9 streaming", "0/1"}, {9, "10 streaming", "0/1"}}, 0, false},
		{"the same one, for long, though nothing is written", []look{{1, "7 streaming", "0/1"}, {3, "7 streaming", "0/1"}, {4, "7 streaming", "0/1"}, {9, "7 streaming", "0/1"}}, 9, true},
		{"it reads on what it has received", []look{{1, "", "0/1"}, {5, "", "0/2"}, {9, "", "0/2"}}, 5, false},
		{"the first look says nothing", []look{{1, "", "0/2"}}, 0, false},
	} {
		began := time.Now()
		k := &Keeper{well: began, failures: 3, nextCopy: began.Add(time.Hour)}
		for _, l := range one.looks {
			k.receives(l.receiver, l.replayed, began.Add(l.after*time.Second))
		}
		if well := k.well.Sub(began); well != one.well*time.Second || (k.failures == 0) != one.steady || k.nextCopy.IsZero() != one.steady {
			t.Errorf("%s: well after %s, %d failures", one.what, well, k.failures)
		}
	}
}

func TestAFirstCopyDoesNotConfirmForItsServer(t *testing.T) {
	folder, err := os.MkdirTemp("", "wr")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	own, err := listens(t.Context(), folder)
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	k := &Keeper{Place: Place{Socket: folder, User: "wata"}, copies: Copies{Primary: true}}
	for asked, given := range map[string]string{"srv-2": "srv-2", "pg_basebackup": "srv-2 copying", "srv-3": "srv-2 copying"} {
		here, there := net.Pipe()
		go func() { _ = k.Lets(t.Context(), there, "srv-2") }()
		if _, err := here.Write(starting("user", "postgres", "replication", "true", "application_name", asked)); err != nil {
			t.Fatal(err)
		}
		c, err := own.Accept()
		if err != nil {
			t.Fatal(err)
		}
		if said, err := startup(c); err != nil || said["application_name"] != given || said["user"] != "wata" || said["replication"] != "true" {
			t.Errorf("%s: %v, %v", asked, said, err)
		}
		_, _ = c.Close(), here.Close()
	}
}
