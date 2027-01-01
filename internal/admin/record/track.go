package record

import (
	"cmp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/research/experiments"
)

// A kept conclusion is a claim about days not yet seen; its forward check is the only test of it that no choice was
// fitted to. A share is only given from leastForShare judged checks: two of three says nothing.
const (
	leastForShare = 5
	agent         = "the AI agent"
	operator      = "the operator"
)

// MakerOf is who made an experiment: the admin's AI agent (any of its conversations), an MCP token by its name, the
// operator, or unknown.
func MakerOf(experiment *experiments.Experiment) string {
	via, _ := experiment.MadeVia.(string)
	if strings.HasPrefix(via, "agent:") {
		return agent
	}
	if via == "" && experiment.MadeBy == "operator" { // opened on a page of the console
		return operator
	}
	return cmp.Or(via, "unknown")
}

// How a forward check stands, in one word.
const (
	held = iota
	watch
	broken
	tooEarly
	nothingToJudge
	kinds
)

// Group is the record of a family, of a maker, or of all of them.
type Group struct {
	Experiments                int
	Trials                     int64
	Open, Kept                 int
	Rejected, Inconclusive     int
	KeptMetBar, KeptAgainstBar int
	Active                     int
	forward                    [kinds]int
}

// Held, Watch, Broken, TooEarly and NothingToJudge count how the forward checks stand.
func (g *Group) Held() int           { return g.forward[held] }
func (g *Group) Watch() int          { return g.forward[watch] }
func (g *Group) Broken() int         { return g.forward[broken] }
func (g *Group) TooEarly() int       { return g.forward[tooEarly] }
func (g *Group) NothingToJudge() int { return g.forward[nothingToJudge] }

// HeldShare is the share (%) of the judged checks that held; ok false under five of them.
func (g *Group) HeldShare() (share int64, ok bool) {
	judged := g.Held() + g.Watch() + g.Broken()
	if judged < leastForShare {
		return 0, false
	}
	return pynum.RoundInt(float64(g.Held()) / float64(judged) * 100), true
}

// Object is the group as it is answered.
func (g *Group) Object() *pyjson.Object {
	return g.into(pyjson.Obj())
}

func (g *Group) into(o *pyjson.Object) *pyjson.Object {
	var share any
	if found, ok := g.HeldShare(); ok {
		share = found
	}
	return o.Set("experiments", g.Experiments).Set("trials", g.Trials).Set("open", g.Open).Set("kept", g.Kept).
		Set("rejected", g.Rejected).Set("inconclusive", g.Inconclusive).
		Set("kept_met_bar", g.KeptMetBar).Set("kept_against_bar", g.KeptAgainstBar).
		Set("forward", pyjson.Obj("active", g.Active, "held", g.Held(), "watch", g.Watch(), "broken", g.Broken(),
			"too_early", g.TooEarly(), "nothing_to_judge", g.NothingToJudge())).
		Set("held_share", share)
}

func (g *Group) count(experiment *experiments.Experiment, check *pyjson.Object) {
	g.Experiments++
	g.Trials += experiment.Trials
	switch experiment.Verdict {
	case "":
		g.Open++
	case experiments.Kept:
		g.Kept++
		checks, _ := experiment.Checks.(*pyjson.Object)
		if checks == nil {
			break
		}
		switch checks.Get("bar") {
		case "pass":
			g.KeptMetBar++
		case "fail":
			g.KeptAgainstBar++
		}
	case experiments.Rejected:
		g.Rejected++
	case experiments.Inconclusive:
		g.Inconclusive++
	}
	if check == nil || check.Len() == 0 {
		return
	}
	kind := nothingToJudge
	switch check.Get("verdict") {
	case "as_expected", "better_than_expected", "ahead":
		kind = held
	case "watch":
		kind = watch
	case "broken", "behind":
		kind = broken
	case nil, "too_early", "even":
		// A portfolio no further from its best member alone than chance: its days said neither.
		kind = tooEarly
	}
	g.forward[kind]++
	if check.Get("state") == "active" {
		g.Active++
	}
}

// Named is the group of a family or of a maker.
type Named struct {
	Name string
	Group
}

// Record is the research's track record: every family and every maker, the most tried first, and all of them together.
type Record struct {
	Families, Makers []*Named
	Total            Group
}

// Object is the record as it is answered.
func (r *Record) Object() *pyjson.Object {
	written := func(key string, groups []*Named) []any {
		found := make([]any, len(groups))
		for i, group := range groups {
			found[i] = group.into(pyjson.Obj(key, group.Name))
		}
		return found
	}
	return pyjson.Obj("families", written("family", r.Families), "makers", written("maker", r.Makers),
		"total", r.Total.Object())
}

// Of counts the record of the experiments, checks being each experiment's newest forward check, in short, by its id.
func Of(all []*experiments.Experiment, checks map[string]*pyjson.Object) *Record {
	record := &Record{}
	families, makers := map[string]*Named{}, map[string]*Named{}
	group := func(in map[string]*Named, list *[]*Named, name string) *Group {
		if in[name] == nil {
			in[name] = &Named{Name: name}
			*list = append(*list, in[name])
		}
		return &in[name].Group
	}
	for _, experiment := range all {
		check := checks[experiment.ID]
		group(families, &record.Families, experiment.Family).count(experiment, check)
		group(makers, &record.Makers, MakerOf(experiment)).count(experiment, check)
		record.Total.count(experiment, check)
	}
	ordered := func(a, b *Named) int { return cmp.Or(cmp.Compare(b.Trials, a.Trials), cmp.Compare(a.Name, b.Name)) }
	slices.SortFunc(record.Families, ordered)
	slices.SortFunc(record.Makers, ordered)
	return record
}

// Family is one family's record, empty for one never tried: what an experiment opened in it is told.
func (r *Record) Family(name string) *pyjson.Object {
	found := &Named{Name: name}
	for _, group := range r.Families {
		if group.Name == name {
			found = group
		}
	}
	return found.into(pyjson.Obj("family", name))
}
