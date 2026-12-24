package replay

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// heldID is the rule that a held run is loaded under: RuleID holds the whole ones.
	heldID = "bench000000b"
	// mostListed is how many of the signals that one script has alone are listed.
	mostListed = 10
)

// Bench is what the benchmark is asked: what the runs of a rule, or of a script, cost the runner on a recorded day. The bars
// are given to it the two ways WATA gives them: all at once, as a backtest does, and to a run that is held, the last ones
// after it, as the engine does.
type Bench struct {
	Of      Asked       // the rule, or the script and its chart; its days are not read
	Day     pytime.Date // the engine's day is the one that holds its noon, in UTC
	Heap    int         // the runner's, in megabytes
	Repeat  int         // how many times the whole day is loaded: the first one compiles the script
	Appends int         // how many of its last bars are added one at a time
	Full    bool        // every alert and every plot is kept and answered, not only what the rule reads
	Against string      // another script, by its id, whose signals are set beside the first's
	Profile bool        // where the time of a whole run goes
}

// Print answers as the command does, in JSON on out or, when it is refused, on wrong, and gives its exit code.
func (b Bench) Print(ctx context.Context, find func() (*Place, error), out, wrong io.Writer) int {
	return b.Of.print(ctx, find, b.Run, out, wrong)
}

// Run measures. A script that fails on its bars is an answer too, which says where.
func (b Bench) Run(ctx context.Context, place *Place) (*pyjson.Object, error) {
	r, err := b.Of.prepare(place, b.Heap)
	if err != nil {
		return nil, err
	}
	defer r.prices.Close()
	noon := b.Day.At(12, 0, 0, time.UTC).Unix()
	day, rule, asked := EngineDays(Span{noon, noon + 1}, r.restart)[0], r.program.Rule, "what the rule reads"
	if b.Full {
		asked = "every alert and plot"
	}
	found := pyjson.Obj(
		"rule", pyjson.Obj(
			"id", rule.ID, "name", rule.Name, "asset", rule.Asset.String(), "side", string(rule.Side), "bars", rule.Bars.Label(),
			"script", pyjson.Obj("id", rule.Script.ID, "version", rule.Script.Version),
		),
		"day", pyjson.Obj("from", moment(day.Start), "to", moment(day.End), "history_days", r.historyDays), "asked", asked,
	)
	err = b.measure(ctx, place, r, day, found)
	if failed, is := errors.AsType[*runner.Failed](err); is {
		return found.Set("error", failed.Error()).Set("where", failed.Said), nil
	} else if err != nil {
		return nil, err
	}
	return found, nil
}

// measure sets what it measures in found as it goes: what is known when a script fails is said all the same.
func (b Bench) measure(ctx context.Context, place *Place, r *ready, day Span, found *pyjson.Object) error {
	measured, signals, err := b.costs(ctx, place, r, r.program, day)
	if err != nil {
		return err
	}
	found.Set("measured", measured)
	if b.Profile {
		profile, err := b.profile(ctx, place, r, day)
		if err != nil {
			return err
		}
		found.Set("profile", profile)
	}
	if b.Against == "" {
		return nil
	}
	script, err := place.Scripts.Script(b.Against)
	if err != nil {
		return err
	}
	other := r.program.Rule
	if other.Script, other.Libraries, err = r.rules.Pin(b.Against, script.Version); err != nil {
		return err
	}
	program, err := r.rules.Program(other)
	if err != nil {
		return err
	}
	measured, others, err := b.costs(ctx, place, r, program, day)
	if err != nil {
		return err
	}
	found.Set("against", pyjson.Obj(
		"script", pyjson.Obj("id", b.Against, "name", script.Name, "version", script.Version), "measured", measured, "signals", compared(signals, others),
	))
	return nil
}

func (b Bench) session(place *Place, r *ready, program *pine.Program) (*Session, error) {
	return New(program, r.prices, Options{Command: r.command, HistoryDays: r.historyDays, Lean: !b.Full, Messages: b.Of.Messages, Log: place.Log})
}

