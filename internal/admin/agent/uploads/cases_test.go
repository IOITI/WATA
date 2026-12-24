package uploads

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func same(text string) string { return text }

func TestEachKindOfFileHasItsLimit(t *testing.T) {
	image := func(size int) []byte {
		return append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, size-8)...)
	}
	for name, c := range map[string]struct {
		file string
		data []byte
		said string
	}{
		"an image at its limit": {"a.png", image(Largest), ""},
		"an image past it":      {"a.png", image(Largest + 1), "A image is 5,120 kB at most"},
		"a text at its limit":   {"a.csv", bytes.Repeat([]byte("x"), textMost), ""},
		"a text past it":        {"a.csv", bytes.Repeat([]byte("x"), textMost+1), "A text file is 200 kB at most"},
	} {
		got := ""
		if _, err := Check(c.file, c.data, same); err != nil {
			got = err.Error()
		}
		if got != c.said {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestTenFilesWaitAtMostAndOneTakenNoLongerWaits(t *testing.T) {
	u := New(t.TempDir(), func() float64 { return 1_796_000_000 }, same)
	var first string
	for i := range MaxStaged {
		said, err := u.Stage("a.txt", []byte("x"))
		if err != nil {
			t.Fatal(i, err)
		}
		first = said.Text("id")
	}
	if _, err := u.Stage("a.txt", []byte("x")); err == nil || !strings.Contains(err.Error(), "wait to be sent at most") {
		t.Error("one more:", err)
	}
	if _, data, err := u.Take(first); err != nil || string(data) != "x" {
		t.Fatal(string(data), err)
	}
	if _, _, err := u.Take(first); !errors.Is(err, ErrUnknown) {
		t.Error("taken twice:", err)
	}
	if _, err := u.Stage("a.txt", []byte("x")); err != nil {
		t.Error("in the place of the one taken:", err)
	}
}
