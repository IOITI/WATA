package front

import (
	"cmp"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	differencesFile = "compared.jsonl" // a difference a line, by the read and the place it parts at
	readsFile       = "reads.json"     // each read's counts and times

	// mostDifferences and mostTimes bound what is kept, and so the files.
	mostDifferences = 200
	mostTimes       = 200
	longest         = 200
)

// difference is one place where the two languages part on a read.
type difference struct {
	read, path, where, how, first, last string
	times                               int64
}

// counts are a read's. Those that wait parted a moment ago, and are to be compared again.
type counts struct {
	asked, same, different, dropped, waiting int64
	python, golang                           []float64 // the last times taken, in milliseconds
}

// findings are what the comparisons found, kept in a folder of their own.
type findings struct {
	folder string
	now    func() time.Time
	log    *slog.Logger

	mu      sync.Mutex
	changed bool
	reads   map[string]*counts
	parted  []*difference
}

// openFindings reads what was found before, a restart being no new start of the trial.
func openFindings(folder string, now func() time.Time, log *slog.Logger) *findings {
	f := &findings{folder: folder, now: now, log: log, reads: map[string]*counts{}}
	f.read()
	return f
}

func (f *findings) of(read string) *counts {
	if f.reads[read] == nil {
		f.reads[read] = &counts{}
	}
	return f.reads[read]
}

func (f *findings) dropped(read string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.of(read).dropped++
	f.changed = true
}

// wait counts one more to compare again, or one less.
func (f *findings) wait(read string, more int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.of(read).waiting += more
	f.changed = true
}

// note counts a comparison, and says whether it found a place that parts for the first time.
func (f *findings) note(read, path string, found parting, parts bool, python, golang time.Duration) (first bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path, found.where = short(path), short(found.where)
	f.changed = true
	of := f.of(read)
	of.asked++
	of.python = bounded(append(of.python, milliseconds(python)))
	of.golang = bounded(append(of.golang, milliseconds(golang)))
	if !parts {
		of.same++
		return false
	}
	of.different++
	at := pytime.ISO(f.now().UTC())
	for _, one := range f.parted {
		if one.read == read && one.where == found.where && one.how == found.how {
			one.path, one.last = path, at
			one.times++
			return false
		}
	}
	f.parted = append(f.parted, &difference{read, path, found.where, found.how, at, at, 1})
	if len(f.parted) > mostDifferences {
		// The one seen the longest ago goes.
		slices.SortStableFunc(f.parted, func(a, b *difference) int { return cmp.Compare(b.last, a.last) })
		f.parted = f.parted[:mostDifferences]
	}
	return true
}

// short bounds a path and a place, which hold what a request and an answer named.
func short(text string) string {
	if len(text) <= longest {
		return text
	}
	return strings.ToValidUTF8(text[:longest], "") + "..."
}

func bounded(times []float64) []float64 { return times[max(0, len(times)-mostTimes):] }

func milliseconds(long time.Duration) float64 { return float64(long.Microseconds()) / 1000 }

// write keeps what was found, when something was since the last time.
func (f *findings) write() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.changed {
		return
	}
	var lines strings.Builder
	for _, one := range f.parted {
		lines.Write(pyjson.MustMarshal(pyjson.Obj(
			"at", one.last, "first", one.first, "times", one.times, "read", one.read, "path", one.path, "where", one.where, "how", one.how,
		), pyjson.Style{}))
		lines.WriteByte('\n')
	}
	reads := &pyjson.Object{}
	for _, name := range sorted(f.reads) {
		of := f.reads[name]
		reads.Set(name, pyjson.Obj("asked", of.asked, "same", of.same, "different", of.different, "dropped", of.dropped, "waiting", of.waiting,
			"python_ms", numbers(of.python), "go_ms", numbers(of.golang)))
	}
	err := os.MkdirAll(f.folder, 0o755) //nolint:gosec // read on the server
	if err == nil {
		err = jsonfile.Write(filepath.Join(f.folder, readsFile), reads, pyjson.Style{})
	}
	if err == nil {
		written := filepath.Join(f.folder, differencesFile)
		if err = os.WriteFile(written+".part", []byte(lines.String()), 0o644); err == nil { //nolint:gosec // as above
			err = os.Rename(written+".part", written)
		}
	}
	if err != nil {
		f.log.Warn("What was compared could not be written down: " + err.Error())
		return
	}
	f.changed = false
}

func (f *findings) read() {
	if reads, err := jsonfile.Object(filepath.Join(f.folder, readsFile)); err == nil {
		for name, value := range reads.All() {
			of, is := value.(*pyjson.Object)
			if !is {
				continue
			}
			held := f.of(name)
			held.asked, held.same = whole(of, "asked"), whole(of, "same")
			held.different, held.dropped = whole(of, "different"), whole(of, "dropped")
			held.python, held.golang = times(of, "python_ms"), times(of, "go_ms")
		}
	}
	lines, err := os.ReadFile(filepath.Join(f.folder, differencesFile))
	if err != nil {
		return
	}
	for line := range strings.Lines(string(lines)) {
		value, err := pyjson.UnmarshalString(strings.TrimSpace(line))
		of, is := value.(*pyjson.Object)
		if err != nil || !is || len(f.parted) == mostDifferences {
			continue
		}
		f.parted = append(f.parted, &difference{
			of.Text("read"), of.Text("path"), of.Text("where"), of.Text("how"), of.Text("first"), of.Text("at"), whole(of, "times"),
		})
	}
}

func whole(of *pyjson.Object, name string) int64 {
	n, _ := pyjson.Whole(of.Get(name))
	return n
}

func numbers(of []float64) []any {
	listed := make([]any, len(of))
	for i, one := range of {
		listed[i] = one
	}
	return listed
}

func times(of *pyjson.Object, name string) (found []float64) {
	for _, one := range of.List(name) {
		if n, is := one.(float64); is {
			found = append(found, n)
		}
	}
	return bounded(found)
}

func sorted(reads map[string]*counts) []string {
	names := make([]string, 0, len(reads))
	for name := range reads {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
