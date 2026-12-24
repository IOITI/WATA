// Package daynotes keeps what Claude and the AI agent wrote of the days of the index, one note a line of a file that
// only grows.
package daynotes

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	file           = "notes.jsonl"
	mostNotes      = 10_000
	mostCharacters = 2000
	mostCauses     = 5
	mostRuns       = 10
	// MostListed is the most notes one reading gives.
	MostListed = 100
)

// Causes are what a day may be noted for.
var Causes = []string{
	"late_entry", "early_exit", "stop_tight", "stop_wide", "whipsaw", "against_trend", "gap", "release", "no_signal",
	"overtrading", "spread", "unpriced", "knock_out", "streak", "deep_drawdown", "one_trade", "worked", "other",
}

var (
	runID      = regexp.MustCompile(`^\p{Nd}{8}-\p{Nd}{6}-[0-9a-f]{6}$`) // a task's id has the same form
	experiment = regexp.MustCompile(`^[0-9a-f]{6}$`)
	author     = regexp.MustCompile(`^(claude:[a-z0-9][a-z0-9-]{0,39}|agent:\p{Nd}{8}-\p{Nd}{6}-[0-9a-f]{6})$`)
	window     = regexp.MustCompile(`^[a-z0-9_]{1,24}$`)
)

// Notes are the notes kept in a folder, read and written by several goroutines at once.
type Notes struct {
	path   string
	redact func(string) string
	now    func() time.Time

	mu    sync.Mutex
	size  int64
	mtime time.Time
	kept  []*pyjson.Object // nil until read
}

// New are the notes of a folder. redact gives a text without any secret, by which one holding a secret is refused.
func New(folder string, redact func(string) string, now func() time.Time) *Notes {
	return &Notes{path: filepath.Join(folder, file), redact: redact, now: now}
}

