package backtests

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// A configuration's nightly run reads its oldest days' answers again each evening: those stay, however long ago they
// were written.
func TestAnAnswerReadLatelyIsKeptHoweverOldItWasWritten(t *testing.T) {
	kept := int64(250)
	r := New(Options{Folder: t.TempDir(), Log: slog.New(slog.DiscardHandler), Random: bytes.NewReader(nil), AnswersKept: &kept})
	cache := filepath.Join(r.Folder, cacheFolder, "ab")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	for number := range 5 {
		path := filepath.Join(cache, fmt.Sprintf("%d.json", number))
		written := time.Unix(1000+int64(number), 0)
		read := written
		if number == 0 { // written first, read last
			read = time.Unix(5000, 0)
		}
		if err := os.WriteFile(path, make([]byte, 100), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, read, written); err != nil {
			t.Fatal(err)
		}
	}
	gone, err := r.PruneAnswers()
	if err != nil || gone != 3 {
		t.Fatal(gone, err)
	}
	left, err := os.ReadDir(cache)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, one := range left {
		names = append(names, one.Name())
	}
	if !slices.Equal(names, []string{"0.json", "4.json"}) {
		t.Fatal(names)
	}
}
