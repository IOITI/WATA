package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

const (
	// While a rule is live, the way of its signals is rehearsed this often.
	rehearseEvery = 20 * time.Second
	// What is kept of an alert's key and of its message.
	keyCharacters, messageCharacters = 500, 2000
)

// Why a signal of a live rule is not sent, as its journal says it. The admin's Engine monitor counts them by how they begin
// (src/admin/ta_monitor.py).
const (
	notAlone  = "More than one rule is live on %s: none of them sends"
	notSource = "TradingView's signals trade %s (trade.config.signal_sources): the engine sends it none"
	tooOld    = "The bar closed %s s ago, more than %d s"
	staleFeed = "The Capital.com feed is stale"
	// And what it says of one that the web server took later than the first time.
	sentAgain = "Sent at attempt %d: the web server had not taken it before"
)

// What becomes of a signal.
const (
	sending     = "sending"
	inShadow    = "shadow"
	refusedHere = "refused"
	wasSent     = "sent"
	notSent     = "failed"
)

// journal is where the signals are kept, and what the engine says of itself: a *postgres.DB.
type journal interface {
	JournalSignal(ctx context.Context, signal postgres.RaisedSignal) (id int64, isNew bool, err error)
	CompleteSignal(ctx context.Context, id int64, signal postgres.SentSignal) error
	WriteEngineState(ctx context.Context, state postgres.EngineState) error
	ReplaceRuleStates(ctx context.Context, states []postgres.RuleState) error
}

// hand takes the signals to the web server: a *sender.
type hand interface {
	prepare(ctx context.Context) error
	send(ctx context.Context, signal *pyjson.Object, key string, patience time.Duration) sent
	warm(ctx context.Context, signal *pyjson.Object)
}

// signals makes signals of the alerts that the bars just given raised, bar after bar.
func (e *engine) signals(ctx context.Context, t *tickMark, run *ruleRun, answer *runner.Answer, given []bars.Candle) error {
	raised := map[int64][]*pine.Candidate{}
	var order []bars.Candle // the bars that raised some, as the runner said them
	at := byOpening(given)
	for _, alert := range answer.Alerts {
		bar, is := at[alert.Time]
		if !is {
			continue // whatever a runner says of an earlier bar, its signals were sent when it was new
		}
		signal := run.rule.Interpret(alert, bar, answer.Plots, t.At)
		if signal == nil {
			continue
		}
		if raised[bar.OpenTime] == nil {
			order = append(order, bar)
		}
		raised[bar.OpenTime] = append(raised[bar.OpenTime], signal)
	}
	for _, bar := range order {
		pine.Settle(raised[bar.OpenTime])
		for _, signal := range raised[bar.OpenTime] {
			run.lastAlert = t.At
			if err := e.signal(ctx, t, run, signal, bar); err != nil {
				return err
			}
		}
	}
	return nil
}

func byOpening(given []bars.Candle) map[int64]bars.Candle {
	at := make(map[int64]bars.Candle, len(given))
	for _, bar := range given {
		at[bar.OpenTime] = bar
	}
	return at
}

// signal journals a signal, then sends it if its rule is live. One that is journaled already is left as it is.
func (e *engine) signal(ctx context.Context, t *tickMark, run *ruleRun, signal *pine.Candidate, bar bars.Candle) error {
	rule, mode := run.rule, modeOf(run.rule)
	outcome := inShadow
	if signal.Action == "" {
		outcome = refusedHere
	} else if mode == string(pine.Live) {
		outcome = sending
	}
	id, isNew, err := e.journal.JournalSignal(ctx, postgres.RaisedSignal{
		RuleID: rule.ID, RuleName: rule.Name, ScriptID: rule.Script.ID, ScriptVersion: rule.Script.Version,
		Asset: rule.Asset.String(), Side: string(rule.Side), Bars: rule.Bars.Label(), BarTime: openingOf(bar), BarClosedAt: closeOf(bar),
		AlertKey: pytext.Head(signal.Key, keyCharacters), AlertTitle: signal.Title, AlertMessage: pytext.Head(signal.Message, messageCharacters),
		Action: string(signal.Action), Index: rule.Indice, Confidence: signal.Confidence,
		Mode: mode, RaisedAt: t.At, Outcome: outcome, Detail: signal.Detail,
	})
	if err != nil || !isNew {
		return err
	}
	run.mark.Signals++
	if outcome != sending {
		return nil
	}
	return e.send(ctx, t, run, signal, bar, id)
}

