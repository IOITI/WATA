package simulated

import (
	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/trades"
	"github.com/IOITI/wata/internal/turbo"
)

// What sold a trade, beside the thresholds of the monitor.
const (
	// FlatBeforeRelease is a sale before a US release, by the clock.
	FlatBeforeRelease = "flat_before_release"
	// Explicit is a sale a signal asked for.
	Explicit   = "explicit"
	KnockedOut = "knocked_out"
	// NoQuote is a trade closed at its last bid, with no quote to sell it at.
	NoQuote = "no_quote"
)

// What a trade rested on beyond the recorded quotes, which the run's summary counts.
const (
	Hole          = "hole"            // its turbo had no bar for a while it was held
	SoldAfterHole = "sold_after_hole" // a sale waited for Saxo to quote the turbo again
	FrozenQuote   = "frozen_quote"    // an order on a quote that stood still while the index moved
	IndexPriced   = "index_priced"    // that order priced from the index
	KnockOut      = "knocked_out"     // its quotes stopped as the index reached its knock-out level
	KnockOutGuess = "knock_out_guess" // taken for knocked out without the index
	Carried       = "carried"         // sold on a later day than it was to be sold
	Unresolved    = "unresolved"      // never quoted again while the run lasted
)

// Flags are all of them, in the order they are counted.
var Flags = []string{Hole, SoldAfterHole, FrozenQuote, IndexPriced, KnockOut, KnockOutGuess, Carried, Unresolved}

// Trade is what a run keeps of a position bought and sold.
type Trade struct {
	ID           int
	Day          string // it was opened
	Direction    turbo.Direction
	SignalID     int
	Confidence   *float64
	ScalePercent float64 // the share of the funds its order was given
	Turbo        *recorded.Turbo
	Entry        Entry
	Exit         Exit
	Units        int
	Cost         float64 // its commission included
	Proceeds     float64 // its commission taken away
	Commission   float64 // of both orders
	Profit       float64
	Result       float64 // in percent of the price paid
	Best, Worst  float64 // results it was seen at
	Held         int64   // seconds
	DayBefore    float64 // the day's result as it was bought
	CashAfter    float64
	Notes        []string
	Flags        []string
	// Both sales of one sold in two parts, in their order: Exit is the last. Nil for one sold whole.
	Parts []Part

	// How long after the US open it was bought, in minutes, and the part of the session that is: the run's to say.
	AfterOpen   int
	SessionPart string
}

// Entry is how a trade was bought.
type Entry struct {
	DecidedAt, SelectedAt, FilledAt string
	OpenedAt                        float64 // FilledAt, to the last digit
	Ask, Bid                        float64 // standing as the order was filled
	SelectedAsk, SelectedBid        float64 // standing as the turbo was chosen
	Price                           float64
	AssetPrice                      *float64
	Candidates                      []Candidate
	Refusals                        []RefusedOrder
	Limit                           *Limit // nil for one at the market
}

// Exit is how it was sold.
type Exit struct {
	FilledAt   string
	Bid        float64 // the price it was sold at
	Reason     string  // as the monitor or the trader writes it
	Group      string  // as the admin groups the real closes
	Kind       string
	SignalID   int // the signal it was sold for, 0 for none
	AssetPrice *float64
}

// Part is one of the two sales of a trade sold in two parts.
type Part struct {
	Units      int
	At         float64
	Price      float64
	Reason     string
	Kind       string
	Commission float64
}

func (p *Part) gross() float64 { return float64(float64(p.Units) * p.Price) }

// object is the part of a trade whose turbos were bought at a price, as trades.json has it.
func (p *Part) object(opened float64) *pyjson.Object {
	return pyjson.Obj(
		"units", p.Units, "filled_at", recorded.UTC(p.At), "bid", p.Price, "reason", p.Reason, "group", trades.ExitGroup(p.Reason),
		"kind", p.Kind, "performance_percent", rules.Result(opened, p.Price), "commission", cents(p.Commission),
	)
}

