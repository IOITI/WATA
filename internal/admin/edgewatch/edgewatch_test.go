package edgewatch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/reference"
)

func text(value any) string {
	return reference.Spaced(reference.Uncounted(string(pyjson.MustMarshal(value, pyjson.Style{}))))
}

func digest(value any) string {
	sum := sha256.Sum256([]byte(text(value)))
	return hex.EncodeToString(sum[:])
}

func object(t *testing.T, document string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(document)
	if err != nil {
		t.Fatal(err)
	}
	o, _ := value.(*pyjson.Object)
	return o
}

func objects(value any) (found []*pyjson.Object) {
	list, _ := value.([]any)
	for _, one := range list {
		found = append(found, one.(*pyjson.Object))
	}
	return found
}

// numbers is nil for null and empty for [], which are two things to a track's test.
func numbers(value any) []float64 {
	list, is := value.([]any)
	if !is {
		return nil
	}
	found := make([]float64, len(list))
	for i, one := range list {
		found[i], _ = pyjson.Number(one)
	}
	return found
}

func strs(value any) (found []string) {
	list, _ := value.([]any)
	for _, one := range list {
		found = append(found, one.(string))
	}
	return found
}

type modelCase struct {
	In     string   `json:"in"`
	Blocks string   `json:"blocks"`
	Model  string   `json:"model"`
	Usable bool     `json:"usable"`
	Tracks []string `json:"tracks"`
}

func checkModel(t *testing.T, c modelCase) error {
	in := object(t, c.In)
	blocks := DayBlocks(objects(in.Get("days")), objects(in.Get("trades")))
	if got := digest(rows(blocks)); got != c.Blocks {
		return fmt.Errorf("%s: the blocks are %s", c.In, text(rows(blocks)))
	}
	options := in.Get("options").(*pyjson.Object)
	paths, _ := pyjson.Whole(options.Get("paths"))
	h1, _ := pyjson.Whole(options.Get("h1_paths"))
	sure, _ := pyjson.Number(options.Get("alpha"))
	baseline, _ := in.Get("baseline").(*pyjson.Object)
	model := Drawing{Paths: int(paths), H1Paths: int(h1), Alpha: sure}.Build(blocks, baseline, in.Get("run_id").(string))
	if digest(model.Object()) != c.Model || model.Usable != c.Usable {
		return fmt.Errorf("%s: the model is %s", c.In, text(model.Object()))
	}
	// What is judged later is the model read back from its file.
	kept, err := ReadModel(object(t, text(model.Object())))
	if err != nil {
		return fmt.Errorf("%s: %w", c.In, err)
	}
	if got := text(kept.Object()); got != text(model.Object()) {
		return fmt.Errorf("%s: read back as %s", c.In, got)
	}
	none := in.List("none")
	for i, track := range objects(in.Get("tracks")) {
		against := kept
		if i < len(none) && none[i] == true {
			against = nil
		}
		results, differ := numbers(track.Get("results")), strs(track.Get("differ"))
		var j *Judgement
		if tested := numbers(track.Get("tested")); tested != nil {
			j = JudgeRestarted(against, results, tested, differ)
		} else {
			j = Judge(against, results, differ)
		}
		want := object(t, c.Tracks[i])
		got := pyjson.Obj("judgement", digest(j.Object()), "verdict", j.Verdict, "reasons", j.Reasons,
			"summary", digest(j.Summary()), "guard", j.GuardRefusal(), "unmet", ReadinessUnmet(j),
			"said", Said("the live trades", j))
		if text(got) != text(want) {
			return fmt.Errorf("%s\ntrack %s: got %s\nwanted %s\nwhole %s", c.In, text(track), text(got), c.Tracks[i], text(j.Object()))
		}
	}
	return nil
}

func TestModelsAndVerdictsArePythons(t *testing.T) {
	reference.Each(t, "models", func(c modelCase) error { return checkModel(t, c) })
	reference.Each(t, "cusum", func(c modelCase) error { return checkModel(t, c) })
	reference.Each(t, "edges", func(c modelCase) error { return checkModel(t, c) })
}

func TestTheSettingsThatDifferArePythons(t *testing.T) {
	reference.Each(t, "settings", func(c struct{ In, Want string }) error {
		in := object(t, c.In)
		ran, _ := in.Get("reference").(*pyjson.Object)
		live, _ := in.Get("live").(*pyjson.Object)
		if got := text(SettingsDiffer(ran, live)); got != c.Want {
			return fmt.Errorf("%s: got %s, wanted %s", c.In, got, c.Want)
		}
		return nil
	})
}

func TestAModelThatIsNotOneIsRefused(t *testing.T) {
	for _, document := range []string{`{}`, `{"reference": 3}`,
		`{"usable": true, "reference": {"days": 1, "trades": 1}}`,
		`{"usable": false, "reference": {"days": 1, "trades": 1}, "test": {"h": 1}}`,
		`{"usable": false, "reference": {"days": 1, "trades": 1}, "cone": {"n": [], "cumulative": [], "drawdown": [], "streak_at_least": []}}`,
		`{"usable": false, "reference": {"days": 1, "trades": 1}, "horizon": 1, "cone": {"n": [1], "cumulative": [[1]], "drawdown": [[1]], "streak_at_least": [[]]}}`,
	} {
		if m, err := ReadModel(object(t, document)); err == nil {
			t.Errorf("%s was read as %s", document, text(m.Object()))
		}
	}
}

func TestTheGridEndsAtTheHorizon(t *testing.T) {
	if got := grid(400); got[0] != 1 || got[49] != 50 || got[50] != 55 || got[len(got)-1] != 400 {
		t.Errorf("grid(400) is %v", got)
	}
	if got := grid(203); !slices.Equal(got[len(got)-2:], []int{200, 203}) {
		t.Errorf("grid(203) ends %v", got[len(got)-4:])
	}
}

// A rank is rare under one path in twenty, not at it.
func TestARankAtItsBoundIsNotRare(t *testing.T) {
	at, under := pynum.Real(5), pynum.Real(4.999)
	if rare(&at) || !rare(&under) || rare(nil) {
		t.Error("the bound of a rare rank moved")
	}
}

func BenchmarkBuild(b *testing.B) {
	blocks := make([][]float64, 60)
	for i := range blocks {
		blocks[i] = []float64{0.5, -3, float64(i%7) - 2, 2}
	}
	baseline := pyjson.Obj("totals", []any{-40.0}, "trades", []any{int64(240)})
	for b.Loop() {
		Build(blocks, baseline, "bench")
	}
}
