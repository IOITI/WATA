package portfolio

import (
	"fmt"
	"strings"

	"github.com/IOITI/wata/internal/admin/paired"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/pynum"
)

const (
	leastSessions = 20 // as many as a run is asked for
	leastTrades   = 30
	mostAlike     = 0.5 // two members whose days go together more than this lose together
)

func stateOf(held bool) string {
	if held {
		return verdict.Pass
	}
	return verdict.Fail
}

func (p *Portfolio) sample(days []string) verdict.Check {
	trades := 0
	for _, member := range p.Members {
		trades += member.trades(days)
	}
	return verdict.Check{ID: "sample", Label: "Enough sessions", State: stateOf(len(days) >= leastSessions && trades >= leastTrades),
		Detail: fmt.Sprintf("%d sessions that all of them tested, %d trades; %d and %d are the least that say anything.",
			len(days), trades, leastSessions, leastTrades)}
}

// own is how the members stand alone: shares of what is not believed are not believed.
func (p *Portfolio) own(standings []string) verdict.Check {
	failed, open := []string{}, 0
	for i, member := range p.Members {
		switch standings[i] {
		case verdict.Fail:
			failed = append(failed, member.Name)
		case verdict.Pass:
		default:
			open++
		}
	}
	check := verdict.Check{ID: "members", Label: "Its members, each alone", State: verdict.Pass, Detail: "Each passes every check of its own."}
	switch {
	case len(failed) > 0:
		check.State = verdict.Fail
		check.Detail = fmt.Sprintf("%d of %d not to be believed yet: %s.", len(failed), len(p.Members), strings.Join(failed, ", "))
	case open > 0:
		check.State, check.Detail = verdict.Open, fmt.Sprintf("%d of %d with checks of their own still open.", open, len(p.Members))
	}
	return check
}

// apart is whether they are different strategies, which lose on different days.
func (p *Portfolio) apart(days []string) verdict.Check {
	check := verdict.Check{ID: "apart", Label: "Losing on different days", State: verdict.Pass}
	most, unknown := -1.0, false
	for _, pair := range p.pairs(days) {
		if pair.copies.Near() {
			check.State = verdict.Fail
			check.Detail = fmt.Sprintf("%s and %s take the same trades: %.0f %% of the entries are paired.", pair.one.Name, pair.other.Name, *pair.copies.Share)
			return check
		}
		if pair.correlation == nil {
			unknown = true
			continue
		}
		most = max(most, *pair.correlation)
	}
	check.Detail = fmt.Sprintf("Their days go together by %s at most (1: always, 0: not at all).", pynum.Fixed(most, 2))
	switch {
	case most > mostAlike:
		check.State = verdict.Fail
	case unknown:
		check.State, check.Detail = verdict.Open, fmt.Sprintf("Not known: under %d sessions, or one that hardly trades.", leastCorrelated)
	}
	return check
}

// smoother is what a portfolio is for: a shallower fall than its best member's.
func (p *Portfolio) smoother(days []string, best int) verdict.Check {
	whole, alone := standing(p.Made(days)), standing(p.Members[best].made(days))
	return verdict.Check{ID: "smoother", Label: "A smoother account", State: stateOf(whole.Drawdown > alone.Drawdown || whole.Drawdown == 0),
		Detail: fmt.Sprintf("Worst fall %s %% and %d session%s lost, against %s %% and %d for %s alone.",
			pynum.Fixed(whole.Drawdown, 2), whole.Lost, map[bool]string{false: "s"}[whole.Lost == 1], pynum.Fixed(alone.Drawdown, 2), alone.Lost, p.Members[best].Name)}
}

// worth is whether it makes less than its best member alone, more surely than chance would have it.
func (p *Portfolio) worth(days []string, best int) verdict.Check {
	against := p.against(days, best)
	check := verdict.Check{ID: "worth", Label: "Against its best member alone", State: verdict.Open}
	said := fmt.Sprintf("%s %% against %s %% for %s alone, better on %d sessions and worse on %d: ",
		pynum.Signed(against.One, 2), pynum.Signed(against.Other, 2), p.Members[best].Name, against.Better, against.Worse)
	switch against.Verdict {
	case paired.Ahead:
		check.State, check.Detail = verdict.Pass, said+"more than chance would make."
	case paired.Behind:
		check.State, check.Detail = verdict.Fail, said+"less, more surely than chance would make it."
	case paired.TooFew:
		check.Detail = said + "too few to say."
	default:
		check.Detail = said + "no more apart than chance would have them."
	}
	return check
}

// motivated is whether it needs the days its idea came from; false when it read none of those.
func (p *Portfolio) motivated(days []string) (verdict.Check, bool) {
	rest := p.without(days)
	if rest == nil {
		return verdict.Check{}, false
	}
	total := number(rest.In("portfolio").Get("total_percent"))
	return verdict.Check{ID: "motivated", Label: "Without the days it came from", State: stateOf(total > 0),
		Detail: fmt.Sprintf("%s %% without the %d sessions its idea came from.", pynum.Signed(total, 2), int(number(rest.Get("left_out"))))}, true
}
