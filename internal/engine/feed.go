package engine

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// feed is where the bars of ten seconds are read: a *postgres.DB.
type feed interface {
	CapitalAsset(ctx context.Context, epic string) (asset postgres.CapitalAsset, there bool, err error)
	CapitalBars(ctx context.Context, instrument int64, from, until time.Time) (bars.Rows, error)
	CapitalWrittenUntil(ctx context.Context) (until int64, there bool, err error)
}

// recording is what is read of an epic: its ten seconds, from the earliest moment that a rule needs.
type recording struct {
	asset       postgres.CapitalAsset
	rows        bars.Rows
	from, until int64 // what is read lies between them
}

// decimals are those its prices are quoted with, or those that its first ones carry.
func (r *recording) decimals() int {
	if r.asset.Decimals != nil {
		return *r.asset.Decimals
	}
	closes := r.rows.Bid.Close
	return bars.Decimals(bars.LeastDecimals, closes[:min(2000, len(closes))])
}

// anchor is where the bars of a rule begin: its days of history, or the engine's, before the last restart time.
func (e *engine) anchor(rule *pine.Program, now time.Time) int64 {
	days := e.settings.HistoryDays
	if rule.HistoryDays != nil {
		days = *rule.HistoryDays
	}
	return e.lastRestart(now).AddDate(0, 0, -days).Unix()
}

// readRows reads what the feed wrote since of the epics of some rules.
func (e *engine) readRows(ctx context.Context, t *tickMark, due []*ruleRun) error {
	began := pytime.Now()
	read := map[string]bool{}
	for _, run := range due {
		epic := run.rule.Asset.Key
		if read[epic] {
			continue
		}
		read[epic] = true
		_, rows, err := e.read(ctx, epic, t.At)
		if err != nil {
			return err
		}
		t.RowsRead += rows
	}
	t.reading += since(began, pytime.Now())
	return nil
}

// read reads what the feed wrote of an epic since it was last read, and what a rule needs from before. It gives all that is
// read of it, nil for an epic the feed has not recorded, and how many rows are new here.
func (e *engine) read(ctx context.Context, epic string, now time.Time) (found *recording, rows int, err error) {
	from := int64(math.MaxInt64)
	for _, run := range e.on() {
		from = min(from, e.anchor(run.rule, now))
	}
	found = e.recorded[epic]
	switch {
	case found == nil:
		asset, there, err := e.feed.CapitalAsset(ctx, epic)
		if err != nil || !there {
			return nil, 0, err
		}
		found = &recording{asset: asset, from: from, until: from}
		e.recorded[epic] = found
	case from < found.from:
		// A rule wants more history than those before it, which keep their place in the rows.
		older, err := e.feed.CapitalBars(ctx, found.asset.ID, time.Unix(from, 0), time.Unix(found.from, 0))
		if err != nil {
			return nil, 0, err
		}
		rows = older.Len()
		older.Append(found.rows)
		found.rows, found.from = older, from
		for _, run := range e.runs {
			if run.series != nil && run.rule.Asset.Key == epic {
				run.next += rows
			}
		}
	}
	if e.covered > found.until {
		more, err := e.feed.CapitalBars(ctx, found.asset.ID, time.Unix(found.until, 0), time.Unix(e.covered, 0))
		if err != nil {
			return nil, 0, err
		}
		rows += more.Len()
		found.rows.Append(more)
		found.until = e.covered
	}
	return found, rows, nil
}

// series answers what a script asks for with request.security(), as its rule is run: the final bars of another series of the
// feed, from where the rule's own begin.
func (e *engine) series(ctx context.Context, ask runner.Ask) ([]bars.Candle, error) {
	began, mark := pytime.Now(), e.asking.mark
	defer func() {
		mark.Asks++
		mark.asking += since(began, pytime.Now())
	}()
	ticker, is := pine.ParseTicker(ask.Ticker)
	if !is || ticker.Asset.Provider != pine.Capital {
		return nil, fmt.Errorf("WATA has no live bars of %s: only Capital.com's (CAPITAL_<EPIC>)", pytext.Repr(ask.Ticker))
	}
	chart := pine.Bars{Kind: pine.RangeBars, Ticks: ticker.Ticks}
	if ticker.Ticks == 0 {
		chart = pine.Bars{Kind: pine.TimeBars, Timeframe: ask.Timeframe}
		if _, is := pine.TimeframeSeconds(ask.Timeframe); !is {
			return nil, fmt.Errorf("No bars of %s: from 10 seconds (10S) to a day (1440)", pytext.Repr(ask.Timeframe))
		}
	}
	now := pytime.Now()
	recorded, _, err := e.read(ctx, ticker.Asset.Key, now)
	if err != nil {
		return nil, err
	}
	if recorded == nil {
		return nil, fmt.Errorf("The Capital.com feed has not recorded %s", ticker.Asset.Key)
	}
	series, err := chart.Series(ticker.Side, recorded.decimals())
	if err != nil {
		return nil, err
	}
	rows := recorded.rows
	rows = rows.Slice(rows.From(e.anchor(e.asking.rule, now)), rows.Len())
	var asked []bars.Candle
	for _, bar := range series.Add(nil, rows, e.covered) {
		if opening := float64(bar.OpenTime); (ask.From == nil || opening >= *ask.From) && (ask.To == nil || opening <= *ask.To) {
			asked = append(asked, bar)
		}
	}
	return asked, nil
}
