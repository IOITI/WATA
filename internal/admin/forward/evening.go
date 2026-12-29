package forward

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/edgewatch"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// every is how often the checks look for what is due, unless something wakes them before.
const every = 5 * time.Minute

// window are the days a check's run covers when day is the newest over, the lock box's left out; false while there is
// none to judge.
func (c *Checks) window(entry *pyjson.Object, day pytime.Date) (first, last pytime.Date, is bool) {
	first, is = dayOf(entry.Get("start"))
	if !is {
		return first, last, false
	}
	last = day
	box := c.Journal.LockBox()
	if box != nil && !last.Before(box.From) && (box.To == nil || !first.After(*box.To)) {
		// The lock box holds days of the window: judged up to the day before it only.
		if before := box.From.Add(-1); before.Before(last) {
			last = before
		}
	}
	return first, last, !last.Before(first)
}

// stateOf is the state of a run, "" for none.
func (c *Checks) stateOf(run string) backtests.State {
	if run == "" {
		return ""
	}
	found, err := c.Runs.StateOf(run)
	if err != nil {
		return ""
	}
	state, _ := found.Get("state").(string)
	return backtests.State(state)
}

// dayOver is the newest day whose hours are over, as the configuration says them.
func (c *Checks) dayOver(now time.Time) (pytime.Date, *pyjson.Object, error) {
	config, err := c.config()
	if err != nil {
		return pytime.Date{}, nil, err
	}
	trading, err := hours.Of(config)
	if err != nil {
		return pytime.Date{}, nil, err
	}
	return trading.DayOver(now), config, nil
}

// due are the active checks whose run is to be asked tonight: their window holds a day, no run of theirs covers it, and
// none was asked for it already (one cut by a restart, or removed, is asked again). The oldest asked first.
func (c *Checks) due(now time.Time) ([]*pyjson.Object, error) {
	day, _, err := c.dayOver(now)
	if err != nil {
		return nil, err
	}
	var found []*pyjson.Object
	for _, entry := range c.entries() {
		if entry.Get("state") != Active {
			continue
		}
		_, end, is := c.window(entry, day)
		if !is {
			continue
		}
		if of := entry.In(portfolioKey); of != nil {
			if c.toAsk(of, end) >= 0 {
				found = append(found, entry)
			}
		} else if !c.wasAsked(entry.In("last"), end) {
			found = append(found, entry)
		}
	}
	asked := func(entry *pyjson.Object) string {
		at, _ := entry.In("last").Get("asked_at").(string)
		return at
	}
	slices.SortStableFunc(found, func(a, b *pyjson.Object) int { return cmp.Compare(asked(a), asked(b)) })
	return found, nil
}

// wasAsked says whether the last run asked for covers the days up to end, or was refused for them.
func (c *Checks) wasAsked(last *pyjson.Object, end pytime.Date) bool {
	if last.Get("to") != end.String() {
		return false
	}
	run, _ := last.Get("run").(string)
	switch c.stateOf(run) {
	case backtests.Queued, backtests.Running, backtests.Failed, backtests.Cancelled, backtests.Done:
		return true
	}
	// Asked for these days already and refused: the next day's, or never.
	return last.Get("run") == nil
}

// follow is the candidate a check judges now: the run that made it again on newer code, once done, else itself.
func (c *Checks) follow(entry *pyjson.Object) (string, error) {
	candidate := text(entry, "candidate")
	newest := c.Runs.NewestOf(candidate)
	if newest == candidate || c.stateOf(newest) != backtests.Done {
		return candidate, nil
	}
	_, err := c.change(text(entry, "id"), func(found *pyjson.Object) { found.Set("candidate", newest) })
	return newest, err
}

func (c *Checks) keepLast(id string, to pytime.Date, run any, refusal any) error {
	last := pyjson.Obj("to", to.String(), "run", run, "asked_at", c.stamp(), "error", refusal, "settled", run == nil)
	_, err := c.change(id, func(entry *pyjson.Object) { entry.Set("last", last) })
	return err
}

// refused says whether an error is the backtests' saying no to what was asked, rather than a failure.
func refused(err error) bool {
	return refuse.Is(err, refuse.Invalid) || refuse.Is(err, refuse.NotPossible) || errors.Is(err, backtests.ErrUnknown)
}

