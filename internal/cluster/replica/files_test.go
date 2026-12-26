package replica

import (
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