// costs are what the runs of a program take on the day, and the signals its whole run gives.
func (b Bench) costs(ctx context.Context, place *Place, r *ready, program *pine.Program, day Span) (*pyjson.Object, []signal, error) {
	s, err := b.session(place, r, program)
	if err != nil {
		return nil, nil, err
	}
	made, err := s.chart(ctx, day)
	if err != nil {
		return nil, nil, err
	}
	if len(made) <= b.Appends {
		return nil, nil, fmt.Errorf("The day has %d bars: fewer than the %d to add one at a time", len(made), b.Appends)
	}
	defer s.Stop()
	if err := s.Start(ctx); err != nil {
		return nil, nil, err
	}
	empty := held(ctx, s.runner)
	whole, signals, err := b.whole(ctx, s, made, day)
	if err != nil {
		return nil, nil, err
	}
	// In a runner of its own: what a held run takes is read from its process, which the whole runs left large.
	if err := s.Start(ctx); err != nil {
		return nil, nil, err
	}
	continued, err := b.continued(ctx, s, made)
	if err != nil {
		return nil, nil, err
	}
	return pyjson.Obj(
		"bars", len(made), "history_from", moment(s.loaded.Start), "runner", s.Versions().Object(), "memory_at_start_mb", pyjson.OrNull(empty),
		"whole", whole, "continued", continued,
	), signals, nil
}

// whole are the costs of a backtest's way: every bar at once.
func (b Bench) whole(ctx context.Context, s *Session, made []bars.Candle, day Span) (*pyjson.Object, []signal, error) {
	load := s.load(made, false)
	var runs []*pyjson.Object
	var said *pyjson.Object
	for range max(1, b.Repeat) {
		answer, cost, err := timed(ctx, s.runner, load.Message(made))
		if err != nil {
			return nil, nil, err
		}
		said, runs = answer, append(runs, cost.object().Set("memory_mb", pyjson.OrNull(held(ctx, s.runner))))
	}
	answer, points := runner.ReadAnswer(said), 0
	for title := range answer.Plots.Keys() {
		points += answer.Plots.In(title).Len()
	}
	signals := signalsOf(s.alerts(answer, &Day{Span: day, Bars: made}, nil, false))
	return pyjson.Obj(
		"runs", runs, "alerts_answered", len(answer.Alerts), "signals", len(signals), "plots_answered", points, "signal_list", listed(signals),
	), signals, nil
}

// continued are the costs of the engine's way: a run held, that each of the last bars continues, then checked.
func (b Bench) continued(ctx context.Context, s *Session, made []bars.Candle) (*pyjson.Object, error) {
	// The command reads a number under 1 as Python counts from the end of a list: so many bars are held, and the rest added.
	first := len(made) - b.Appends
	if b.Appends <= 0 {
		first = min(-b.Appends, len(made))
	}
	load := s.load(made[:first], false)
	load.Rule, load.Continued = heldID, new(true)
	before := held(ctx, s.runner)
	answer, loaded, err := timed(ctx, s.runner, load.Message(load.Bars))
	if err != nil {
		return nil, err
	}
	var more *float64
	if after := held(ctx, s.runner); before != nil && after != nil {
		more = new(pynum.Round(*after-*before, 1))
	}
	var milliseconds, answered []int64
	var seconds []float64
	for place := first; place < len(made); place++ {
		_, cost, err := timed(ctx, s.runner, pyjson.Obj("op", "append", "rule", heldID, "bars", made[place:place+1]))
		if err != nil {
			return nil, err
		}
		milliseconds, seconds, answered = append(milliseconds, cost.milliseconds), append(seconds, cost.seconds), append(answered, cost.answered)
	}
	checked, check, err := timed(ctx, s.runner, pyjson.Obj("op", "check", "rule", heldID))
	if err != nil {
		return nil, err
	}
	if len(milliseconds) == 0 {
		return nil, errors.New("no median for empty data")
	}
	return pyjson.Obj(
		"continued", answer.Get("continued"), "whole", answer.Get("whole"), "load", loaded.object(), "held_mb", pyjson.OrNull(more),
		"appends", pyjson.Obj("bars", len(milliseconds), "milliseconds", spread(milliseconds), "seconds", spread(seconds), "answered_bytes", spread(answered)),
		"check", check.object().Set("compared", checked.Get("compared")).Set("same", checked.Get("same")).Set("memory_mb", pyjson.OrNull(held(ctx, s.runner))),
	), nil
}

// cost is what one request took.
type cost struct {
	milliseconds   int64   // of the run, as the runner counts them
	seconds        float64 // with the request written and the answer read
	sent, answered int64   // bytes
}

func (c cost) object() *pyjson.Object {
	return pyjson.Obj("milliseconds", c.milliseconds, "seconds", c.seconds, "sent_bytes", c.sent, "answered_bytes", c.answered)
}