// Object is the trade as trades.json has it.
func (t *Trade) Object() *pyjson.Object {
	entry := pyjson.Obj(
		"decided_at", t.Entry.DecidedAt, "selected_at", t.Entry.SelectedAt, "filled_at", t.Entry.FilledAt,
		"ask", t.Entry.Ask, "bid", t.Entry.Bid, "selected_ask", t.Entry.SelectedAsk, "selected_bid", t.Entry.SelectedBid,
		"price", t.Entry.Price, "asset_price", pyjson.OrNull(t.Entry.AssetPrice), "candidates", candidates(t.Entry.Candidates),
	)
	if len(t.Entry.Refusals) > 0 {
		entry.Set("refused_for_funds", refusals(t.Entry.Refusals))
	}
	if t.Entry.Limit != nil {
		entry.Set("limit", t.Entry.Limit.Object())
	}
	kept := pyjson.Obj(
		"id", t.ID, "day", t.Day, "direction", string(t.Direction), "signal_id", idOrNull(t.SignalID),
		"confidence", pyjson.OrNull(t.Confidence), "scale_percent", t.ScalePercent, "turbo", t.Turbo.Object(), "entry", entry,
		"exit", pyjson.Obj(
			"filled_at", t.Exit.FilledAt, "bid", t.Exit.Bid, "reason", t.Exit.Reason, "group", t.Exit.Group, "kind", t.Exit.Kind,
			"signal_id", idOrNull(t.Exit.SignalID), "asset_price", pyjson.OrNull(t.Exit.AssetPrice),
		),
		"units", t.Units, "cost", t.Cost, "proceeds", t.Proceeds, "commission", t.Commission, "profit_loss", t.Profit,
		"performance_percent", t.Result, "max_performance_percent", t.Best, "min_performance_percent", t.Worst,
		"holding_seconds", t.Held, "day_percent_before", t.DayBefore, "cash_after", t.CashAfter, "notes", t.Notes, "flags", t.Flags,
		"minutes_after_open", t.AfterOpen, "session_part", t.SessionPart,
	)
	if t.Parts != nil {
		parts := make([]*pyjson.Object, len(t.Parts))
		for i := range t.Parts {
			parts[i] = t.Parts[i].object(t.Entry.Price)
		}
		kept.Set("parts", parts)
	}
	return kept
}

// Status is what a day of a run was.
type Status string

// Only the first is traded on: the others say why a day has no result.
const (
	Tested       Status = "tested"
	NoTurbos     Status = "no_recorded_turbos"
	NoBars       Status = "no_strategy_bars"
	MarketClosed Status = "closed"
)

// Day is what a run keeps of a day.
type Day struct {
	Day     string
	Status  Status
	Fates   map[string]int // the signals, by what became of them
	Entries int
	Trades  int
	Percent float64 // its closed trades one after the other
	Profit  float64
	Equity  float64 // the account's cash at its end
	// What the recorder kept of it.
	Long, Short, Minutes int
	First, Last          string   // the first bar of any turbo and the end of the last
	Share                *float64 // of the trading hours the recorder listened to
	Partial              bool     // less of them than it takes to rest on

	StrategyBars *int           // the bars the script ran on; nil when the run has none
	Regime       *pyjson.Object // what kind of day it was
}

// Object is the day as days.json has it.
func (d *Day) Object() *pyjson.Object {
	fates := &pyjson.Object{}
	for _, fate := range Fates {
		fates.Set(fate, d.Fates[fate])
	}
	return pyjson.Obj(
		"day", d.Day, "status", string(d.Status), "signals", fates, "entries", d.Entries, "trades", d.Trades,
		"day_percent", d.Percent, "profit_loss", d.Profit, "equity", d.Equity,
		"recorded", pyjson.Obj(
			"long", d.Long, "short", d.Short, "minutes", d.Minutes, "first", textOrNull(d.First), "last", textOrNull(d.Last),
			"share", pyjson.OrNull(d.Share),
		),
		"partial", d.Partial, "strategy_bars", pyjson.OrNull(d.StrategyBars), "regime", d.Regime,
	)
}

// cents rounds an amount, or a result, as the files keep them.
func cents(x float64) float64 { return pynum.Round(x, 2) }
