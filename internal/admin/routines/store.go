package routines

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	file     = "routines.json"
	maxName  = 80
	maxGoal  = 8000
	keptRuns = 10 // each routine's last runs
)

var routineID = regexp.MustCompile(`^r[0-9a-f]{8}\n?$`)

// Autopilot is the one kind of routine besides a goal on a schedule: it works the research queue.
const Autopilot = "autopilot"

const scout = "luxalgo_scout"

// Templates are the routines ready to add that this console's agent can run (the LuxAlgo scout with LuxAlgo's tools),
// each budget held to what a task may be given. The operator changes what they like before saving.
func Templates(settings agent.Settings, luxalgo bool) []*pyjson.Object {
	type template struct {
		key, name, kind, goal string
		schedule              *pyjson.Object
		usd                   float64
		backtests             int64
		hours                 float64
	}
	found := []*pyjson.Object{}
	for _, one := range []template{
		// Each trading day once its hours are over: the day's results in, the market closed.
		{Autopilot, "Research autopilot", Autopilot, autopilotGoal, pyjson.Obj("every", TradingDay), 1.5, 4, 3},
		// Saturday morning: the week's indicators, the market closed.
		{scout, "LuxAlgo scout", "", scoutGoal, pyjson.Obj("every", Week, "weekday", int64(5), "time", "10:00"), 2, 2, 1.5},
	} {
		if one.key == scout && !luxalgo {
			continue
		}
		said := pyjson.Obj("name", one.name)
		if one.kind != "" {
			said.Set("kind", one.kind)
		}
		said.Set("goal", one.goal).Set("schedule", one.schedule).Set("budget", pyjson.Obj(
			"usd", min(one.usd, settings.TaskDollars), "backtests", min(one.backtests, int64(settings.TaskBacktests)),
			"hours", min(one.hours, settings.TaskHours))).Set("telegram", true).Set("key", one.key)
		found = append(found, said)
	}
	return found
}

func stripped(value any) string {
	if !pyjson.Truthy(value) {
		return ""
	}
	return pytext.Str(value)
}

func number(value any) (float64, bool) {
	if _, is := value.(bool); is {
		return 0, false
	}
	return pyjson.Real(value)
}

func orNil(value any) any {
	if pyjson.Truthy(value) {
		return value
	}
	return nil
}

// thousands is a whole number as Python's {:,} writes it.
func thousands(n int) string {
	text := strconv.Itoa(n)
	for at := len(text) - 3; at > 0; at -= 3 {
		text = text[:at] + "," + text[at:]
	}
	return text
}

// CheckedFields is what a routine is made of, as the page sends it, bounded as a task asked by hand is.
func CheckedFields(given *pyjson.Object, settings agent.Settings) (*pyjson.Object, error) {
	name := strings.Join(pytext.Fields(stripped(given.Get("name"))), " ")
	goal := pytext.Strip(stripped(given.Get("goal")))
	if name == "" || pytext.Len(name) > maxName {
		return nil, refuse.Invalidf("%s", fmt.Sprintf("A routine has a name, %d characters at most", maxName))
	}
	if goal == "" || pytext.Len(goal) > maxGoal {
		return nil, refuse.Invalidf("%s", "A routine has a goal, "+thousands(maxGoal)+" characters at most")
	}
	budget := given.In("budget")
	if budget == nil {
		return nil, refuse.Invalidf("A routine's budget is its dollars, backtests and hours")
	}
	usd, is := number(budget.Get("usd"))
	if !is || !(0.5 <= usd && usd <= settings.TaskDollars) {
		return nil, refuse.Invalidf("%s", fmt.Sprintf("A routine's dollars are from $0.50 to $%.2f (max_task_usd)", settings.TaskDollars))
	}
	backtests, is := whole(budget.Get("backtests"))
	if !is || backtests < 0 || backtests > int64(settings.TaskBacktests) {
		return nil, refuse.Invalidf("%s", fmt.Sprintf("A routine's backtests are from 0 to %d (max_task_backtests)", settings.TaskBacktests))
	}
	hours, is := number(budget.Get("hours"))
	if !is || math.IsNaN(hours) || !(0.5 <= hours && hours <= settings.TaskHours) {
		return nil, refuse.Invalidf("%s", "A routine's hours are from 0.5 to "+
			strconv.FormatFloat(settings.TaskHours, 'g', 6, 64)+" (max_task_hours)")
	}
	kind := orNil(given.Get("kind"))
	if kind != nil && kind != Autopilot {
		return nil, refuse.Invalidf("%s", "A routine is a goal on a schedule, or one of "+Autopilot)
	}
	schedule, err := checkedSchedule(given.Get("schedule"))
	if err != nil {
		return nil, err
	}
	said := func(key string) bool { return !given.Has(key) || pyjson.Truthy(given.Get(key)) }
	return pyjson.Obj("name", name, "goal", goal, "schedule", schedule, "kind", kind,
		"budget", pyjson.Obj("usd", pynum.Round(usd, 2), "backtests", budget.Get("backtests"), "hours", hours),
		"model", orNil(given.Get("model")), "effort", orNil(given.Get("effort")),
		"telegram", said("telegram"), "enabled", said("enabled")), nil
}

