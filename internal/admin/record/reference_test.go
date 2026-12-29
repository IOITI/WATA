package record

import (
	"testing"

	"github.com/IOITI/wata/internal/admin/paired"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/experiments"
)

func answer(fn string, given any) (any, error) {
	g, _ := given.(*pyjson.Object)
	list := func(value any) []any {
		found, _ := value.([]any)
		return found
	}
	switch fn {
	case "board":
		var checks []*pyjson.Object
		for _, check := range list(g.Get("checks")) {
			checks = append(checks, check.(*pyjson.Object))
		}
		return Board(checks, list(g.Get("champion"))), nil
	case "sign":
		wins, _ := pyjson.Whole(list(given)[0])
		losses, _ := pyjson.Whole(list(given)[1])
		return pyjson.OrNull(paired.SignTest(int(wins), int(losses))), nil
	case "record":
		var all []*experiments.Experiment
		for _, entry := range list(g.Get("experiments")) {
			e := entry.(*pyjson.Object)
			trials, _ := pyjson.Whole(e.Get("trials"))
			verdict, _ := e.Get("verdict").(string)
			all = append(all, &experiments.Experiment{ID: e.Get("id").(string), Family: e.Get("family").(string),
				MadeVia: e.Get("made_via"), Trials: trials, Verdict: verdict, Checks: e.Get("checks")})
		}
		checks := map[string]*pyjson.Object{}
		if found, is := g.Get("checks").(*pyjson.Object); is {
			for id, check := range found.All() {
				checks[id] = check.(*pyjson.Object)
			}
		}
		record := Of(all, checks)
		return []any{record.Object(), record.Family(g.Get("family").(string))}, nil
	}
	panic(fn)
}

func TestTheBoardAndTheRecordArePythons(t *testing.T) {
	for _, subject := range []string{"board", "record"} {
		t.Run(subject, func(t *testing.T) { asked(t, subject, answer) })
	}
}
