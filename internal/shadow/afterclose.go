package shadow

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytext"
)

// On a server short of memory the engine is not run beside the live one: a finished day is worked through from the same
// tables, one rule after the other, and its signals set beside those the live engine journaled. No time is measured.

// Journaled is what the live engine wrote of a day.
type Journaled interface {
	RaisedOf(ctx context.Context, schema string, from, to time.Time) ([]postgres.Raised, error)
	ShadowTickTimes(ctx context.Context, from, to time.Time) ([]time.Time, error)
}

// A live engine that ran through a bar's close had a tick shortly before it and one shortly after: one that started
// later has the bar in its history, of which it journals nothing.
const (
	tickBefore = 30 * time.Second
	tickWithin = time.Minute
)

func ranThrough(ticks []time.Time, closed time.Time) bool {
	return slices.ContainsFunc(ticks, func(t time.Time) bool { return t.Before(closed) && closed.Sub(t) <= tickBefore }) &&
		slices.ContainsFunc(ticks, func(t time.Time) bool { return !t.Before(closed) && t.Sub(closed) <= tickWithin })
}

// AfterClose replays each rule that is on over the day that began at from, and prints the comparison. It writes nothing.
func AfterClose(ctx context.Context, out io.Writer, records Journaled, place *replay.Place, from time.Time) error {
	to := from.AddDate(0, 0, 1)
	live, err := records.RaisedOf(ctx, "public", from, to)
	if err != nil {
		return err
	}
	ticks, err := records.ShadowTickTimes(ctx, from.Add(-tickBefore), to.Add(tickWithin))
	if err != nil {
		return err
	}
	rules := pine.NewRules(place.Scripts)
	loaded, err := rules.Load()
	if err != nil {
		return err
	}
	type key struct {
		rule, alert string
		bar         int64
	}
	journaled := map[key]postgres.Raised{}
	for _, r := range live {
		journaled[key{r.Rule, r.Key, r.Bar.UnixMilli()}] = r
	}
	said := func(action string, confidence float64) string {
		if action == "" {
			action = "no signal"
		}
		if confidence >= 0 {
			return fmt.Sprintf("%s, confidence %g", action, confidence)
		}
		return action
	}
	restart, err := pine.RestartMinute(place.Engine.RestartTime)
	if err != nil {
		return err
	}
	// Just after the engine began its day again, what its rules are first loaded with is history to it.
	beganAgain := func(closed time.Time) bool {
		return closed.Add(-time.Duration(restart)*time.Minute).Sub(closed.Add(-time.Duration(restart)*time.Minute).Truncate(24*time.Hour)) <= tickWithin
	}
	var c Comparison
	looked := map[string]bool{}
	for _, rule := range loaded.Rules {
		if rule.Mode == pine.Off {
			continue
		}
		looked[rule.ID] = true
		// What ran before the rule was made, or before what it runs last changed, is not known any more.
		since := from
		if at, err := time.Parse(time.RFC3339Nano, cmp.Or(rule.RunChangedAt, rule.CreatedAt)); err == nil && at.After(from) {
			c.not("before the rule was made, or what it runs last changed, what ran is not known: " + rule.Name)
			maps.DeleteFunc(journaled, func(k key, r postgres.Raised) bool { return k.rule == rule.ID && r.BarClosedAt.Before(at) })
			since = at
		}
		var found []replayed
		var err error
		if since.Before(to) {
			found, err = raisedBy(ctx, place, rules, rule, since, to)
		}
		if err != nil {
			c.not(fmt.Sprintf("the rule %s could not be replayed: %v", rule.Name, err))
			maps.DeleteFunc(journaled, func(k key, _ postgres.Raised) bool { return k.rule == rule.ID })
			continue
		}
		for _, one := range found {
			k := key{rule.ID, pytext.Head(one.candidate.Key, 500), one.bar}
			confidence := -1.0
			if one.candidate.Confidence != nil {
				confidence = *one.candidate.Confidence
			}
			mine := said(string(one.candidate.Action), confidence)
			other, is := journaled[k]
			delete(journaled, k)
			what := fmt.Sprintf("%s, %s on the bar of %s", rule.Name, k.alert, time.UnixMilli(one.bar).UTC().Format("15:04:05"))
			closed := time.UnixMilli(one.closed).UTC()
			switch {
			case !is && !ranThrough(ticks, closed):
				c.not("no tick of the live engine is recorded then: it was not running, or its ticks are no longer kept")
			case !is && beganAgain(closed):
				c.not("the bar closed as the engine began its day again: it may have been loaded as history, of which nothing is journaled")
			case !is:
				c.differ(closed, what, "not raised", mine)
			case said(other.Action, other.Confidence) != mine:
				c.differ(closed, what, said(other.Action, other.Confidence), mine)
			default:
				c.same()
			}
		}
	}
	for _, r := range live {
		if _, left := journaled[key{r.Rule, r.Key, r.Bar.UnixMilli()}]; !left {
			continue
		}
		if !looked[r.Rule] {
			c.not("the rule is off or gone now: " + r.Name)
			continue
		}
		c.differ(r.BarClosedAt, fmt.Sprintf("%s, %s on the bar of %s", r.Name, r.Key, r.Bar.UTC().Format("15:04:05")), said(r.Action, r.Confidence), "not raised")
	}
	fmt.Fprintf(out, "ta_engine, the day %s worked through after its close (no time is measured)\n", from.Format(time.DateOnly))
	c.Write(out)
	return nil
}

type replayed struct {
	candidate   *pine.Candidate
	bar, closed int64 // when its bar opened and closed, in milliseconds
}

// raisedBy are the signals of a rule's replay whose bars closed in the period, settled bar by bar as the engine does.
func raisedBy(ctx context.Context, place *replay.Place, rules *pine.Rules, rule pine.Rule, from, to time.Time) ([]replayed, error) {
	program, err := rules.Program(rule)
	if err != nil {
		return nil, err
	}
	prices, err := place.Prices(rule.Asset.Provider)
	if err != nil {
		return nil, err
	}
	defer prices.Close()
	command, err := replay.Command(place.Node, place.Runner, replay.Heap)
	if err != nil {
		return nil, err
	}
	days := place.Engine.HistoryDays
	if rule.HistoryDays != nil {
		days = *rule.HistoryDays
	}
	session, err := replay.New(program, prices, replay.Options{Command: command, HistoryDays: days, Lean: true, Log: place.Log})
	if err != nil {
		return nil, err
	}
	defer session.Stop()
	if err := session.Start(ctx); err != nil {
		return nil, err
	}
	restart, err := pine.RestartMinute(place.Engine.RestartTime)
	if err != nil {
		return nil, err
	}
	var found []replayed
	for _, span := range replay.EngineDays(replay.Span{Start: from.Unix(), End: to.Unix()}, restart) {
		day, err := session.Run(ctx, span, nil)
		if err != nil {
			return nil, err
		}
		ofBar := map[int64][]*pine.Candidate{}
		for _, alert := range day.Alerts {
			closed := alert.Bar.CloseTime
			if alert.Candidate == nil || closed < from.UnixMilli() || closed >= to.UnixMilli() {
				continue
			}
			ofBar[alert.Bar.OpenTime] = append(ofBar[alert.Bar.OpenTime], alert.Candidate)
			found = append(found, replayed{alert.Candidate, alert.Bar.OpenTime, closed})
		}
		for _, candidates := range ofBar {
			pine.Settle(candidates)
		}
	}
	return found, nil
}
