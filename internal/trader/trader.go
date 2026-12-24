// Package trader is the service that trades the signals WATA receives. It asks the web server for them and handles one after
// the other: an entry goes through the operator's rules, what is held is sold, a turbo is chosen, sized and bought; a close is
// a sale. Each signal ends in the journal, with what became of it.
//
// Between two signals it keeps ready what the next one needs (warm.go) and watches itself (watch.go): a signal comes every few
// hours, and nobody looks.
package trader

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/schema"
)

// trader handles the signals. All it does for one is done by one goroutine, in its order.
type trader struct {
	base *slog.Logger // the services' own root, which the rules write to
	log  *slog.Logger

	settings *settings
	checks   *checks
	buyer    *buyer
	broker   *broker.Broker
	sales    *broker.Sales
	balance  *balance
	journal  *journal
	watch    *watch

	say    func(ctx context.Context, text string) error
	hand   func(ctx context.Context, positionID, reason string) bool // gives the position monitor a sale to make
	report func(ctx context.Context) error                           // the report of the day

	inHand   atomic.Bool // a signal is being handled: a rehearsal stands aside
	reported map[string]bool
}

// run handles the signals until ctx ends. One in hand is then finished: cut off between Saxo taking an order and WATA
// writing it down, a position would have no row, and nothing would manage it.
func (t *trader) run(ctx context.Context, signals source, in *inbox) {
	finishing := context.WithoutCancel(ctx)
	for ctx.Err() == nil {
		held := signals.held() // the server may turn out to hold none in this very poll
		var found []*pyjson.Object
		err := fault.Try(func() (err error) { found, err = signals.next(ctx); return err })
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			t.log.Error("Error polling for latest signals: " + fault.Told(err))
			t.watch.polled(ctx, err)
			pause(ctx, signals.pace())
			continue
		}
		t.watch.polled(ctx, nil)
		for _, one := range in.fresh(found) {
			if one.Get("indice") != "n/a" { // TradingView's or the engine's: the scheduler's close says nothing of them
				t.watch.heard()
			}
			t.inHand.Store(true)
			if err := fault.Try(func() error { return t.handle(finishing, one) }); err != nil {
				t.log.Error(fmt.Sprintf("Error dispatching signal %s: %s", pytext.ReprOf(one), fault.Told(err)))
			}
			t.inHand.Store(false)
		}
		if !held {
			pause(ctx, signals.pace())
		}
	}
}

// pause waits so long, unless ctx ends before.
func pause(ctx context.Context, long time.Duration) {
	timer := time.NewTimer(long)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}

// handle does what a signal asks. Its error is one that was said already, or could not be.
func (t *trader) handle(ctx context.Context, signal *pyjson.Object) error {
	if err := schema.TradingAction().Check(signal); err != nil {
		wrong := err.Error()
		if of, is := errors.AsType[*schema.Error](err); is {
			wrong = of.Message
		}
		t.log.Error("Schema validation failed: " + wrong)
		t.journal.record(signal, failed, "Schema validation failed: "+wrong, "", "")
		return t.say(ctx, "SCHEMA ERROR: "+wrong)
	}
	action, id := signal.Text("action"), "N/A"
	if signal.Has("signal_uuid") {
		id = pytext.Str(signal.Get("signal_uuid"))
	}
	t.log.Info(fmt.Sprintf("Dispatching action=%s signal_uuid=%s", action, id))
	err := fault.Try(func() error { return t.act(ctx, action, signal) })
	if err == nil {
		return nil
	}
	words := broker.Words(err)
	switch kind := broker.Kind(err); kind {
	case notFoundKind, unwrittenKind:
		t.log.Log(ctx, logging.LevelCritical, fmt.Sprintf("CRITICAL error processing %s: %s", action, err))
		t.journal.record(signal, failed, words, "", "")
		if told := t.say(ctx, fmt.Sprintf("CRITICAL ERROR (%s): %s", kind, err)); told != nil {
			return told
		}
		return err
	case saxo.KindLoginRefused:
		t.log.Log(ctx, logging.LevelCritical, "FATAL: "+err.Error())
		t.journal.record(signal, failed, words, "", "")
		if told := t.say(ctx, fmt.Sprintf("FATAL (%s): %s", kind, err)); told != nil {
			return told
		}
		return err
	}
	t.log.Error(fmt.Sprintf("Error processing action %s: %s", action, fault.Told(err)))
	t.journal.record(signal, failed, words, "", "")
	return t.say(ctx, fmt.Sprintf("ERROR processing %s: %s", action, words))
}

func (t *trader) act(ctx context.Context, action string, signal *pyjson.Object) error {
	switch action {
	case "long", "short":
		return t.enter(ctx, signal)
	case "close-long", "close-short", "close-position":
		defer func() { // sold or not, cash may have moved
			t.balance.forget()
			t.balance.moved()
		}()
		return t.close(ctx, action, signal)
	case "daily_stats":
		if id := signal.Text("signal_uuid"); id != "" {
			if t.reported[id] {
				t.log.Debug("Skipping already-processed daily_stats signal_uuid=" + id)
				return nil
			}
			if t.reported[id] = true; len(t.reported) > 3 {
				clear(t.reported)
			}
		}
		return t.report(ctx)
	case "check_positions_on_saxo_api":
		t.log.Warn("check_positions_on_saxo_api should go to trading-ops queue. Skipping.")
		return nil
	}
	t.log.Error("Unknown action: " + action)
	return t.say(ctx, "ERROR: Unknown action '"+action+"'")
}

// close sells the positions a signal names. What could not be sold is said, and handed to the position monitor.
func (t *trader) close(ctx context.Context, action string, signal *pyjson.Object) error {
	which := broker.Which{}
	if side, is := strings.CutPrefix(action, "close-"); is && side != "position" {
		which.Direction = side
	}
	closing, err := t.sales.Close(ctx, which, false)
	if err != nil {
		return err
	}
	unsold := t.handOver(ctx, closing)
	sold := fmt.Sprintf("Closed %d position(s). ", len(closing.Sold))
	t.log.Info(fmt.Sprintf("Close action '%s': closed=%d, errors=%d, not sold=%d, not listed=%d",
		action, len(closing.Sold), closing.Failed, len(closing.Unsold), len(closing.NotListed)))
	note := func(outcome, reason string) { t.journal.record(signal, outcome, reason, "", "") }
	switch {
	case unsold != "":
		note(failed, sold+unsold)
		return t.say(ctx, strings.ToUpper(action)+": "+sold+unsold)
	case len(closing.Sold) > 0:
		sold += fmt.Sprintf("Errors: %d", closing.Failed)
		note(closed, sold)
		return t.say(ctx, strings.ToUpper(action)+": "+sold)
	case closing.Failed > 0:
		note(failed, fmt.Sprintf("No position closed. Errors: %d", closing.Failed))
	case len(closing.NotListed) > 0:
		note(ignored, fmt.Sprintf("Open in WATA's records but not at Saxo: %s (left to the reconciliation)", strings.Join(closing.NotListed, ", ")))
	default:
		note(ignored, "No open position to close")
	}
	return nil
}
