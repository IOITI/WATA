package autopsy

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

func list(value any) []any {
	found, _ := value.([]any)
	return found
}

func objects(value any) []*pyjson.Object {
	if value == nil {
		return nil
	}
	found := []*pyjson.Object{}
	for _, entry := range list(value) {
		found = append(found, object(entry))
	}
	return found
}

func barsOf(value any) []Bar {
	var found []Bar
	for _, entry := range list(value) {
		if row := list(entry); row[4] != nil {
			found = append(found, Bar{Start: real(row[0]), High: real(row[2]), Low: real(row[3]), Close: real(row[4])})
		}
	}
	return found
}

func optionalOf(value any) *pyjson.Object {
	found, _ := value.(*pyjson.Object)
	return found
}

// runs is what the glue reads of the backtests, from a question.
type runs struct {
	given *pyjson.Object
	saved any
}

func (r *runs) Kept(string, string) *pyjson.Object { return optionalOf(r.given.Get("kept")) }
func (r *runs) Keep(_, file string, content *pyjson.Object) error {
	r.saved = []any{file, content}
	return nil
}
func (r *runs) Request(string) (*pyjson.Object, error) { return object(r.given.Get("request")), nil }
func (r *runs) State(string) (string, error)           { return r.given.Get("state").(string), nil }
func (r *runs) Settings(string) (*pyjson.Object, error) {
	return object(r.given.Get("settings")), nil
}
func (r *runs) Trades(string) ([]*pyjson.Object, error) { return objects(r.given.Get("trades")), nil }
func (r *runs) Days(string) ([]*pyjson.Object, error)   { return objects(r.given.Get("days")), nil }
func (r *runs) Signals(string) ([]*pyjson.Object, error) {
	if r.given.Get("signals") == nil {
		return nil, refuse.NotPossiblef("No signals")
	}
	return objects(r.given.Get("signals")), nil
}

type box bool

func (b box) InLockBox(pytime.Date, pytime.Date) bool { return bool(b) }

func answer(fn string, given any) (any, error) {
	g := object(given)
	switch fn {
	case "features":
		var raised *float64
		if x, ok := number(g.Get("raised")); ok {
			raised = &x
		}
		found, err := tradeFeatures(object(g.Get("trade")), raised, barsOf(g.Get("bars")), objects(g.Get("day")),
			object(g.Get("regime")))
		if err != nil {
			return nil, err
		}
		written := pyjson.Obj()
		for _, name := range slices.Sorted(maps.Keys(found)) {
			written.Set(name, found[name])
		}
		return written, nil
	case "autopsy":
		bars := object(g.Get("bars"))
		seed, _ := pyjson.Whole(g.Get("seed"))
		return Of(objects(g.Get("trades")), objects(g.Get("signals")), objects(g.Get("days")),
			func(day string) []Bar { return barsOf(bars.Get(day)) }, real(g.Get("delay")), seed)
	case "run":
		r := &runs{given: g}
		var lockBox LockBox
		if locked := g.Get("locked"); locked != nil {
			lockBox = box(locked.(bool))
		}
		id := g.Get("id").(string)
		found, err := Run(context.Background(), r, func(_ context.Context, _, _ string, day pytime.Date) ([]Bar, error) {
			held := object(g.Get("bars")).Get(day.String())
			if held == nil {
				return nil, errors.New("unreadable")
			}
			return barsOf(held), nil
		}, lockBox, id)
		if err != nil {
			return nil, err
		}
		return []any{found, r.saved, Seed(id)}, nil
	case "tail":
		s, err := settings.Read(object(g.Get("settings")))
		if err != nil {
			return nil, err
		}
		seed, _ := pyjson.Whole(g.Get("seed"))
		return Tail(objects(g.Get("run_days")), objects(g.Get("twin_days")), objects(g.Get("twin_trades")), &s, seed,
			objects(g.Get("run_trades"))), nil
	case "replay":
		s, err := settings.Read(object(g.Get("settings")))
		if err != nil {
			return nil, err
		}
		var day []dayTrade
		optional := func(value any) *float64 {
			if x, ok := number(value); ok {
				return &x
			}
			return nil
		}
		for _, one := range objects(g.Get("day")) {
			day = append(day, dayTrade{real(one.Get("result")), real(one.Get("best")),
				optional(one.Get("opened")), optional(one.Get("closed"))})
		}
		r := dayRulesOf(&s)
		result, ended := replay(day, &r, g.Get("bound").(string), nil)
		return []any{result, ended}, nil
	case "decomposition":
		four := list(given)
		return Decomposition(optionalOf(four[0]), optionalOf(four[1]), optionalOf(four[2]), optionalOf(four[3])), nil
	}
	panic(fn)
}

func TestTheAutopsyAndTheTailArePythons(t *testing.T) {
	for _, subject := range []string{"features", "autopsy", "run", "tail", "replay", "decomposition"} {
		t.Run(subject, func(t *testing.T) { asked(t, subject, answer) })
	}
}

// Four days on each side of a cut are enough, and of two cuts that separate as much, the first is kept.
func TestTheCutChosenOnTheEdge(t *testing.T) {
	var rows []row
	for i := range 24 {
		value := float64(i / 8) // three values: the quartiles cut at 0 and 1
		rows = append(rows, row{day: []string{"a", "b", "c", "d"}[i%4], result: value,
			features: map[string]any{"move_5": value}})
	}
	cut, difference, found := choose(rows, feature{name: "move_5", number: true})
	// Above 0: 1.5 against 0; above 1: 2 against 0.5.
	if !found || cut != 0.0 || difference != 1.5 {
		t.Error(cut, difference, found)
	}
}
