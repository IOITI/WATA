package luxalgo

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Whether an indicator of LuxAlgo's runs on WATA: what its check found.
const (
	runs     = "runs"
	noAlerts = "no_alerts"
	fails    = "fails"
	cut      = "cut" // read in part, signed out

	compatFile = "luxalgo_compat.json" // beside the scripts and their origins
	errorsKept = 3
)

func sha256Of(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func stamp(seconds float64) string { return time.Unix(int64(seconds), 0).UTC().Format(pytime.Zulu) }

// The runner's hello, as the build writes it into runner.mjs.
var runnerHello = regexp.MustCompile(`pinets: *"([^"]+)"`)

// runnerPineTS reads which PineTS the built runner is, which a check runs on, once for each file it was; nil without one.
type runnerPineTS struct {
	path string

	mu    sync.Mutex
	at    time.Time
	size  int64
	found *string
}

func (r *runnerPineTS) read() *string {
	seen, err := os.Stat(r.path)
	if err != nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if seen.ModTime().Equal(r.at) && seen.Size() == r.size {
		return r.found
	}
	written, err := os.ReadFile(r.path)
	if err != nil {
		return nil
	}
	r.at, r.size, r.found = seen.ModTime(), seen.Size(), nil
	if hello := runnerHello.FindSubmatch(written); hello != nil {
		pinets := pytext.Decode(hello[1])
		r.found = &pinets
	}
	return r.found
}

// cutEntry is what is kept of a source that was not given whole.
func cutEntry(slug, why string, at float64) *pyjson.Object {
	return pyjson.Obj("slug", slug, "name", nil, "checked_at", stamp(at), "state", cut, "sha256", nil, "why", why)
}

// entryOf is what is kept of a check: its state, and what made it.
func entryOf(found, checked *pyjson.Object, at float64) *pyjson.Object {
	source := found.Text("source")
	said := declared(source)
	rulesErrors := []any{}
	for _, one := range checked.List("tradingview_rules") {
		if finding, is := one.(*pyjson.Object); is && finding.Get("severity") == "error" && len(rulesErrors) < errorsKept {
			rulesErrors = append(rulesErrors, finding.Get("message"))
		}
	}
	compiles := pyjson.Truthy(checked.Get("ok"))
	var failure any
	if !compiles {
		failed := checked.Get("error")
		object, is := failed.(*pyjson.Object)
		var words string
		switch {
		case !pyjson.Truthy(failed):
		case is:
			words, _ = object.Get("message").(string)
		default:
			words = pytext.Str(failed)
		}
		if words != "" {
			failure = pytext.Head(words, 300)
		}
	}
	state := noAlerts
	switch {
	case !compiles:
		state = fails
	case len(said.AlertConditions) > 0 || said.AlertCalls > 0:
		state = runs
	}
	conditions := []any{}
	for _, title := range said.AlertConditions {
		conditions = append(conditions, title)
	}
	alerts := checked.Get("alerts_on_made_up_bars")
	if !pyjson.Truthy(alerts) {
		alerts = pyjson.Obj()
	}
	length := func(key string) int {
		if object, is := checked.Get(key).(*pyjson.Object); is {
			return object.Len()
		}
		return len(checked.List(key))
	}
	return pyjson.Obj("slug", found.Get("slug"), "name", found.Get("name"), "checked_at", stamp(at),
		"state", state, "sha256", sha256Of(source), "compiles", compiles,
		// The PineTS it ran on: a check made on another one is made again.
		"pinets", checked.In("runner").Get("pinets"),
		"error", failure, "rules_errors", rulesErrors, "alertconditions", conditions, "alert_calls", said.AlertCalls,
		"strategy", said.Strategy, "alerts_on_made_up_bars", alerts, "plots", length("plots"), "inputs", length("inputs"))
}

// Store keeps one check by slug, in the folder of the scripts.
type Store struct {
	path string
	mu   sync.Mutex
}

// NewStore keeps the checks in this folder.
func NewStore(folder string) *Store { return &Store{path: filepath.Join(folder, compatFile)} }

// read gives what is kept, nothing when there is no file or it is no object. It is called with the lock held.
func (s *Store) read() (*pyjson.Object, error) {
	value, err := jsonfile.Read(s.path)
	if err != nil {
		var broken *fs.PathError
		if errors.Is(err, fs.ErrNotExist) || !errors.As(err, &broken) {
			return pyjson.Obj(), nil
		}
		return nil, err
	}
	object, is := value.(*pyjson.Object)
	if !is {
		return pyjson.Obj(), nil
	}
	return object, nil
}

// All are the checks, by slug.
func (s *Store) All() (*pyjson.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

// Get is one indicator's check, nil when it has none.
func (s *Store) Get(slug string) (*pyjson.Object, error) {
	all, err := s.All()
	if err != nil {
		return nil, err
	}
	entry, _ := all.Get(slug).(*pyjson.Object)
	return entry, nil
}

// Record keeps a check in the place of the one before.
func (s *Store) Record(entry *pyjson.Object) error {
	slug := entry.Text("slug")
	if !Slug(slug) {
		return errors.New("No indicator " + pytext.ReprOf(entry.Get("slug")))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kept, err := s.read()
	if err != nil {
		return err
	}
	kept.Set(slug, entry)
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	return jsonfile.Write(s.path, kept, pyjson.Style{Unicode: true, Indent: 1})
}
