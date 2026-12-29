package forward

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/paired"
	"github.com/IOITI/wata/internal/admin/portfolio"
	"github.com/IOITI/wata/internal/admin/portfolios"
	"github.com/IOITI/wata/internal/admin/record"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

// A portfolio is judged on days, not on trades as Edge Watch judges a run: each evening every one of its members is made again
// on the days that no run of them had seen, and what they make together is set beside the member that had done best alone when
// it was concluded. Five days at least say anything.

// Portfolios are what a check reads of those that are kept.
type Portfolios interface {
	Followed(ctx context.Context, id string) (*portfolios.Followed, error)
	RunOf(ctx context.Context, configuration string) (string, error)
}

// portfolioKey is where a check keeps the portfolio it judges, with the days of each member: it goes on as it was
// concluded, whatever becomes of the one that is kept.
const portfolioKey = "portfolio"

func (c *Checks) startPortfolio(ctx context.Context, experiment *experiments.Experiment, id string, by any) (*pyjson.Object, error) {
	if c.Portfolios == nil {
		return nil, refuse.NotPossiblef("There is no portfolio %s", id)
	}
	followed, err := c.Portfolios.Followed(ctx, id)
	if refuse.Is(err, refuse.NotFound) {
		return nil, refuse.NotPossiblef("%s", err)
	}
	if err != nil {
		return nil, err
	}
	if followed.Experiment != experiment.ID && !slices.ContainsFunc(experiment.Runs, func(run experiments.Run) bool { return run.Run == id }) {
		return nil, refuse.NotPossiblef("Portfolio %s is not one of experiment %s's tries", id, experiment.ID)
	}
	if err := c.room(experiment.ID); err != nil {
		return nil, err
	}
	all, err := c.Journal.Experiments()
	if err != nil {
		return nil, err
	}
	seen, has := c.familyLastDay(experiment, all)
	members := make([]any, len(followed.Members))
	for i, member := range followed.Members {
		if last, is := dayOf(member.LastDay); is && (!has || last.After(seen)) {
			seen, has = last, true
		}
		members[i] = pyjson.Obj("configuration", member.Configuration, "name", member.Name, "share", member.Share, "last", nil, "days", []any{})
	}
	if !has {
		seen = pytime.DateOf(c.now().UTC())
	}
	return c.begin(experiment, id, seen, by, pyjson.Obj("name", followed.Name, "best", followed.Best, "members", members))
}

// toAsk is the place of the first member whose run is to be asked for the days up to end, under 0 for none.
func (c *Checks) toAsk(of *pyjson.Object, end pytime.Date) int {
	return slices.IndexFunc(of.Objects("members"), func(member *pyjson.Object) bool { return !c.wasAsked(member.In("last"), end) })
}

// askMember asks one member's run over the check's days, the others at the looks to come.
func (c *Checks) askMember(ctx context.Context, entry, config *pyjson.Object, first, last pytime.Date) (string, error) {
	id := text(entry, "id")
	at := c.toAsk(entry.In(portfolioKey), last)
	if at < 0 || c.Portfolios == nil {
		return "", nil
	}
	member := entry.In(portfolioKey).Objects("members")[at]
	keep := func(run, refusal any) error {
		said := pyjson.Obj("to", last.String(), "run", run, "asked_at", c.stamp(), "error", refusal, "settled", run == nil)
		_, err := c.change(id, func(entry *pyjson.Object) {
			entry.In(portfolioKey).Objects("members")[at].Set("last", said)
			entry.Set("last", said.Clone())
		})
		return err
	}
	run, err := c.Portfolios.RunOf(ctx, text(member, "configuration"))
	if refuse.Is(err, refuse.NotFound) {
		_, err := c.end(id, endedGone)
		return "", err
	}
	if err != nil {
		return "", err
	}
	made, err := c.extended(ctx, entry, config, run, first, last)
	switch {
	case errors.Is(err, backtests.ErrLineFull):
		return "", err
	case refused(err):
		why := backtests.Why(err, run)
		c.Log.Info("Forward check " + id + " is not asked for " + last.String() + ": " + why)
		return "", keep(nil, why)
	case err != nil:
		return "", err
	}
	asked := text(made, "id")
	return asked, keep(asked, nil)
}

