// Package logs is what the console reads of the services' log files, and what it writes there of its own failures.
package logs

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Service is one whose log the console shows: the name of its files, and its own.
type Service struct{ File, Name string }

// Services are those the console shows, and only they: no other name leads to a file.
var Services = []Service{
	{"wata-api", "Web server"},
	{"wata-trader-async", "Trader"},
	{"wata-position-monitor", "Position monitor"},
	{"wata-scheduler", "Scheduler"},
	{"wata-telegram", "Telegram"},
	{"wata-watchlist-manager", "Watchlist manager"},
	{"wata-admin", "Admin"},
	{"wata-capital-feed", "Capital.com feed"},
	{"wata-ta-engine", "TA engine"},
}

// Levels are those of a line, the lowest first.
var Levels = []string{"DEBUG", "INFO", "WARNING", "ERROR", "CRITICAL"}

const (
	MostLines = 2000
	// tail is how much of a file is read, from its end: enough for that many entries, of a file cut at 2 MB.
	tail = 1 << 20
)

// first is the first line of an entry, in the default format of the log.
var first = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}(?:,\d{3})?) - ([A-Z]+) - (\S+) - (.*)$`)

// Folder is where each service has a folder for its log.
type Folder string

// Known says whether the console shows the log of a file's name.
func Known(file string) bool {
	return slices.ContainsFunc(Services, func(s Service) bool { return s.File == file })
}

// open gives the end of a service's log, and when it was written last. It is only given a name of the Services.
func (f Folder) end(file string) (text string, written time.Time, err error) {
	log, err := os.Open(filepath.Join(string(f), file, file+".log"))
	if err != nil {
		return "", time.Time{}, err
	}
	defer func() { _ = log.Close() }()
	about, err := log.Stat()
	if err != nil {
		return "", time.Time{}, err
	}
	content, err := io.ReadAll(io.NewSectionReader(log, max(about.Size()-tail, 0), tail))
	if err != nil {
		return "", time.Time{}, err
	}
	text = pytext.Decode(content)
	if about.Size() > tail {
		_, text, _ = strings.Cut(text, "\n") // it began in the middle of a line
	}
	return text, about.ModTime(), nil
}

// entry is a line, with those after it that begin no other: a traceback's, a message's of several lines.
type entry struct {
	at, level, logger *string // nil for what stands before the first entry
	message           string
}

func entriesOf(text string) []entry {
	var entries []entry
	for _, line := range pytext.SplitLines(text) {
		switch parts := first.FindStringSubmatch(line); {
		case parts != nil:
			entries = append(entries, entry{&parts[1], &parts[2], &parts[3], parts[4]})
		case len(entries) > 0:
			entries[len(entries)-1].message += "\n" + line
		case pytext.Strip(line) != "":
			entries = append(entries, entry{message: line})
		}
	}
	return entries
}

func (e *entry) object() *pyjson.Object {
	or := func(text *string) any {
		if text == nil {
			return nil
		}
		return *text
	}
	return pyjson.Obj("timestamp", or(e.at), "level", or(e.level), "logger", or(e.logger), "message", e.message)
}

// Asked is what is asked of a log: how many entries at most, from a level up, with some words in them.
type Asked struct {
	Lines        int
	Level, Words string
}

// Read gives the last entries of a service's log. What a service wrote before it cleaned its own lines may hold a secret:
// it is never shown, nor found by its words.
func (f Folder) Read(file string, asked Asked, secrets *logging.Secrets) (*pyjson.Object, error) {
	text, written, err := f.end(file)
	if os.IsNotExist(err) {
		return pyjson.Obj("service", file, "exists", false, "modified_at", nil, "entries", []any{}), nil
	}
	if err != nil {
		return nil, err
	}
	entries := entriesOf(secrets.Redact(text))
	if least := slices.Index(Levels, asked.Level); least >= 0 {
		entries = slices.DeleteFunc(entries, func(e entry) bool { return e.level == nil || slices.Index(Levels, *e.level) < least })
	}
	if asked.Words != "" {
		words := pytext.Fold(asked.Words)
		entries = slices.DeleteFunc(entries, func(e entry) bool {
			return !strings.Contains(pytext.Fold(e.message), words) && (e.logger == nil || !strings.Contains(pytext.Fold(*e.logger), words))
		})
	}
	entries = entries[max(len(entries)-min(max(asked.Lines, 1), MostLines), 0):]
	shown := make([]*pyjson.Object, len(entries))
	for i := range entries {
		shown[i] = entries[i].object()
	}
	return pyjson.Obj("service", file, "exists", true, "modified_at", pytime.ISO(written.UTC().Truncate(time.Microsecond)), "entries", shown), nil
}

// Last is the last line of a service's log that says one of the texts, and when it was written ("2026-11-26 14:30:00", ""
// when that cannot be told). which is that text's place among them, -1 when none is there or there is no log.
//
// The health asks it every few seconds: it reads the lines from the last one back, and stops at the first.
func (f Folder) Last(file string, texts ...string) (which int, at string, err error) {
	content, _, err := f.end(file)
	if os.IsNotExist(err) {
		return -1, "", nil
	}
	if err != nil {
		return -1, "", err
	}
	lines := pytext.SplitLines(content)
	for i, line := range slices.Backward(lines) {
		which := slices.IndexFunc(texts, func(text string) bool { return strings.Contains(line, text) })
		if which < 0 {
			continue
		}
		// A line that begins no entry is of the one before it.
		for ; i >= 0; i-- {
			if parts := first.FindStringSubmatch(lines[i]); parts != nil {
				at, _, _ = strings.Cut(parts[1], ",")
				break
			}
		}
		return which, at, nil
	}
	return -1, "", nil
}
