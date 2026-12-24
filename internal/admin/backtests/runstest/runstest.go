// Package runstest lives the lives of the console's backtests again, as Python lived them: the service over a folder of its
// own, with what asks it for runs by itself (the days on paper, the configurations made again each evening) in some; what is
// done to them one step after the other, what each step gives, all that is heard of them meanwhile, and every file after it.
// Its programs are stand-ins that end when a step says so, and WATA's database is what a step fills it with.
//
// conformance/reference/console_runs.py is the same in Python.
package runstest

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// World is what every life starts from: the scripts, and the configurations by name.
type World struct {
	Scripts map[string]string `json:"scripts"`
	Configs map[string]string `json:"configs"`
}

// Life is one that Python lived.
type Life struct {
	Config  string             `json:"config"`
	Data    string             `json:"data"`
	Workers int                `json:"workers"`
	Queued  int                `json:"queued"`
	Longest int                `json:"longest"`
	Kept    *int64             `json:"kept"`
	Kinds   map[string]*string `json:"kinds"`
	Deaf    bool               `json:"deaf"` // what is told of the runs that ended says that it failed
	Works   bool               `json:"works"`
	Evening bool               `json:"evening"` // with what asks for runs by itself
	Steps   []Step             `json:"steps"`
}

// Step is something asked of the service: what it gave, or how it was refused, the runs it made, what was heard of it
// meanwhile, and every file after it, or their digest.
type Step struct {
	Do    string   `json:"do"`
	Given string   `json:"given"`
	Want  *string  `json:"want"`
	Error []string `json:"error"`
	Made  []string `json:"made"`
	Heard []string `json:"heard"`
	Files any      `json:"files"`
}

// do is what a step has done: what it gives, or how it is refused.
type do = func(l *Living, given *pyjson.Object) (any, error)

// WorldOf reads the world kept among a package's answers.
func WorldOf(t *testing.T) *World {
	t.Helper()
	_ = down() // said once, out of the lives' own time
	var of World
	reference.Each(t, "world", func(read World) error {
		of = read
		return nil
	})
	return &of
}

// Live has the lives of a subject lived again, and holds each step to Python's.
func Live(t *testing.T, of *World, subject string) {
	t.Helper()
	reference.Each(t, subject, func(told Life) error { return live(t, of, &told) })
}

func live(t *testing.T, of *World, told *Life) error {
	t.Helper()
	l, err := Begin(t, of, told)
	if err != nil {
		return err
	}
	synctest.Test(t, func(*testing.T) {
		l.born()
		if told.Works {
			l.Work()
			defer func() { l.Stop() }()
			synctest.Wait()
		}
		for i := range told.Steps {
			if err = l.take(i+1, &told.Steps[i]); err != nil {
				return
			}
		}
	})
	return err
}

// take does a step, and says how it differs from what Python said of it.
func (l *Living) take(number int, asks *Step) error {
	done := does[asks.Do]
	if done == nil {
		return fmt.Errorf("step %d: nothing is named %s", number, asks.Do)
	}
	before := l.folders()
	l.mu.Lock()
	l.heard, l.now = nil, l.now.Add(time.Minute)
	l.mu.Unlock()
	value, err := pyjson.UnmarshalString(asks.Given)
	if err != nil {
		return err
	}
	found, err := done(l, value.(*pyjson.Object))
	said := ""
	if err == nil {
		said = Text(found)
	}
	synctest.Wait()

	made := slices.DeleteFunc(l.folders(), func(run string) bool { return slices.Contains(before, run) })
	what := fmt.Sprintf("step %d, %s %.300s", number, asks.Do, asks.Given)
	if !slices.Equal(made, asks.Made) {
		return reference.Different(what+": the runs made", made, asks.Made)
	}
	if err := l.answered(what, asks, l.there(said), err); err != nil {
		return err
	}
	heard := make([]string, len(l.heard))
	for i, line := range l.heard {
		heard[i] = l.there(line)
	}
	slices.Sort(heard)
	if !slices.Equal(heard, asks.Heard) {
		return reference.Different(what+": what was heard", strings.Join(heard, "\n  "), strings.Join(asks.Heard, "\n  "))
	}
	return l.left(what, asks.Files)
}

