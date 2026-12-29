// Package verdicts keeps what the agent concluded on a backtest run, a signal rule, a trading day, a position or an
// indicator of LuxAlgo's Library, in one line (set_verdict): the admin's pages show it on that thing, beside a link to
// the conversation it came from. The latest replaces the one before; each goes with its conversation (verdicts.json
// beside the conversations, written whole).
package verdicts

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

var (
	// Kinds are what a verdict may be on.
	Kinds = []string{"run", "rule", "day", "position", "luxalgo", "portfolio"}
	// Tones are the ways one may lean.
	Tones = []string{"positive", "mixed", "negative", "neutral"}
)

const (
	// MaxLine is the most characters of a verdict's line.
	MaxLine = 200
	// MaxAsked is what a page asks for at once.
	MaxAsked = 200
)

// A LuxAlgo indicator is named by its slug, up to 121 characters.
var about = regexp.MustCompile(`^(run|rule|day|position|luxalgo|portfolio):([A-Za-z0-9_.-]{1,121})$`)

// IsAbout says whether a text names a thing a verdict may be on: run:<id>, rule:<id>, day:<date>...
func IsAbout(text string) bool { return about.MatchString(text) }

// Store is the verdicts.
type Store struct {
	path string
	lock sync.Mutex
}

// New is the store of the agent's folder.
func New(root string) *Store { return &Store{path: filepath.Join(root, "verdicts.json")} }

// Verdict is one as it is given to Save.
type Verdict struct {
	About, Tone, Line string
	Conversation      string
	Request           int
	At                string
}

// All is every verdict kept, by what it is on. A file that cannot be read holds none.
func (s *Store) All() *pyjson.Object {
	found, err := jsonfile.Object(s.path)
	if err != nil {
		return &pyjson.Object{}
	}
	return found
}

func (s *Store) write(kept *pyjson.Object) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	return jsonfile.Write(s.path, kept, pyjson.Style{Indent: 1, Unicode: true})
}

// Save keeps the verdict on something (checked by the caller to exist), replacing the one before, and gives it as kept.
func (s *Store) Save(v Verdict) (*pyjson.Object, error) {
	if !IsAbout(v.About) || !slices.Contains(Tones, v.Tone) {
		return nil, fmt.Errorf("No verdict on %s with the tone %s", pytext.Repr(v.About), pytext.Repr(v.Tone))
	}
	kept := pyjson.Obj("about", v.About, "tone", v.Tone,
		"line", pytext.Head(strings.Join(pytext.Fields(v.Line), " "), MaxLine),
		"at", v.At, "conversation", v.Conversation, "request", v.Request)
	s.lock.Lock()
	defer s.lock.Unlock()
	all := s.All()
	all.Set(v.About, kept)
	return kept, s.write(all)
}

// Of is the verdicts on these things that have one.
func (s *Store) Of(asked []string) *pyjson.Object {
	all, found := s.All(), &pyjson.Object{}
	for _, one := range asked[:min(len(asked), MaxAsked)] {
		if all.Has(one) {
			found.Set(one, all.Get(one))
		}
	}
	return found
}

// Forget removes the verdicts of conversations removed, and says how many went.
func (s *Store) Forget(conversations []string) (int, error) {
	if len(conversations) == 0 {
		return 0, nil
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	all, kept := s.All(), &pyjson.Object{}
	for key, value := range all.All() {
		verdict, _ := value.(*pyjson.Object)
		if !slices.Contains(conversations, verdict.Text("conversation")) {
			kept.Set(key, value)
		}
	}
	if kept.Len() == all.Len() {
		return 0, nil
	}
	return all.Len() - kept.Len(), s.write(kept)
}
