package operator

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	mostEntries = 1000
	tailOfTrail = 512 << 10 // bytes: enough for that many
	// mostOnTelegram is in characters. It takes 4,096 in a message, and what it refuses is lost.
	mostOnTelegram = 3500
	tellWithin     = 5 * time.Second
)

// Trail is the record of what was done through the admin: a line of JSON for each thing, in a file that is never cut, a
// line of the admin's log, and a message on Telegram.
type Trail struct {
	Path string
	Log  *slog.Logger
	// Tell says something on Telegram; nil without it.
	Tell func(ctx context.Context, text string) error

	writing sync.Mutex
	telling sync.WaitGroup
}

// Add records something done from an address. It never fails: what it cannot write in the file is still in the log and
// on Telegram, and nothing waits for Telegram.
func (t *Trail) Add(from, action, detail string) {
	t.Log.Info(strings.TrimRight(fmt.Sprintf("AUDIT ip=%s action=%s %s", from, action, detail), " \t\r\n"))
	if err := t.append(from, action, detail); err != nil {
		t.Log.Error(fmt.Sprintf("Unable to write the audit entry to %s: %s", t.Path, err))
	}
	if t.Tell == nil {
		return
	}
	text := announced(from, action, detail)
	const unsaid = "Unable to send the admin notification to Telegram"
	t.telling.Go(fault.Guarded(t.Log, unsaid, func() {
		ctx, cancel := context.WithTimeout(context.Background(), tellWithin)
		defer cancel()
		if err := t.Tell(ctx, text); err != nil {
			t.Log.Warn(unsaid + ": " + err.Error())
		}
	}))
}

// Keep writes something done in the file alone, with no line of the log and nothing on Telegram: what is done on the
// server's console. Like Add, it never fails.
func (t *Trail) Keep(from, action, detail string) {
	if err := t.append(from, action, detail); err != nil {
		t.Log.Error(fmt.Sprintf("Unable to write the audit entry to %s: %s", t.Path, err))
	}
}

// Wait waits for what is being said on Telegram.
func (t *Trail) Wait() { t.telling.Wait() }

func announced(from, action, detail string) string {
	lines := []string{"🛠 WATA Admin: " + action, detail, "From " + from}
	if detail == "" {
		lines = slices.Delete(lines, 1, 2)
	}
	text := strings.Join(lines, "\n")
	if pytext.Len(text) > mostOnTelegram {
		tail := "… (cut: the whole entry is in the audit trail)\nFrom " + from
		text = pytext.Head(text, mostOnTelegram-pytext.Len(tail)) + tail
	}
	return text
}

func (t *Trail) append(from, action, detail string) error {
	t.writing.Lock()
	defer t.writing.Unlock()
	return jsonfile.Append(t.Path, pyjson.Obj("at", pytime.ISO(pytime.Now()), "ip", from, "action", action, "detail", detail), pyjson.Style{})
}

// Read gives the last entries, the newest first.
func (t *Trail) Read(most int) ([]*pyjson.Object, error) {
	entries := []*pyjson.Object{}
	file, err := os.Open(t.Path)
	if os.IsNotExist(err) {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	content := make([]byte, min(size, tailOfTrail))
	if _, err := file.ReadAt(content, size-int64(len(content))); err != nil && err != io.EOF { //nolint:errorlint // as documented
		return nil, err
	}
	lines := pytext.SplitLines(pytext.Decode(content))
	if size > tailOfTrail && len(lines) > 0 {
		lines = lines[1:] // it started in the middle of a line
	}
	most = min(max(most, 1), mostEntries)
	for _, line := range slices.Backward(lines) {
		value, _ := pyjson.Unmarshal(bytes.TrimSpace([]byte(line)))
		if entry, is := value.(*pyjson.Object); is {
			entries = append(entries, entry)
		}
		if len(entries) >= most {
			break
		}
	}
	return entries, nil
}