// read gives the notes; the lock is held.
func (n *Notes) read() ([]*pyjson.Object, error) {
	seen, err := os.Stat(n.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if n.kept != nil && n.size == seen.Size() && n.mtime.Equal(seen.ModTime()) {
		return n.kept, nil
	}
	lines, err := jsonfile.Lines(n.path)
	if err != nil {
		return nil, err
	}
	notes := []*pyjson.Object{}
	for _, line := range lines {
		if note, is := line.(*pyjson.Object); is && pyjson.Truthy(note.Get("id")) && pyjson.Truthy(note.Get("day")) {
			notes = append(notes, note)
		}
	}
	n.kept, n.size, n.mtime = notes, seen.Size(), seen.ModTime()
	return notes, nil
}

func (n *Notes) all() ([]*pyjson.Object, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.read()
}

func dayOf(note *pyjson.Object) string { return pytext.Str(note.Get("day")) }

func causeOf(note *pyjson.Object, cause string) bool {
	return slices.Contains(note.List("causes"), any(cause))
}

// Query is which notes are asked for.
type Query struct {
	First, Last *pytime.Date
	Days        []string // nil for any
	Cause       *string
	Offset      int
	Limit       int
}

// Read gives a page of the notes asked for, by their days, with how many there are of each cause.
func (n *Notes) Read(q Query) (*pyjson.Object, error) {
	if q.Cause != nil && !slices.Contains(Causes, *q.Cause) {
		return nil, refuse.Invalidf("cause is one of %s", strings.Join(Causes, ", "))
	}
	if q.First != nil && q.Last != nil && q.Last.Before(*q.First) {
		return nil, refuse.Invalidf("The period ends before it starts")
	}
	notes, err := n.all()
	if err != nil {
		return nil, err
	}
	found := []*pyjson.Object{}
	for _, note := range notes {
		day := dayOf(note)
		if (q.First == nil || day >= q.First.String()) && (q.Last == nil || day <= q.Last.String()) &&
			(q.Days == nil || slices.Contains(q.Days, day)) && (q.Cause == nil || causeOf(note, *q.Cause)) {
			found = append(found, note)
		}
	}
	slices.SortStableFunc(found, func(a, b *pyjson.Object) int { return cmp.Compare(dayOf(a), dayOf(b)) })
	offset, limit := max(0, q.Offset), max(1, min(q.Limit, MostListed))
	listed := found[min(offset, len(found)):]
	listed = listed[:min(limit, len(listed))]
	var next any
	if offset < len(found) && limit < len(found)-offset {
		next = offset + limit
	}
	byCause := &pyjson.Object{}
	for _, cause := range Causes {
		count := 0
		for _, note := range found {
			if causeOf(note, cause) {
				count++
			}
		}
		if count > 0 {
			byCause.Set(cause, count)
		}
	}
	return pyjson.Obj("total", len(found), "offset", offset, "notes", listed, "next_offset", next, "by_cause", byCause), nil
}

// OfDays are the notes of some days, by day.
func (n *Notes) OfDays(days []string) (map[string][]*pyjson.Object, error) {
	notes, err := n.all()
	if err != nil {
		return nil, err
	}
	found := map[string][]*pyjson.Object{}
	for _, note := range notes {
		if day := dayOf(note); slices.Contains(days, day) {
			found[day] = append(found[day], note)
		}
	}
	return found, nil
}

// Note is a note to be written.
type Note struct {
	By               string
	Day              pytime.Date
	Window           string
	Causes           []string
	Text             string
	Runs             []string
	Experiment, Task string // "" for none
}

func unique(values []string) []string {
	found := []string{}
	for _, value := range values {
		if !slices.Contains(found, value) {
			found = append(found, value)
		}
	}
	return found
}

// Add checks a note and writes it, and gives it as written.
func (n *Notes) Add(note Note) (*pyjson.Object, error) {
	if !author.MatchString(note.By) {
		return nil, refuse.Invalidf("A note is written by Claude (claude:<token>) or by the AI agent (agent:<conversation>)")
	}
	if !window.MatchString(note.Window) {
		return nil, refuse.Invalidf("window is a window's name: day, before_us, us")
	}
	causes := unique(note.Causes)
	unknown := slices.ContainsFunc(causes, func(c string) bool { return !slices.Contains(Causes, c) })
	if len(causes) < 1 || len(causes) > mostCauses || unknown {
		return nil, refuse.Invalidf("causes: one to %d of %s", mostCauses, strings.Join(Causes, ", "))
	}
	text := pytext.Strip(note.Text)
	switch {
	case text == "":
		return nil, refuse.Invalidf("Write what the note says")
	case pytext.Len(text) > mostCharacters:
		return nil, refuse.Invalidf("A note holds 2,000 characters at most")
	case n.redact(text) != text:
		return nil, refuse.Invalidf("A note holds nothing shaped like a key, a token or a password")
	}
	runs := unique(note.Runs)
	if len(runs) > mostRuns || slices.ContainsFunc(runs, func(r string) bool { return !runID.MatchString(r) }) {
		return nil, refuse.Invalidf("runs: up to %d backtests' ids (YYYYMMDD-HHMMSS-xxxxxx)", mostRuns)
	}
	if note.Experiment != "" && !experiment.MatchString(note.Experiment) {
		return nil, refuse.Invalidf("experiment_id is an experiment's id, as exp_new gave it")
	}
	if note.Task != "" && !runID.MatchString(note.Task) {
		return nil, refuse.Invalidf("task_id is a research task's id, as task_get gives it")
	}
	orNil := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	var random [4]byte
	_, _ = rand.Read(random[:])
	written := pyjson.Obj("id", "n"+hex.EncodeToString(random[:]), "at", n.now().UTC().Format("2006-01-02T15:04:05Z"),
		"by", note.By, "day", note.Day.String(), "window", note.Window, "causes", causes, "text", text, "runs", runs,
		"experiment", orNil(note.Experiment), "task", orNil(note.Task))
	n.mu.Lock()
	defer n.mu.Unlock()
	kept, err := n.read()
	if err != nil {
		return nil, err
	}
	if len(kept) >= mostNotes {
		return nil, refuse.NotPossiblef("The day notes hold 10,000 notes at most: none is removed, ask the operator")
	}
	if err := jsonfile.Append(n.path, written, pyjson.Style{Unicode: true, Compact: true}); err != nil {
		return nil, err
	}
	n.kept = nil
	return written, nil
}
