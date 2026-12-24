package replay

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Where the time of a run goes.
const (
	inScript     = "the script's compiled code"
	inRunner     = "PineTS and the runner"
	inCollection = "garbage collection"
	inNode       = "Node itself"
	waiting      = "waiting"
)

const (
	// mostFunctions are listed, those that took the most.
	mostFunctions = 15
	// startOfCode is how many characters of a function's code are shown: its name alone may be one letter.
	startOfCode = 90
	// toWriteProfile is how long the runner is given to write its profile once it is told nothing more.
	toWriteProfile = time.Minute
)

// profile is where the time of one more whole run goes, in a runner started with V8's profiler. It is not confined: it
// writes what it found in a folder as it ends.
func (b Bench) profile(ctx context.Context, place *Place, r *ready, day Span) (*pyjson.Object, error) {
	folder, err := os.MkdirTemp("", "wata-bench-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(folder)
	s, err := b.session(place, r, r.program)
	if err != nil {
		return nil, err
	}
	made, err := s.chart(ctx, day)
	if err != nil {
		return nil, err
	}
	node, _ := runner.FindNode(place.Node)
	profiled := runner.New(
		[]string{node, fmt.Sprintf("--max-old-space-size=%d", b.Heap), "--cpu-prof", "--cpu-prof-dir=" + folder, place.Runner},
		runner.Options{Timeout: longestRun, Series: s.series, Log: place.Log},
	)
	defer profiled.Stop()
	if _, err := profiled.Start(ctx); err != nil {
		return nil, err
	}
	_, err = profiled.Load(ctx, s.load(made, false))
	profiled.End(toWriteProfile)
	if err != nil {
		return nil, err
	}
	written, err := filepath.Glob(filepath.Join(folder, "*.cpuprofile"))
	if err != nil || len(written) == 0 {
		return pyjson.Obj("error", "The runner wrote no profile"), err
	}
	text, err := os.ReadFile(written[0])
	if err != nil {
		return nil, err
	}
	read, err := pyjson.Unmarshal(text)
	if err != nil {
		return nil, err
	}
	program, err := os.ReadFile(place.Runner)
	if err != nil {
		return nil, err
	}
	found, is := read.(*pyjson.Object)
	if !is {
		return nil, errors.New("the profile is not an object")
	}
	return timeSpent(found, filepath.Base(place.Runner), string(program)), nil
}

// frame is a function of a profile.
type frame struct {
	in, name     string
	line, column int64
}

func readFrame(node *pyjson.Object, runner string) frame {
	called := node.In("callFrame")
	place := func(name string) int64 {
		if at, is := pyjson.Whole(called.Get(name)); is {
			return at
		}
		return -1
	}
	name, file := called.Text("functionName"), called.Text("url")
	in := inScript // what new Function made has no file: the script as PineTS compiled it, and its functions
	switch {
	case name == "(garbage collector)":
		in = inCollection
	case name == "(idle)":
		in = waiting
	case strings.HasSuffix(file, runner):
		in = inRunner
	case strings.HasPrefix(file, "node:"), name == "(program)", name == "(root)":
		in = inNode
	}
	return frame{in, cmp.Or(name, "(anonymous)"), place("lineNumber"), place("columnNumber")}
}

// tally adds up the milliseconds of things, in the order each is first met.
type tally[T comparable] struct {
	met  []T
	took map[T]float64
}

func (t *tally[T]) add(what T, milliseconds float64) {
	if t.took == nil {
		t.took = map[T]float64{}
	}
	if _, met := t.took[what]; !met {
		t.met = append(t.met, what)
	}
	t.took[what] += milliseconds
}

// longest are the things from the longest to the shortest.
func (t *tally[T]) longest() []T {
	slices.SortStableFunc(t.met, func(a, b T) int { return cmp.Compare(t.took[b], t.took[a]) })
	return t.met
}

// timeSpent reads a profile of V8: what each part of a run took, and the functions that took the most themselves. Those of
// the runner, whose file and text are given, come with the start of their code.
func timeSpent(profile *pyjson.Object, runner, program string) *pyjson.Object {
	frames := map[int64]frame{}
	for _, node := range profile.Objects("nodes") {
		id, _ := pyjson.Whole(node.Get("id"))
		frames[id] = readFrame(node, runner)
	}
	var nodes tally[int64]
	took := profile.List("timeDeltas")
	for i, sampled := range profile.List("samples") {
		if i == len(took) {
			break
		}
		id, _ := pyjson.Whole(sampled)
		micros, _ := pyjson.Whole(took[i])
		nodes.add(id, float64(max(0, micros)))
	}
	var parts tally[string]
	var functions tally[frame]
	for _, id := range nodes.met {
		called, known := frames[id]
		if !known {
			called = readFrame(nil, runner)
		}
		parts.add(called.in, nodes.took[id]/1000)
		functions.add(called, nodes.took[id]/1000)
	}
	all := make([]float64, len(parts.met))
	for i, part := range parts.met {
		all[i] = parts.took[part]
	}
	busy := cmp.Or(pynum.Sum(all), 1) - parts.took[waiting]
	share := func(milliseconds float64) float64 { return pynum.Round(100*milliseconds/busy, 1) }

	groups, listed := &pyjson.Object{}, []any{}
	for _, part := range parts.longest() {
		if part != waiting {
			groups.Set(part, pyjson.Obj("milliseconds", pynum.RoundInt(parts.took[part]), "share_percent", share(parts.took[part])))
		}
	}
	var lines []string
	if program != "" {
		lines = strings.Split(program, "\n")
	}
	longest := functions.longest()
	for _, one := range longest[:min(len(longest), mostFunctions)] {
		if one.in == waiting {
			continue
		}
		var code any
		if one.in == inRunner && one.line >= 0 && one.line < int64(len(lines)) {
			code = part([]rune(lines[one.line]), one.column)
		}
		listed = append(listed, pyjson.Obj(
			"group", one.in, "function", one.name, "milliseconds", pynum.RoundInt(functions.took[one]), "share_percent", share(functions.took[one]), "code", code,
		))
	}
	return pyjson.Obj("milliseconds", pynum.RoundInt(busy), "groups", groups, "functions", listed)
}

// part is the start of the code at a column of a line.
func part(line []rune, column int64) string {
	from := min(max(0, column), int64(len(line)))
	return string(line[from:min(column+startOfCode, int64(len(line)))])
}