// does are what may be done to the service and to what asks it for runs, by the name a step gives it.
var does = merged(ofTheRuns, ofTheirDatabase, ofTheEvenings)

func merged(several ...map[string]do) map[string]do {
	all := map[string]do{}
	for _, some := range several {
		maps.Copy(all, some)
	}
	return all
}

func (l *Living) answered(what string, asks *Step, said string, err error) error {
	if asks.Error == nil {
		if err != nil {
			return reference.Different(what, err, *asks.Want)
		}
		return apart(what, said, *asks.Want)
	}
	if err == nil {
		return reference.Different(what, said, asks.Error)
	}
	kind := asks.Error[0]
	if kind == "database" && postgres.Failed(err) || kind == "crash" && ofTheEvenings[asks.Do] != nil {
		return nil // what asks for runs by itself says in the log what stopped it, and its page is answered 500
	}
	refused, is := errors.AsType[*refuse.Error](err)
	if looks := strings.HasSuffix(asks.Do, "_look"); looks && kind != "database" && l.there(err.Error()) == asks.Error[1] {
		return nil // nobody asked: it is said in the log
	}
	if !is {
		return reference.Different(what, fmt.Sprintf("an error that is no refusal: %v", err), asks.Error)
	}
	if kind == "crash" {
		return nil // refused here, in words of ours
	}
	kinds := map[string]refuse.Kind{"not found": refuse.NotFound, "invalid": refuse.Invalid, "not possible": refuse.NotPossible}
	if words := l.there(err.Error()); refused.Kind != kinds[kind] || words != asks.Error[1] {
		return reference.Different(what, fmt.Sprintf("%v %s", refused.Kind, words), asks.Error)
	}
	return nil
}

var digested = regexp.MustCompile(`… [0-9a-f]{64}$`)

// apart says where what a step gave differs from what is wanted, which is its beginning and its digest when it is long.
func apart(what, said, want string) error {
	if digested.MatchString(want) {
		if characters := []rune(said); len(characters) > 260 {
			said = fmt.Sprintf("%s… %x", string(characters[:160]), sha256.Sum256([]byte(said)))
		}
		if said != want {
			return reference.Different(what, said, want)
		}
		return nil
	}
	if said == want {
		return nil
	}
	at := 0
	for at < min(len(said), len(want)) && said[at] == want[at] {
		at++
	}
	from := max(0, at-80)
	return reference.Different(fmt.Sprintf("%s, at %d", what, at), said[from:min(len(said), at+120)], want[from:min(len(want), at+120)])
}

// left says how the files differ from those that Python left.
func (l *Living) left(what string, want any) error {
	files := l.tree()
	if digest, is := want.(string); is {
		whole := sha256.New()
		for _, path := range slices.Sorted(maps.Keys(files)) {
			fmt.Fprintf(whole, "%s %d\n%s", path, len(files[path]), files[path])
		}
		if found := fmt.Sprintf("%x", whole.Sum(nil))[:16]; found != digest {
			return reference.Different(what+": the files", found, digest)
		}
		return nil
	}
	theirs := want.(map[string]any)
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if theirs[path] == nil {
			return reference.Different(what+": a file", path, "none")
		}
	}
	for _, path := range slices.Sorted(maps.Keys(theirs)) {
		here, there := strings.Split(files[path], "\n"), strings.Split(theirs[path].(string), "\n")
		line := 0
		for line < min(len(here), len(there)) && here[line] == there[line] {
			line++
		}
		if line < max(len(here), len(there)) {
			around := func(lines []string) string { return strings.Join(lines[max(0, line-2):min(len(lines), line+3)], "\n") }
			return reference.Different(fmt.Sprintf("%s: %s, line %d", what, path, line+1), around(here), around(there))
		}
	}
	return nil
}
