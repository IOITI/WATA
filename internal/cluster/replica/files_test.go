package replica

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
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
}

func TestTheDataOfADatabaseAreKeptAndThoseOfACopyAreNot(t *testing.T) {
	k := &Keeper{Place: Place{Data: filepath.Join(t.TempDir(), "data")}}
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
		if err := k.setAside(time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	made(true)
	if err := k.setAside(time.Now()); err != nil {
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