// settlePortfolio takes the days of each member whose run ended, and judges the whole again. It says how many runs were
// settled.
func (c *Checks) settlePortfolio(entry *pyjson.Object) (int, error) {
	id, settled := text(entry, "id"), 0
	for at, member := range entry.In(portfolioKey).Objects("members") {
		last := member.In("last")
		run := last.Text("run")
		if run == "" || pyjson.Truthy(last.Get("settled")) {
			continue
		}
		var days []any
		switch c.stateOf(run) {
		case backtests.Queued, backtests.Running:
			continue
		case backtests.Interrupted, "":
			// Cut by a restart, or removed: asked again.
			if _, err := c.change(id, func(entry *pyjson.Object) {
				entry.In(portfolioKey).Objects("members")[at].In("last").Set("run", nil).Set("to", nil).Set("settled", true)
			}); err != nil {
				return settled, err
			}
			continue
		case backtests.Done:
			var err error
			if days, err = c.daysMade(run); err != nil {
				return settled, err
			}
		}
		before := ""
		if _, err := c.change(id, func(entry *pyjson.Object) {
			kept := entry.In(portfolioKey).Objects("members")[at]
			kept.In("last").Set("settled", true)
			if days != nil {
				before = kept.Text("run")
				kept.Set("run", run).Set("days", days)
			}
		}); err != nil {
			return settled, err
		}
		settled++
		if before != "" && before != run {
			if err := c.remove(before); err != nil {
				return settled, err
			}
		}
	}
	if settled == 0 {
		return 0, nil
	}
	return settled, c.judgePortfolio(id)
}

// daysMade are what a run made of each day it tested: the day, its result in percent of the account, and its trades.
func (c *Checks) daysMade(run string) ([]any, error) {
	rows, err := c.Runs.Days(run)
	if err != nil {
		return nil, err
	}
	trades, err := c.Runs.Trades(run)
	if err != nil {
		return nil, err
	}
	found := []any{}
	for day, made := range portfolio.Days(rows, trades) {
		found = append(found, []any{day, made.Made, len(made.Deals)})
	}
	slices.SortFunc(found, func(a, b any) int { return cmp.Compare(a.([]any)[0].(string), b.([]any)[0].(string)) })
	return found, nil
}

// judgePortfolio sets what the members make together of the days they all have beside the best one alone.
func (c *Checks) judgePortfolio(id string) error {
	entry := c.entry(id)
	of := entry.In(portfolioKey)
	whole := &portfolio.Portfolio{Seed: record.Seed(id)}
	best := 0
	for i, member := range of.Objects("members") {
		share, _ := pyjson.Real(member.Get("share"))
		read := &portfolio.Member{ID: text(member, "configuration"), Share: share, Days: map[string]*portfolio.Day{}}
		for _, value := range member.List("days") {
			if row, is := value.([]any); is && len(row) == 3 {
				made, _ := pyjson.Real(row[1])
				trades, _ := pyjson.Whole(row[2])
				read.Days[pytext.Str(row[0])] = &portfolio.Day{Made: made, Deals: make([]portfolio.Deal, trades)}
			}
		}
		whole.Members = append(whole.Members, read)
		if read.ID == of.Text("best") {
			best = i
		}
	}
	shared, _ := whole.Shared()
	if len(shared) == 0 {
		return nil
	}
	judgement := whole.Later(shared, best)
	days := []any{}
	for i, made := range whole.Made(shared) {
		days = append(days, []any{shared[i], pynum.Round(made, 4), whole.Trades(shared[i])})
	}
	line := pyjson.Obj("to", entry.In("last").Get("to"), "run", nil, "n", judgement.Get("n"), "verdict", judgement.Get("verdict"),
		"cumulative", judgement.Get("cumulative"), "days_tested", len(days), "at", c.stamp())
	found, err := c.change(id, func(found *pyjson.Object) {
		history := append([]any{line}, found.List("history")...)
		found.Set("judgement", judgement).Set("days", days).Set("history", history[:min(len(history), historyLines)])
	})
	if err != nil {
		return err
	}
	c.announce(found)
	if len(days) >= mostTestedDays {
		_, err = c.end(id, endedDays)
	}
	return err
}

// saidOfPortfolio is what a portfolio's check says on Telegram, at its end alone: a day more could still turn it before.
func saidOfPortfolio(entry *pyjson.Object, why string) string {
	if why == "" {
		return ""
	}
	judged := entry.In("judgement")
	said := "too few days to say anything"
	total, _ := pyjson.Real(judged.Get("cumulative"))
	alone, _ := pyjson.Real(judged.In("alone").Get("total_percent"))
	beside := pynum.Signed(total, 2) + " % against " + pynum.Signed(alone, 2) + " %"
	switch judged.Get("verdict") {
	case paired.Ahead:
		said = "ahead of its best member alone, " + beside
	case paired.Behind:
		said = "behind its best member alone, " + beside
	case paired.Even:
		said = "no better and no worse than its best member alone, " + beside
	}
	return "Forward check of the portfolio '" + pytext.Head(text(entry, "title"), 80) + "' ended (" + cmp.Or(endedSaid[why], why) + "): " + said +
		", on " + pytext.Str(len(entry.List("days"))) + " days no run had seen."
}
