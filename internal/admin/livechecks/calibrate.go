package livechecks

import (
	"context"
	"errors"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/livecheck"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/calibration"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// measured is what a rule's live trades and WATA's orders measure now, against its configuration's newest run.
type measured struct {
	calibration *livecheck.Calibration
	template    string
	orders      *backtests.Orders
}

// shown is the measure as the pages have it: WATA's orders counted, not listed.
func (m *measured) shown() any {
	if m == nil {
		return nil
	}
	counts := &pyjson.Object{}
	var from, to any
	if m.orders != nil {
		from, to = m.orders.From.String(), m.orders.To.String()
		for kind, found := range calibration.Object(m.orders.Samples).All() {
			samples, _ := found.([]float64)
			counts.Set(kind, len(samples))
		}
	}
	return m.calibration.Object().Set("template_run", m.template).
		Set("orders", pyjson.Obj("from", from, "to", to, "measures", counts))
}

// calibration measures what the rule's live trades and WATA's orders say now; nil without a link, a template or a
// database.
func (c *Checks) calibration(ctx context.Context, rule *pine.Rule) (*measured, error) {
	link := c.linkOf(rule.ID)
	if link == nil {
		return nil, nil
	}
	runs, err := c.runsOf(link.Get("configuration"))
	if err != nil {
		return nil, err
	}
	template := templateOf(runs)
	if template == nil {
		return nil, nil
	}
	last, zone, err := c.lastDay()
	if err != nil {
		return nil, err
	}
	first := last.Add(1 - backtests.MeasuredDays)
	trades := []*livecheck.Trade{}
	var balance *float64
	err = func() error {
		rows, err := c.Records.Raised(ctx, rule.ID, first, last, backtests.MostRaised)
		if err != nil {
			return err
		}
		live := liveRows(rows)
		facts := &liveFacts{}
		if len(live) > 0 {
			if facts.positions, err = c.Records.Closed(ctx, first, last); err != nil {
				return err
			}
			if facts.ledger, err = c.Records.Ledger(ctx, zone, first, last); err != nil {
				return err
			}
		}
		if balance, err = c.Records.Balance(ctx); err != nil {
			return err
		}
		track := livecheck.LiveTrack(live, facts.positions, facts.ledger)
		for _, key := range track.Order {
			trades = append(trades, track.Trades[key])
		}
		return nil
	}()
	if postgres.Failed(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	orders, err := c.Measured(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := c.Runs.SettingsOf(template.Text("id"))
	if err != nil {
		return nil, err
	}
	var samples simulated.Samples
	if orders != nil {
		samples = orders.Samples
	}
	_, atFill := samples[simulated.BuyNext]
	return &measured{
		calibration: livecheck.Calibrate(trades, samples.Missing(atFill), balance, settings),
		template:    template.Text("id"), orders: orders,
	}, nil
}

// ── the calibrated runs ──

// due are the linked rules whose calibrated run may be asked tonight.
func (c *Checks) due() []string {
	found := []string{}
	asked := c.read(calibratedFile)
	for id := range c.read(linksFile).All() {
		last := asked.In(id)
		if run := last.Text("run"); run != "" && !pyjson.Truthy(last.Get("settled")) {
			if state := c.stateOf(run); state == backtests.Queued || state == backtests.Running {
				continue
			}
		}
		found = append(found, id)
	}
	return found
}

// ask asks a rule's calibrated run when its template or its values changed since the last; "" otherwise.
func (c *Checks) ask(ctx context.Context, ruleID string) (string, error) {
	rule, err := c.rule(ruleID)
	if err != nil {
		return "", nil //nolint:nilerr // a rule that is gone asks for nothing
	}
	link := c.linkOf(ruleID)
	if link == nil {
		return "", nil
	}
	runs, err := c.runsOf(link.Get("configuration"))
	if err != nil {
		return "", err
	}
	template := templateOf(runs)
	last := c.read(calibratedFile).In(ruleID)
	over, _, err := c.lastDay()
	if err != nil {
		return "", err
	}
	evening := over.String()
	if template == nil || (last.Get("template") == template.Get("id") && last.Get("day") == evening) {
		return "", nil
	}
	found, err := c.calibration(ctx, rule)
	if err != nil || found == nil {
		return "", err
	}
	object := found.calibration.Object()
	changes := found.calibration.Changes()
	values := found.calibration.Values
	if last.Get("template") == found.template && pyjson.Equal(last.Get("values"), values) &&
		(pyjson.Truthy(last.Get("run")) || pyjson.Truthy(last.Get("error")) || changes.Len() == 0) {
		return "", c.change(calibratedFile, func(kept *pyjson.Object) {
			if entry := kept.In(ruleID); entry != nil {
				entry.Set("day", evening)
			}
		})
	}
	line := pyjson.Obj("at", c.stamp(), "template", found.template, "values", values,
		"template_values", object.Get("template"), "measured", object.Get("measured"), "said", object.Get("said"))
	if changes.Len() == 0 {
		if err := c.keep(ruleID, found, "", "Nothing measured live differs from the backtest yet"); err != nil {
			return "", err
		}
		return "", c.addHistory(ruleID, line.Set("run", nil))
	}
	made, err := func() (*pyjson.Object, error) {
		listed, err := c.Runs.Listed(found.template)
		if err != nil {
			return nil, err
		}
		name := listed.Text("name")
		if name == "" {
			name = found.template
		}
		measure := &backtests.Calibration{
			Name: pytext.Head("Calibrated · "+name, 120), Changes: changes,
			Said: pyjson.Obj("rule", ruleID, "values", values),
		}
		if values.Get("execution") == "measured" {
			measure.Orders = found.orders
		}
		return c.Runs.Calibrate(found.template, measure)
	}()
	switch {
	case errors.Is(err, backtests.ErrLineFull):
		return "", err
	case refuse.Is(err, refuse.Invalid) || refuse.Is(err, refuse.NotPossible) || errors.Is(err, backtests.ErrUnknown):
		why := backtests.Why(err, found.template)
		if kept := c.keep(ruleID, found, "", why); kept != nil {
			return "", kept
		}
		if kept := c.addHistory(ruleID, line.Set("run", nil).Set("error", why)); kept != nil {
			return "", kept
		}
		c.Log.Info("The calibrated run of rule " + ruleID + " is not asked: " + why)
		return "", nil
	case err != nil:
		return "", err
	}
	run := made.Text("id")
	if err := c.keep(ruleID, found, run, ""); err != nil {
		return "", err
	}
	return run, c.addHistory(ruleID, line.Set("run", run))
}

func (c *Checks) keep(ruleID string, found *measured, run, refusal string) error {
	over, _, err := c.lastDay()
	if err != nil {
		return err
	}
	var kept, why any
	if run != "" {
		kept = run
	}
	if refusal != "" {
		why = refusal
	}
	return c.change(calibratedFile, func(all *pyjson.Object) {
		all.Set(ruleID, pyjson.Obj("run", kept, "template", found.template, "values", found.calibration.Values,
			"asked_at", c.stamp(), "day", over.String(), "error", why, "settled", run == ""))
	})
}

// CatchUp settles what ended; then, the market closed, nothing at all in the backtests' line and no nightly run due, it
// asks one rule's calibrated run when needed. It says whether it asked one.
func (c *Checks) CatchUp(ctx context.Context) (bool, error) {
	c.prepare()
	c.working.Lock()
	defer c.working.Unlock()
	if _, err := c.settle(); err != nil {
		return false, err
	}
	config, err := c.config()
	if err != nil {
		return false, err
	}
	now := c.now()
	if hours.MarketOpen(config, now) || !c.Runs.Idle() {
		return false, nil
	}
	if c.NightlyDue != nil {
		if due, err := c.NightlyDue(now); err != nil || due {
			return false, err
		}
	}
	for _, rule := range c.due() {
		made, err := c.ask(ctx, rule)
		switch {
		case errors.Is(err, backtests.ErrLineFull):
			c.Log.Info("The calibrated runs wait: " + err.Error())
			return false, nil
		case postgres.Failed(err):
			c.Log.Info("The calibrated runs wait for the database")
			return false, nil
		case err != nil:
			return false, err
		case made != "":
			return true, nil
		}
	}
	return false, nil
}

// finished is told of each run that ended: a calibrated run is settled at once.
func (c *Checks) finished(_ string, _ backtests.State, request *pyjson.Object) error {
	if request.In("calibrated") == nil {
		return nil
	}
	defer c.Wake()
	c.working.Lock()
	defer c.working.Unlock()
	_, err := c.settle()
	return err
}

func (c *Checks) settle() (int, error) {
	settled := 0
	all := c.read(calibratedFile)
	for _, ruleID := range keysOf(all) {
		last := all.In(ruleID)
		run := last.Text("run")
		if run == "" || pyjson.Truthy(last.Get("settled")) {
			continue
		}
		state := c.stateOf(run)
		switch state {
		case backtests.Queued, backtests.Running:
			continue
		case backtests.Interrupted, "":
			// Cut by a restart, or removed: asked again.
			if err := c.change(calibratedFile, func(kept *pyjson.Object) { kept.Delete(ruleID) }); err != nil {
				return settled, err
			}
			continue
		case backtests.Done:
			c.removeOthers(ruleID, run)
		}
		refusal := ""
		switch state {
		case backtests.Failed:
			refusal = "It failed"
		case backtests.Cancelled:
			refusal = "It was stopped"
		}
		if err := c.change(calibratedFile, func(kept *pyjson.Object) {
			if entry := kept.In(ruleID); entry != nil {
				entry.Set("settled", true)
				if refusal != "" {
					entry.Set("error", refusal)
				}
			}
		}); err != nil {
			return settled, err
		}
		settled++
	}
	return settled, nil
}

// removeOthers lets go of a rule's calibrated runs but its newest once that one is done, unless something rests on one.
func (c *Checks) removeOthers(ruleID, newest string) {
	references := map[any]bool{}
	for _, run := range c.Runs.References().All() {
		references[run] = true
	}
	for _, id := range c.Runs.IDs(backtests.Filter{}) {
		if id == newest {
			continue
		}
		request, err := c.Runs.RequestOf(id)
		if err != nil || request.In("calibrated").Get("rule") != ruleID || c.Runs.IsActive(id) {
			continue
		}
		if pyjson.Truthy(request.Get("favourite")) || references[id] {
			continue
		}
		if err := c.Runs.Delete(id); err != nil && !errors.Is(err, backtests.ErrUnknown) && !refuse.Is(err, refuse.NotPossible) {
			c.Log.Warn("Backtest " + id + " could not be removed: " + err.Error())
		}
	}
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
	for ctx.Err() == nil {
		select {
		case <-c.woken:
		default:
		}
		if _, err := c.CatchUp(ctx); err != nil && ctx.Err() == nil {
			c.Log.Warn("The live check's calibrated runs could not catch up: " + err.Error())
		}
		select {
		case <-ctx.Done():
		case <-c.woken:
		case <-time.After(every):
		}
	}
}
