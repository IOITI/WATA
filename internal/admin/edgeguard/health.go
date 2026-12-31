package edgeguard

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/edgewatch"
	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/backtest/figures"
	"github.com/IOITI/wata/internal/pytext"
)

// silentAfter is how long the guard may not have judged before it is said to be unable to pause anything.
const silentAfter = 5 * time.Minute

// Silent says whether the guard is on and has not judged lately.
func Silent(judged *Judgements, age time.Duration, guardOn bool) bool {
	return guardOn && (judged == nil || age > silentAfter)
}

// Health is Edge Watch's line of the services' health: nothing while it watches nothing and the guard is off.
func (w *Watch) Health(context.Context) (health.Entry, bool) {
	guardOn, err := w.GuardOn()
	if err != nil {
		return health.Entry{ID: "edge_watch", Name: "Edge Watch", Status: health.Unknown, Detail: "Not read: " + err.Error()}, true
	}
	judged, age := w.State()
	status, detail := said(judged, age, guardOn)
	if detail == "" {
		return health.Entry{}, false
	}
	return health.Entry{ID: "edge_watch", Name: "Edge Watch", Status: status, Detail: detail}, true
}

type realTrack struct {
	named     string
	judgement *edgewatch.Judgement
}

func (r realTrack) said() string {
	return r.named + ": " + strings.ToLower(edgewatch.Label(r.judgement.Verdict)) + " after " + counted(r.judgement.N, "trade")
}

// unable is why the guard could never pause on a track, whatever its trades do; "" when it could.
func (r realTrack) unable() string {
	j := r.judgement
	switch {
	case j.Verdict == edgewatch.NoModel:
		why := "too few days or trades"
		if len(j.Reasons) > 0 {
			why = j.Reasons[0]
		}
		return "its reference cannot be drawn from (" + why + ")"
	case j.Verdict == edgewatch.NoEdge:
		return "its reference does no better than random entries"
	case j.Model != nil && j.Model.Reference.Sample == figures.TooFew:
		return "its reference rests on too few trades or days (30 trades and 20 days at least)"
	case len(j.RuleDiffers) > 0:
		return edgewatch.AnotherRule(j.RuleDiffers) + "; make a run from the rule and set it as its reference"
	case len(j.SettingsDiffer) > 0:
		return "the live settings are not its reference's (" +
			strings.Join(j.SettingsDiffer[:min(4, len(j.SettingsDiffer))], ", ") + "); make the reference again under them"
	}
	return ""
}

// said is what health says of the judgements; no detail when it says nothing.
func said(judged *Judgements, age time.Duration, guardOn bool) (health.Status, string) {
	if Silent(judged, age, guardOn) {
		return health.Warning, "The edge guard is on and Edge Watch has not judged the live trades lately"
	}
	if judged == nil {
		return health.OK, ""
	}
	var reals []realTrack
	if judged.Live != nil && judged.Live.Real != nil {
		reals = append(reals, realTrack{"The live trades", judged.Live.Real.Judgement})
	}
	for _, entry := range judged.Rules {
		if entry.Real != nil {
			reals = append(reals, realTrack{"The real trades of rule " + pytext.ReprOf(entry.Name), entry.Real.Judgement})
		}
	}
	var worrying []realTrack
	for _, one := range reals {
		if notable(one.judgement.Verdict) {
			worrying = append(worrying, one)
		}
	}
	slices.SortStableFunc(worrying, func(a, b realTrack) int {
		rank := func(r realTrack) int {
			if r.judgement.Verdict == edgewatch.Broken {
				return 0
			}
			return 1
		}
		return cmp.Compare(rank(a), rank(b))
	})
	if len(worrying) > 0 {
		reasons := worrying[0].judgement.Reasons
		reasons = reasons[:min(2, len(reasons))]
		if another := edgewatch.AnotherRule(worrying[0].judgement.RuleDiffers); another != "" {
			reasons = append([]string{another}, reasons...)
		}
		return health.Warning, worrying[0].said() + ": " + strings.Join(reasons, "; ")
	}
	if guardOn && len(judged.Unwatched) > 0 {
		var names []string
		for _, rule := range judged.Unwatched[:min(3, len(judged.Unwatched))] {
			names = append(names, pytext.ReprOf(rule.Name))
		}
		return health.Warning, "The edge guard cannot judge the real trades of live rule " + strings.Join(names, ", ") +
			" against its own backtest: it has no reference (make a run from the rule and set it as its reference on the " +
			"run's page)"
	}
	if guardOn {
		for _, one := range reals {
			if why := one.unable(); why != "" {
				return health.Warning, "The edge guard cannot act on " + strings.ToLower(one.named[:1]) + one.named[1:] + ": " + why
			}
		}
	}
	if len(reals) == 0 {
		switch {
		case guardOn:
			return health.Warning, "The edge guard is on with no reference to judge real trades against: set a live rule's " +
				"reference (a run made from the rule), or the live reference (a replay of the signals WATA received), on " +
				"the run's page"
		case len(judged.Rules) == 0:
			return health.OK, ""
		}
		return health.OK, counted(len(judged.Rules), "rule") + " watched on paper; no live reference"
	}
	var all []string
	for _, one := range reals[:min(2, len(reals))] {
		all = append(all, one.said())
	}
	return health.OK, strings.Join(all, "; ")
}

func counted(number int, noun string) string {
	if number == 1 {
		return strconv.Itoa(number) + " " + noun
	}
	return strconv.Itoa(number) + " " + noun + "s"
}