// refusal is why a signal of a live rule may not be sent, "" when it may.
func (e *engine) refusal(rule *pine.Program, bar bars.Candle, now time.Time) string {
	if e.contested[rule.Indice] {
		return fmt.Sprintf(notAlone, rule.Indice)
	}
	if e.sources.Of(rule.Indice) != rules.Engine {
		return fmt.Sprintf(notSource, rule.Indice)
	}
	if age := since(closeOf(bar), now); age > e.settings.MaxSignalAge.Seconds() {
		return fmt.Sprintf(tooOld, pynum.Fixed(age, 0), e.settings.MaxSignalAge/time.Second)
	}
	if e.stale(now) {
		return staleFeed
	}
	return ""
}

// stale says whether the feed records no more: the bars of now are not known. A feed that never wrote is as old as 1970.
func (e *engine) stale(now time.Time) bool {
	return since(time.Unix(e.covered, 0), now) > e.settings.StaleFeed.Seconds()
}

// send takes a journaled signal to the web server, and writes what became of it.
func (e *engine) send(ctx context.Context, t *tickMark, run *ruleRun, signal *pine.Candidate, bar bars.Candle, id int64) error {
	rule, name := run.rule, pytext.Repr(run.rule.Name)
	if why := e.refusal(rule, bar, t.At); why != "" {
		if err := e.journal.CompleteSignal(ctx, id, postgres.SentSignal{Outcome: refusedHere, Detail: &why}); err != nil {
			return err
		}
		e.say(ctx, t, rule.ID+":refused", fmt.Sprintf("⚠️ WATA TA engine, rule %s: %s not sent. %s.", name, signal.Action, why), sayEvery)
		return nil
	}
	body := rule.Payload(signal, closeOf(bar), t.At)
	// Under its key: the web server stores a key once. Without an answer it is sent again, never past the age that a signal
	// may have.
	patience := closeOf(bar).Add(e.settings.MaxSignalAge).Sub(pytime.Now())
	became := e.hand.send(ctx, body, fmt.Sprintf("%s:%d", rule.ID, id), patience)
	if became.taken {
		done := postgres.SentSignal{Outcome: wasSent, At: pytime.Now(), HTTPStatus: became.status, UUID: became.uuid}
		again := ""
		if became.attempts > 1 {
			done.Detail, again = new(fmt.Sprintf(sentAgain, became.attempts)), fmt.Sprintf(", at attempt %d", became.attempts)
		}
		if err := e.journal.CompleteSignal(ctx, id, done); err != nil {
			return err
		}
		e.log.Info(fmt.Sprintf("Rule %s sent %s on %s (bar %s)%s.", rule.ID, signal.Action, rule.Indice, body.Text("signal_timestamp"), again))
		return nil
	}
	if err := e.journal.CompleteSignal(ctx, id, postgres.SentSignal{Outcome: notSent, HTTPStatus: became.status, Detail: &became.why}); err != nil {
		return err
	}
	tried := ""
	if became.attempts > 1 {
		tried = fmt.Sprintf(" in %d attempts", became.attempts)
	}
	e.say(ctx, t, rule.ID+":failed", fmt.Sprintf(
		"❌ WATA TA engine, rule %s: %s on %s could not be sent%s (%s).", name, signal.Action, rule.Indice, tried, became.why,
	), sayEvery)
	return nil
}

// firstLive is the first rule that is live, nil when none is.
func (e *engine) firstLive() *ruleRun {
	for _, run := range e.runs {
		if run.rule.Mode == pine.Live {
			return run
		}
	}
	return nil
}

// prepareHand has what a signal is sent with read before one is raised, while a rule is live: the first signal of a start
// does not wait for it.
func (e *engine) prepareHand(ctx context.Context, t *tickMark) {
	if e.firstLive() == nil {
		return
	}
	if err := e.hand.prepare(ctx); err != nil {
		e.log.Warn(fmt.Sprintf("TA engine: %v. Read again at the next signal.", err))
		e.say(ctx, t, "sender:prepare", fmt.Sprintf("⚠️ WATA TA engine: %v. A live rule's signal may not be sent.", err), sayEvery)
	}
}

// rehearse takes the way of a signal with one that is made up, which the web server reads as it reads any and stores
// nowhere. A live rule raises a signal every few hours, and what it goes through has gone cold by then: here, in the web
// server and in the trader that waits on it.
func (e *engine) rehearse(ctx context.Context, t *tickMark) {
	live := e.firstLive()
	if live == nil || t.At.Sub(e.rehearsedAt) < rehearseEvery {
		return
	}
	e.rehearsedAt = t.At
	e.hand.warm(ctx, live.rule.Payload(&pine.Candidate{Action: "daily_stats"}, t.At.Truncate(tickEvery), t.At))
}
