package book

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Signal is a signal's address: the id the web server stored it under or, when it never answered (the engine refused it,
// it was in shadow, no answer came), its row in the engine's journal.
type Signal struct {
	ID  string
	Row int64
}

// A line break at the end passes, as it did.
var (
	stored = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\n?$`)
	raised = regexp.MustCompile(`^engine-([1-9][0-9]{0,17})\n?$`)
	resent = regexp.MustCompile(`Sent at attempt ([0-9]+)`)
)

// ParseSignal reads an address, before anything is asked of the database: false for what is none.
func ParseSignal(address string) (Signal, bool) {
	if stored.MatchString(address) {
		return Signal{ID: address}, true
	}
	if found := raised.FindStringSubmatch(address); found != nil {
		row, err := strconv.ParseInt(found[1], 10, 64)
		return Signal{Row: row}, err == nil
	}
	return Signal{}, false
}

// AddressOf is the address of a signal: its id when the web server gave it one, else its row in the engine's journal; nil
// without either.
func AddressOf(id string, row any) any {
	if stored.MatchString(id) {
		return id
	}
	if row != nil {
		return fmt.Sprintf("engine-%v", row)
	}
	return nil
}

// Received is where a signal came from when no rule of WATA's raised it: the journal does not tell TradingView's alerts
// from the signals sent by hand.
const Received = "TradingView or by hand"

// sentAndLost is what is said of a signal that the web server took and that the trader never journaled.
const sentAndLost = "Sent, but the trader journaled nothing of it (a newer signal replaced it first)"

// Fate is what became of a signal the TA engine raised, and why: what the trader made of it (trader, its journal's row)
// once it had it, else what the engine did with it.
func Fate(engine, trader *pyjson.Object) (fate string, why any) {
	outcome := text(engine, "outcome")
	if text(engine, "mode") != "live" || outcome == "shadow" {
		return "shadow", nil
	}
	if made := text(trader, "outcome"); made != "" {
		return made, trader.Get("reason")
	}
	switch outcome {
	case "refused":
		return "not_sent", said(engine, "Refused by the engine")
	case "failed":
		otherwise := "Sending failed"
		if status := engine.Get("http_status"); pyjson.Truthy(status) {
			otherwise = fmt.Sprintf("Sending failed (%v)", status)
		}
		return "not_sent", said(engine, otherwise)
	case "sent":
		return "not_journaled", sentAndLost
	}
	return "unknown", nil
}

func said(engine *pyjson.Object, otherwise string) string {
	if detail := text(engine, "detail"); detail != "" {
		return pytext.Head(detail, 300)
	}
	return otherwise
}

// Object is how a signal's page reads its way: nil when neither the engine nor the trader knows of it.
func (w *Way) Object() *pyjson.Object {
	if w.Engine == nil && w.Journal == nil {
		return nil
	}
	of := func(column string) any {
		if held := w.Journal.Get(column); pyjson.Truthy(held) {
			return held
		}
		return w.Engine.Get(column)
	}
	id := of("signal_uuid")
	source := pyjson.Obj("kind", "received", "label", Received, "rule_id", nil, "rule_name", nil, "mode", nil)
	var fate string
	var why, engine, missing any
	if w.Engine != nil {
		name := w.Engine.Get("rule_name")
		if !pyjson.Truthy(name) {
			name = w.Engine.Get("rule_id")
		}
		source = pyjson.Obj("kind", "engine", "label", "Rule: "+pytext.Str(name), "rule_id", w.Engine.Get("rule_id"), "rule_name", w.Engine.Get("rule_name"),
			"mode", w.Engine.Get("mode"))
		fate, why = Fate(w.Engine, w.Journal)
		attempts := 1
		if found := resent.FindStringSubmatch(text(w.Engine, "detail")); found != nil {
			attempts, _ = strconv.Atoi(found[1])
		}
		engine = w.Engine.Clone().Set("attempts", attempts)
		if w.Run == nil {
			missing = "The engine keeps its runs' measures a few days (monitoring_days): this one is no longer kept"
		}
	} else {
		if fate, why = text(w.Journal, "outcome"), w.Journal.Get("reason"); fate == "" {
			fate = "unknown"
		}
	}
	name, _ := id.(string)
	return pyjson.Obj(
		"ref", AddressOf(name, w.Engine.Get("id")), "signal_uuid", id, "action", of("action"), "indice", of("indice"), "source", source,
		"fate", pyjson.Obj("key", fate, "reason", why), "engine", engine, "run", pyjson.ObjectOrNull(w.Run), "run_missing", missing, "journal", pyjson.ObjectOrNull(w.Journal),
		"orders", rows(w.Orders), "requests", rows(w.Requests), "sold_for_it", rows(w.Sold),
	)
}

// rows are some as a page reads them: a list, empty and not null without any.
func rows(some []*pyjson.Object) []*pyjson.Object {
	if some == nil {
		return []*pyjson.Object{}
	}
	return some
}