// ask asks a check's run over its window; a refusal is kept for that day. It gives the run made, "" for none.
func (c *Checks) ask(ctx context.Context, entry *pyjson.Object, now time.Time) (string, error) {
	day, config, err := c.dayOver(now)
	if err != nil {
		return "", err
	}
	first, last, is := c.window(entry, day)
	if !is {
		return "", nil
	}
	if entry.In(portfolioKey) != nil {
		return c.askMember(ctx, entry, config, first, last)
	}
	candidate, err := c.follow(entry)
	if err != nil {
		return "", err
	}
	id := text(entry, "id")
	made, err := c.extended(ctx, entry, config, candidate, first, last)
	switch {
	case errors.Is(err, backtests.ErrLineFull):
		return "", err
	case refused(err):
		why := backtests.Why(err, candidate)
		if kept := c.keepLast(id, last, nil, why); kept != nil {
			return "", kept
		}
		c.Log.Info("Forward check " + id + " is not asked for " + last.String() + ": " + why)
		return "", nil
	case err != nil:
		return "", err
	}
	run := text(made, "id")
	return run, c.keepLast(id, last, run, nil)
}

// extended asks a run again over a check's days.
func (c *Checks) extended(ctx context.Context, entry, config *pyjson.Object, run string, first, last pytime.Date) (*pyjson.Object, error) {
	zone, err := hours.Zone(config)
	if err != nil {
		return nil, err
	}
	again, err := c.Again(ctx, run, first, last, zone)
	if err != nil {
		return nil, err
	}
	title, _ := entry.Get("title").(string)
	if title == "" {
		title = text(entry, "experiment")
	}
	again.Name = pytext.Head("Forward · "+title, 120)
	again.Forward = pyjson.Obj("check", text(entry, "id"))
	return c.Runs.Extend(run, again)
}

// CatchUp settles what ended; then, the market closed, nothing at all in the backtests' line and no nightly run due, it
// asks one check's run when one is due. It says whether it asked one.
func (c *Checks) CatchUp(ctx context.Context) (bool, error) {
	c.prepare()
	c.working.Lock()
	defer c.working.Unlock()
	now := c.now()
	if _, err := c.settle(); err != nil {
		return false, err
	}
	config, err := c.config()
	if err != nil {
		return false, err
	}
	if hours.MarketOpen(config, now) || !c.Runs.Idle() {
		return false, nil
	}
	if c.NightlyDue != nil {
		if due, err := c.NightlyDue(now); err != nil || due {
			return false, err
		}
	}
	due, err := c.due(now)
	if err != nil {
		return false, err
	}
	for _, entry := range due {
		made, err := c.ask(ctx, entry, now)
		switch {
		case errors.Is(err, backtests.ErrLineFull):
			c.Log.Info("The forward checks wait: " + err.Error())
			return false, nil
		case postgres.Failed(err):
			c.Log.Info("The forward checks wait for the database")
			return false, nil
		case err != nil:
			return false, err
		case made != "":
			return true, nil
		}
	}
	return false, nil
}

// finished is told of each run that ended: a forward check's is settled at once.
func (c *Checks) finished(_ string, _ backtests.State, request *pyjson.Object) error {
	if request.In("forward") == nil {
		return nil
	}
	defer c.Wake()
	_, err := c.Settle()
	return err
}

// Settle settles each active check whose last run ended and was not settled yet: done, judged, its line kept and the run
// before it removed (unless kept); a check whose candidate is gone ended. It may be done again. It says how many were
// settled.
func (c *Checks) Settle() (int, error) {
	c.prepare()
	c.working.Lock()
	defer c.working.Unlock()
	return c.settle()
}

func (c *Checks) settle() (int, error) {
	settled := 0
	for _, entry := range c.entries() {
		if entry.Get("state") != Active {
			continue
		}
		id := text(entry, "id")
		if entry.In(portfolioKey) != nil {
			count, err := c.settlePortfolio(entry)
			if err != nil {
				c.Log.Warn("Forward check " + id + " could not be settled: " + err.Error())
			}
			settled += count
			continue
		}
		if !c.Runs.Exists(text(entry, "candidate")) {
			if _, err := c.end(id, endedGone); err != nil {
				return settled, err
			}
			continue
		}
		last := entry.In("last")
		run, _ := last.Get("run").(string)
		if run == "" || pyjson.Truthy(last.Get("settled")) {
			continue
		}
		switch state := c.stateOf(run); state {
		case backtests.Queued, backtests.Running:
		case backtests.Interrupted, "":
			// Cut by a restart, or removed: asked again (due).
			if _, err := c.change(id, func(found *pyjson.Object) {
				again := found.In("last").Clone()
				found.Set("last", again.Set("run", nil).Set("to", nil).Set("settled", true))
			}); err != nil {
				return settled, err
			}
		default:
			if err := c.settleRun(entry, run, state); err != nil {
				c.Log.Warn("Forward check " + id + " could not be settled: " + err.Error())
				continue
			}
			settled++
		}
	}
	return settled, nil
}

func markSettled(entry *pyjson.Object) {
	if last := entry.In("last"); last != nil {
		last.Set("settled", true)
	}
}