// timed makes a request, and says what it cost.
func timed(ctx context.Context, r *runner.Runner, message *pyjson.Object) (*pyjson.Object, cost, error) {
	started := time.Now()
	answer, err := r.Request(ctx, message)
	took := time.Since(started)
	if err != nil {
		return nil, cost{}, err
	}
	milliseconds, _ := pyjson.Whole(answer.Get("milliseconds"))
	return answer, cost{milliseconds, pynum.Round(took.Seconds(), 4), size(message), size(answer)}, nil
}

// size is how long a message is, written as the runner is sent it.
func size(message *pyjson.Object) int64 {
	text := pyjson.MustMarshal(message, pyjson.Style{Compact: true, Default: func(value any) (any, error) {
		made, _ := value.([]bars.Candle)
		return runner.Text(made, true)
	}})
	return int64(len(text))
}

// held is what the runner's process holds now, in megabytes: as the kernel says or, where it has no such file, as ps does. Nil
// when neither says it.
func held(ctx context.Context, r *runner.Runner) *float64 {
	if memory, known := r.Memory(); known {
		return &memory.Held
	}
	pid, running := r.PID()
	if !running {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	said, err := exec.CommandContext(ctx, "ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return nil
	}
	kilobytes, err := strconv.Atoi(strings.TrimSpace(string(said)))
	if err != nil {
		return nil
	}
	return new(pynum.Round(float64(kilobytes)/1024, 1))
}

// spread is the middle of values, what 95 in a hundred of them do not pass, and the most. Whole numbers stay so, but halfway
// between two.
func spread[N int64 | float64](values []N) *pyjson.Object {
	slices.Sort(values)
	said := func(value N) any {
		if x, is := any(value).(float64); is {
			return pynum.Round(x, 3)
		}
		return value
	}
	count := len(values)
	middle := said(values[count/2])
	if count%2 == 0 {
		middle = pynum.Round((float64(values[count/2-1])+float64(values[count/2]))/2, 3)
	}
	return pyjson.Obj("median", middle, "p95", said(values[min(count-1, int(0.95*float64(count)))]), "max", said(values[count-1]))
}

// signal is one that a script gives.
type signal struct {
	bar        string // when it opened
	title      *string
	action     pine.Action // "" when it is no signal after all
	confidence *float64
}

// signalsOf are those of a day's alerts, bar after bar.
func signalsOf(alerts []Alert) []signal {
	slices.SortStableFunc(alerts, func(a, b Alert) int { return cmp.Compare(a.Bar.OpenTime, b.Bar.OpenTime) })
	var found []signal
	for _, alert := range alerts {
		if made := alert.Candidate; made != nil {
			found = append(found, signal{moment(alert.Bar.OpenTime / 1000), made.Title, made.Action, made.Confidence})
		}
	}
	return found
}

// listed are signals as an answer has them, a list for each.
func listed(signals []signal) []any {
	lists := make([]any, len(signals))
	for i, one := range signals {
		list := []any{one.bar, pyjson.OrNull(one.title), nil, pyjson.OrNull(one.confidence)}
		if one.action != "" {
			list[2] = string(one.action)
		}
		lists[i] = list
	}
	return lists
}

// compared sets the signals of two scripts on the same bars side by side: they are the same, or each has some alone.
func compared(first, second []signal) *pyjson.Object {
	alone := func(of, other []signal) []signal {
		of = slices.DeleteFunc(slices.Clone(of), func(one signal) bool {
			return slices.ContainsFunc(other, func(another signal) bool { return inOrder(one, another) == 0 })
		})
		slices.SortFunc(of, inOrder)
		return slices.CompactFunc(of, func(a, b signal) bool { return inOrder(a, b) == 0 })
	}
	ours, theirs := alone(first, second), alone(second, first)
	return pyjson.Obj(
		"same", len(ours)+len(theirs) == 0, "first", len(first), "second", len(second),
		"only_first", listed(ours[:min(len(ours), mostListed)]), "only_second", listed(theirs[:min(len(theirs), mostListed)]),
	)
}

func inOrder(a, b signal) int {
	return cmp.Or(cmp.Compare(a.bar, b.bar), noneFirst(a.title, b.title), cmp.Compare(a.action, b.action), noneFirst(a.confidence, b.confidence))
}

func noneFirst[T cmp.Ordered](a, b *T) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	return cmp.Compare(*a, *b)
}