// Store keeps the routines in routines.json beside the agent's conversations, written whole with a revision, so that a
// change made meanwhile is never overwritten.
type Store struct {
	path string
	now  func() time.Time
	id   func() string // a new routine's
	keep int           // of each routine's last runs
	mu   sync.Mutex    // held by every change
}

// NewStore is the routines of the agent's folder.
func NewStore(agentPath string, now func() time.Time) *Store {
	return &Store{path: filepath.Join(agentPath, file), now: now, keep: keptRuns, id: func() string {
		drawn := make([]byte, 4)
		_, _ = rand.Read(drawn) // never fails
		return "r" + hex.EncodeToString(drawn)
	}}
}

// read gives the routines, none when the file cannot be read.
func (s *Store) read() []any {
	object, err := jsonfile.Object(s.path)
	if err == nil {
		if found := object.List("routines"); found != nil {
			return found
		}
	}
	return []any{}
}

func revisionOf(routines []any) (string, error) {
	text, err := pyjson.Marshal(routines, pyjson.Style{SortKeys: true})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])[:16], nil
}

// Load gives the revision and the routines: what the page is answered.
func (s *Store) Load() (*pyjson.Object, error) {
	routines := s.read()
	revision, err := revisionOf(routines)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("revision", revision, "routines", routines), nil
}

func (s *Store) changed(revision *string, change func([]any) ([]any, *pyjson.Object, error)) (string, *pyjson.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	routines := s.read()
	if revision != nil {
		now, err := revisionOf(routines)
		if err != nil {
			return "", nil, err
		}
		if *revision != now {
			return "", nil, refuse.NotPossiblef("The routines changed since this page read them: read them again")
		}
	}
	routines, routine, err := change(routines)
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil { //nolint:gosec // as Python makes it
		return "", nil, err
	}
	if err := jsonfile.Write(s.path, pyjson.Obj("routines", routines), pyjson.Style{Indent: 1, Unicode: true}); err != nil {
		return "", nil, err
	}
	after, err := revisionOf(routines)
	return after, routine, err
}

func find(routines []any, id string) (int, *pyjson.Object, error) {
	if routineID.MatchString(id) {
		for at, one := range routines {
			if routine, is := one.(*pyjson.Object); is && routine.Get("id") == id {
				return at, routine, nil
			}
		}
	}
	return 0, nil, refuse.Invalidf("%s", "No routine "+pytext.Repr(id))
}

// Find gives one routine.
func (s *Store) Find(id string) (*pyjson.Object, error) {
	_, routine, err := find(s.read(), id)
	return routine, err
}

// Save makes a routine (id ""), or changes one, its fields checked by CheckedFields; most routines are kept at most.
// It gives the revision and the routine.
func (s *Store) Save(fields *pyjson.Object, revision string, by, id string, most int) (string, *pyjson.Object, error) {
	return s.changed(&revision, func(routines []any) ([]any, *pyjson.Object, error) {
		var routine *pyjson.Object
		if id == "" {
			if len(routines) >= most {
				return nil, nil, refuse.NotPossiblef("%s", fmt.Sprintf("WATA keeps %d routines at most (max_routines): remove one first", most))
			}
			routine = pyjson.Obj("id", s.id())
			for key, value := range fields.All() {
				routine.Set(key, value)
			}
			routine.Set("created_at", stamp(s.now())).Set("created_by", by).Set("runs", []any{})
			return append(routines, routine), routine, nil
		}
		_, routine, err := find(routines, id)
		if err != nil {
			return nil, nil, err
		}
		for key, value := range fields.All() {
			routine.Set(key, value)
		}
		routine.Set("updated_at", stamp(s.now()))
		return routines, routine, nil
	})
}

// Remove takes a routine out, and gives the revision.
func (s *Store) Remove(id, revision string) (string, error) {
	after, _, err := s.changed(&revision, func(routines []any) ([]any, *pyjson.Object, error) {
		at, _, err := find(routines, id)
		if err != nil {
			return nil, nil, err
		}
		return slices.Delete(routines, at, at+1), nil, nil
	})
	return after, err
}

// Ran keeps with a routine that its task started, the newest first.
func (s *Store) Ran(id string, run *pyjson.Object) error {
	_, _, err := s.changed(nil, func(routines []any) ([]any, *pyjson.Object, error) {
		_, routine, err := find(routines, id)
		if err != nil {
			return nil, nil, err
		}
		runs := append([]any{run}, routine.List("runs")...)
		routine.Set("runs", runs[:min(len(runs), s.keep)])
		return routines, nil, nil
	})
	return err
}