func (c *Checks) settleRun(entry *pyjson.Object, run string, state backtests.State) error {
	id := text(entry, "id")
	if state != backtests.Done {
		_, err := c.change(id, markSettled)
		return err
	}
	trades, err := c.Runs.Trades(run)
	if err != nil {
		return err
	}
	results, path, err := Results(trades)
	if err != nil {
		return err
	}
	rows, err := c.Runs.Days(run)
	if err != nil {
		return err
	}
	days := []any{}
	for _, row := range rows {
		if row.Get("status") == "tested" {
			days = append(days, []any{row.Get("day"), row.Get("day_percent"), row.Get("trades")})
		}
	}
	champion := c.championDays(days)
	model, err := c.models.Of(text(entry, "candidate"))
	if err != nil {
		return err
	}
	judgement := edgewatch.Judge(model, results, []string{}).Object()
	line := pyjson.Obj("to", entry.In("last").Get("to"), "run", run, "n", judgement.Get("n"),
		"verdict", judgement.Get("verdict"), "cumulative", judgement.Get("cumulative"), "rank", judgement.Get("rank"),
		"cusum", judgement.Get("cusum"), "h", judgement.Get("h"), "days_tested", len(days), "at", c.stamp())
	before, _ := entry.Get("last_run_settled").(string)
	found, err := c.change(id, func(found *pyjson.Object) {
		found.Set("judgement", judgement).Set("path", path).Set("days", days).Set("last_run_settled", run)
		// The live configuration's paper days of its days, kept beyond the sixty days that paper trading keeps them.
		kept := found.In("champion").Clone()
		for day, percent := range champion.All() {
			kept.Set(day, percent)
		}
		found.Set("champion", kept)
		history := found.List("history")
		history = append([]any{line}, history...)
		found.Set("history", history[:min(len(history), historyLines)])
		markSettled(found)
	})
	if err != nil {
		return err
	}
	if before != "" && before != run {
		if err := c.remove(before); err != nil {
			return err
		}
	}
	verdict, _ := judgement.Get("verdict").(string)
	switch {
	case told(verdict) && found.Get("said") != verdict:
		c.tell(SaidLine(found, judgement, ""))
		if _, err := c.change(id, func(found *pyjson.Object) { found.Set("said", verdict) }); err != nil {
			return err
		}
	case !told(verdict) && found.Get("said") != nil:
		if _, err := c.change(id, func(found *pyjson.Object) { found.Set("said", nil) }); err != nil {
			return err
		}
	}
	c.announce(found)
	switch {
	case verdict == edgewatch.Broken:
		_, err = c.end(id, endedBroken)
	case pyjson.Truthy(judgement.Get("past_horizon")):
		_, err = c.end(id, endedHorizon)
	case len(days) >= mostTestedDays:
		_, err = c.end(id, endedDays)
	}
	return err
}

// championDays are the live configuration's paper days among a check's days, by day: what the challenger board sets it
// against.
func (c *Checks) championDays(days []any) *pyjson.Object {
	wanted := map[string]bool{}
	for _, row := range days {
		if fields, is := row.([]any); is && len(fields) > 0 {
			wanted[pytext.Str(fields[0])] = true
		}
	}
	found := &pyjson.Object{}
	for _, row := range c.Runs.Paper(false).In("live").Objects("days") {
		day, _ := row.Get("day").(string)
		if _, flag := row.Get("day_percent").(bool); flag || !wanted[day] {
			continue
		}
		if percent, is := pyjson.Real(row.Get("day_percent")); is {
			found.Set(day, pynum.Round(percent, 4))
		}
	}
	return found
}

// remove lets go of a check's run before the newest, unless something rests on it: a favourite, a reference.
func (c *Checks) remove(run string) error {
	listed, err := c.Runs.Listed(run)
	if err == nil {
		if pyjson.Truthy(listed.Get("favourite")) {
			return nil
		}
		for _, named := range c.Runs.References().All() {
			if named == run {
				return nil
			}
		}
		err = c.Runs.Delete(run)
	}
	if refused(err) {
		return nil
	}
	return err
}

// Wake has the checks look again without waiting.
func (c *Checks) Wake() {
	c.prepare()
	select {
	case c.woken <- struct{}{}:
	default:
	}
}

// Keep settles what ended and asks what is due, every few minutes or once woken, until ctx is done.
func (c *Checks) Keep(ctx context.Context) {
	c.prepare()
	defer c.Wait()
	for ctx.Err() == nil {
		select {
		case <-c.woken:
		default:
		}
		if _, err := c.CatchUp(ctx); err != nil && ctx.Err() == nil {
			c.Log.Warn("The forward checks could not catch up: " + err.Error())
		}
		select {
		case <-ctx.Done():
		case <-c.woken:
		case <-time.After(every):
		}
	}
}
