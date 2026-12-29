package portfolio

import (
	"slices"

	"github.com/IOITI/wata/internal/admin/assumed"
	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/dayresults"
	"github.com/IOITI/wata/internal/admin/paired"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Portfolio is several strategies on one account, each on its share of it, put back every morning.
type Portfolio struct {
	Members []*Member
	Capital float64
	Limits  Limits
	// Kinds are the types of the sessions, as the Market days have them: {"days": {day: {"shape", "size"}}}. It may be nil.
	Kinds *pyjson.Object
	// Locked says whether the lock box holds a day: none of those is read.
	Locked func(day string) bool
	// Motivating are the days that gave the experiment its idea.
	Motivating []string
	// Models are what the members rest on that nobody recorded.
	Models []assumed.Model
	Seed   int64
}

// Shared are the sessions that all of its members tested, the lock box's left out, and how many that is.
func (p *Portfolio) Shared() (days []string, locked int) {
	all := common(p.Members...)
	if p.Locked == nil {
		return all, 0
	}
	days = slices.DeleteFunc(slices.Clone(all), p.Locked)
	return days, len(all) - len(days)
}

// Made is what the portfolio makes of each of these sessions, in percent of the account: each member's day on its share. What
// is not shared out stays in cash.
func (p *Portfolio) Made(days []string) []float64 {
	found := make([]float64, len(days))
	for i, day := range days {
		for _, member := range p.Members {
			found[i] += float64(member.Days[day].Made*member.Share) / 100
		}
	}
	return found
}

// Best is the place of the member that alone, on the whole account, came to the most over these sessions.
func (p *Portfolio) Best(days []string) int {
	best, most := 0, 0.0
	for i, member := range p.Members {
		if total := standing(member.made(days)).Total; i == 0 || total > most {
			best, most = i, total
		}
	}
	return best
}

// Listed are days and what each made, as two runs are compared on them.
func Listed(days []string, made []float64) []any {
	found := make([]any, len(days))
	for i, day := range days {
		found[i] = []any{day, made[i]}
	}
	return found
}

// against sets the portfolio's sessions beside those of its best member alone.
func (p *Portfolio) against(days []string, best int) *paired.Days {
	return paired.Against(Listed(days, p.Made(days)), Listed(days, p.Members[best].made(days)), p.Seed)
}

// Object is the portfolio read whole, on the sessions all of its members tested.
func (p *Portfolio) Object() *pyjson.Object {
	days, locked := p.Shared()
	made := p.Made(days)
	answer := pyjson.Obj("sessions", len(days), "first", nil, "last", nil, "locked", locked, "partial", p.partial(days), "capital", p.Capital,
		"portfolio", nil, "best", nil, "against_best", nil, "range", nil, "members", p.members(days), "pairs", []any{},
		"by_day", []any{}, "by_shape", nil, "by_size", nil, "shared_limit", nil, "without_motivating", nil,
		"assumed", assumed.Objects(p.Models...))
	if len(days) == 0 {
		return answer
	}
	whole, best := standing(made), p.Best(days)
	answer.Set("first", days[0]).Set("last", days[len(days)-1]).
		Set("portfolio", whole.Object().Set("final", pynum.Round(p.Capital*(1+whole.Total/100), 2))).
		Set("best", p.Members[best].ID).Set("against_best", p.against(days, best).Object("portfolio", "best")).
		Set("range", ranged(made, leastRanged, p.Seed))
	pairs := []any{}
	for _, one := range p.pairs(days) {
		pairs = append(pairs, one.object(days, p.kind("shape")))
	}
	answer.Set("pairs", pairs)
	p.byDay(answer, days, made)
	if p.Limits.Any() {
		answer.Set("shared_limit", p.limited(days))
	}
	if without := p.without(days); without != nil {
		answer.Set("without_motivating", without)
	}
	return answer
}

const leastRanged = 5 // sessions, to say a range

func (p *Portfolio) pairs(days []string) []*pair {
	found := []*pair{}
	for i, one := range p.Members {
		for _, other := range p.Members[i+1:] {
			found = append(found, pairOf(one, other, days))
		}
	}
	return found
}

func (p *Portfolio) partial(days []string) int {
	count := 0
	for _, day := range days {
		if slices.ContainsFunc(p.Members, func(m *Member) bool { return m.Days[day].Partial }) {
			count++
		}
	}
	return count
}

// members are each of them alone, on the whole account.
func (p *Portfolio) members(days []string) []*pyjson.Object {
	found := make([]*pyjson.Object, len(p.Members))
	for i, member := range p.Members {
		found[i] = pyjson.Obj("configuration", member.ID, "name", member.Name, "share", member.Share, "tested", len(member.Days),
			"trades", member.trades(days), "alone", standing(member.made(days)).Object())
	}
	return found
}

// kind gives the type of a session, "" for one that has none.
func (p *Portfolio) kind(by string) func(day string) string {
	typed := p.Kinds.In("days")
	return func(day string) string { return typed.In(day).Text(by) }
}

func (p *Portfolio) byDay(answer *pyjson.Object, days []string, made []float64) {
	list := make([]*pyjson.Object, len(days))
	shape, size := p.kind("shape"), p.kind("size")
	shapes, sizes := map[string]string{}, map[string]string{}
	rows := make([]dayresults.Row, len(p.Members)+1)
	rows[0] = dayresults.Row{Configuration: "portfolio", Name: "Portfolio"}
	for i, member := range p.Members {
		rows[i+1] = dayresults.Row{Configuration: member.ID, Name: member.Name}
	}
	for i, day := range days {
		values := make([]any, len(p.Members))
		rows[0].Results = append(rows[0].Results, dayresults.DayValue{Day: day, Value: made[i]})
		for k, member := range p.Members {
			its := member.Days[day]
			rows[k+1].Results = append(rows[k+1].Results, dayresults.DayValue{Day: day, Value: its.Made})
			if len(its.Deals) > 0 || its.Made != 0 {
				values[k] = pynum.Round(its.Made, 4) // null for one that did not trade
			}
		}
		line := pyjson.Obj("day", day, "shape", nil, "size", nil, "made", pynum.Round(made[i], 4), "members", values)
		if of := shape(day); of != "" {
			shapes[day] = of
			line.Set("shape", of)
		}
		if of := size(day); of != "" {
			sizes[day] = of
			line.Set("size", of)
		}
		list[i] = line
	}
	answer.Set("by_day", list).
		Set("by_shape", dayresults.Matrix(rows, shapes, daykind.Shapes, dayresults.Minimum, "portfolio:shape")).
		Set("by_size", dayresults.Matrix(rows, sizes, daykind.Sizes, dayresults.Minimum, "portfolio:size"))
}

// limited is the portfolio with one day limit for all of its members: an approximation, which says so.
func (p *Portfolio) limited(days []string) *pyjson.Object {
	made, left, stopped := make([]float64, len(days)), 0, []any{}
	for i, day := range days {
		out := 0
		if made[i], out = p.Limits.held(p.Members, day); out > 0 {
			left += out
			stopped = append(stopped, pyjson.Obj("day", day, "made", pynum.Round(made[i], 4), "left_out", out))
		}
	}
	return pyjson.Obj("loss_percent", pyjson.OrNull(p.Limits.Loss), "target_percent", pyjson.OrNull(p.Limits.Target),
		"portfolio", standing(made).Object(), "trades_left_out", left, "stopped", stopped, "assumed", assumed.SharedLimit.Object())
}

// without is the portfolio on the sessions that gave no idea to its experiment, nil when it read none of those.
func (p *Portfolio) without(days []string) *pyjson.Object {
	rest := slices.DeleteFunc(slices.Clone(days), func(day string) bool { return slices.Contains(p.Motivating, day) })
	if len(rest) == len(days) || len(rest) == 0 {
		return nil
	}
	best := p.Best(rest)
	return pyjson.Obj("left_out", len(days)-len(rest), "portfolio", standing(p.Made(rest)).Object(), "best", p.Members[best].ID,
		"alone", standing(p.Members[best].made(rest)).Object(), "against_best", p.against(rest, best).Object("portfolio", "best"))
}

// Trades are those of a session, all members together.
func (p *Portfolio) Trades(day string) int {
	count := 0
	for _, member := range p.Members {
		count += len(member.Days[day].Deals)
	}
	return count
}

// Later is the portfolio on sessions that chose nothing of it, beside the member that had done best before them.
func (p *Portfolio) Later(days []string, best int) *pyjson.Object {
	against, trades := p.against(days, best), 0
	for _, day := range days {
		trades += p.Trades(day)
	}
	verdict := against.Verdict
	if verdict == paired.TooFew {
		verdict = "too_early"
	}
	whole := standing(p.Made(days))
	return pyjson.Obj("verdict", verdict, "n", trades, "cumulative", whole.Total, "portfolio", whole.Object(),
		"alone", standing(p.Members[best].made(days)).Object(), "against_best", against.Object("portfolio", "best"))
}

// Headline is the portfolio in one line of a list.
func (p *Portfolio) Headline() *pyjson.Object {
	days, _ := p.Shared()
	if len(days) == 0 {
		return pyjson.Obj("sessions", 0)
	}
	best := p.Best(days)
	return pyjson.Obj("sessions", len(days), "first", days[0], "last", days[len(days)-1], "portfolio", standing(p.Made(days)).Object(),
		"best", p.Members[best].ID, "alone", standing(p.Members[best].made(days)).Object())
}

// Checks say how far a portfolio can be believed: standings are how each member stands against its own bar, "" for one that
// is not judged.
func (p *Portfolio) Checks(standings []string) *verdict.Judgement {
	days, _ := p.Shared()
	if len(days) == 0 {
		found := []verdict.Check{{ID: "sample", Label: "Enough sessions", State: verdict.Fail, Detail: "No session that all of them tested."}}
		return &verdict.Judgement{Checks: found, Verdict: verdict.Of(found)}
	}
	best := p.Best(days)
	found := []verdict.Check{p.sample(days), p.own(standings), p.apart(days), p.smoother(days, best), p.worth(days, best)}
	if check, is := p.motivated(days); is {
		found = append(found, check)
	}
	if len(p.Models) > 0 {
		found = append(found, verdict.Check{ID: "recorded", Label: "What was recorded", State: verdict.Open, Detail: p.Models[0].Name + ": a model, not a record."})
	}
	return &verdict.Judgement{Checks: found, Verdict: verdict.Of(found)}
}
