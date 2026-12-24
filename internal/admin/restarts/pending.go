package restarts

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/editor"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
)

// mostSaves are those of the journal looked at: all it keeps.
const mostSaves = 1000

// byHand is how long after the last save of the journal the file must have been written to be known for another's doing.
const byHand = 5 * time.Second

// Saves are the changes made to config.json: those written down as the console saved them, and the file as it is.
type Saves struct {
	journal []*pyjson.Object // the oldest first
	values  *pyjson.Object   // each parameter's now, its secrets masked as the journal's are
	written time.Time        // when the file last was, zero when that cannot be known
}

// SavesOf reads those of an editor. What cannot be read changes nothing.
func SavesOf(e *editor.Editor) Saves {
	written, err := e.ModifiedAt()
	if err != nil {
		written = time.Time{}
	}
	loaded, err := e.Load()
	if err != nil {
		loaded = nil
	}
	return saves(e.History(mostSaves), loaded.In("config"), written)
}

func saves(journal []any, config *pyjson.Object, written time.Time) Saves {
	s := Saves{values: catalog.Flatten(editor.Masked(config)), written: written}
	for _, one := range journal {
		if save, is := one.(*pyjson.Object); is {
			s.journal = append(s.journal, save)
		}
	}
	slices.SortStableFunc(s.journal, func(a, b *pyjson.Object) int { return strings.Compare(a.Text("at"), b.Text("at")) })
	return s
}

// Pending are the changes that a service does not run with.
type Pending struct {
	// Paths are the parameters it reads whose value is no longer the one it started with. One changed and put back is none.
	Paths []string
	// Outside is true when the file was written since by something the journal does not know, an edit on the server: what
	// changed is then not known.
	Outside bool
}

// Any says whether there is one.
func (p Pending) Any() bool { return len(p.Paths) > 0 || p.Outside }

// Object is what the page is given.
func (p Pending) Object() *pyjson.Object {
	return pyjson.Obj("paths", append([]string{}, p.Paths...), "outside", p.Outside)
}

// Since are those of a service that started at a moment, none for the zero one: it does not run.
func (s Saves) Since(service string, started time.Time) Pending {
	if started.IsZero() {
		return Pending{}
	}
	type value struct {
		held any
		was  bool // there at all
	}
	atStart, saved := map[string]value{}, time.Time{}
	for _, save := range s.journal {
		at, is := deploy.Moment(save.Text("at"))
		if !is {
			continue
		}
		if saved = at; !at.After(started) {
			continue
		}
		// The first change of a parameter after the start says what it was then.
		for _, change := range save.Objects("changes") {
			path := change.Text("path")
			if _, known := atStart[path]; !known {
				atStart[path] = value{change.Get("before"), !pyjson.Truthy(change.Get("added"))}
			}
		}
	}
	var pending Pending
	for _, path := range slices.Sorted(maps.Keys(atStart)) {
		param, was := catalog.Lookup(path), atStart[path]
		if param == nil || !slices.Contains(param.Readers, service) {
			continue
		}
		if is := s.values.Has(path); is != was.was || is && !pyjson.Equal(was.held, s.values.Get(path)) {
			pending.Paths = append(pending.Paths, path)
		}
	}
	pending.Outside = s.written.After(started) && (saved.IsZero() || s.written.Sub(saved) > byHand)
	return pending
}
