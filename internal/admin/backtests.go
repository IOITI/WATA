package admin

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/IOITI/wata/internal/admin/autopsy"
	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/datapages"
	"github.com/IOITI/wata/internal/admin/dayindicator"
	"github.com/IOITI/wata/internal/admin/nightly"
	"github.com/IOITI/wata/internal/admin/paper"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// backtests puts together the runs asked for from the pages, and what asks for runs by itself once the market is closed:
// the days traded on paper, and the configurations made again.
func (c *console) backtests() {
	scripts := pine.NewScripts(c.Scripts)
	rules := pine.NewRules(scripts)
	c.runs = backtests.New(backtests.Options{
		Folder: c.Backtests, Prices: c.Prices, Config: c.ConfigPath, Scripts: scripts, Code: backtests.Digest(program.Root()),
		Workers: c.Workers, Queued: c.Queued, Longest: c.Longest, AnswersKept: new(int64(c.AnswersKept) << 20),
		Log: c.as("backtests"), Publish: c.hub.Publish,
	})
	c.requests = &backtests.Requests{Runs: c.runs, Book: c.book, Orders: c.reader, Prices: c.prices, Zone: c.Zone}
	c.paper = &paper.Trading{
		Runs: c.runs, Requests: c.requests, Book: c.book, Rules: rules, Config: c.written, Log: c.as("paper"),
	}
	c.evenings = nightly.New(nightly.Options{
		Runs: c.runs, Requests: c.requests, Config: c.written, Log: c.as("backtest_nightly"), Say: c.telegram.Send,
		Judged: c.judged,
	})
	c.atEnd(c.evenings.Wait)

	// Those of one word first: a run's own would take their addresses for its id.
	c.add(&paper.Pages{Trading: c.paper, On: c.BacktestsOn})
	c.add(&nightly.Pages{Backtests: c.evenings, On: c.BacktestsOn, Bot: c.vault.TelegramSet})
	pages := &backtests.Pages{
		Runs: c.runs, Requests: c.requests, On: c.BacktestsOn, Desk: c.desk, Editor: c.editor, Config: c.config,
		Live: c.indicesLive, Bars: minutesOf(c.assets), Exports: c.research,
		Drawn:    dayindicator.Source{Scripts: scripts, Rules: rules, History: rulehistory.New(c.Scripts, c.as("rule_history"))},
		Recorded: history.NewAssets(history.NewDukascopy(c.Prices), c.reader, nil),
	}
	if c.LuxAlgoOn {
		pages.Challenged = c.library.Challenged
	}
	c.add(pages)
	c.library.Knowledge.Runs = theList{c.runs}
	c.cleanups.Backtests = c.runs
	if c.BacktestsOn {
		c.behind(c.runs.Work)
		c.behind(c.paper.Keep)
		c.behind(c.evenings.Keep)
	}
}

// judged are the runs that the AI agent gave a verdict on, as its file says: none while it cannot be read.
func (c *console) judged() ([]string, error) {
	verdicts, _ := jsonfile.Object(filepath.Join(c.Agent, "verdicts.json"))
	var ids []string
	for about := range verdicts.Keys() {
		if id, is := strings.CutPrefix(about, "run:"); is {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// theList gives the runs as the Backtests page first lists them.
type theList struct{ *backtests.Runs }

func (l theList) Listed() []*pyjson.Object {
	return l.List(backtests.Filter{}, 0, backtests.MostListed)
}

// minutesOf gives the minutes of an asset's bid on a day, as its page draws them. One without a close is left out.
func minutesOf(assets *datapages.Pages) autopsy.Bars {
	return func(ctx context.Context, provider, key string, day pytime.Date) ([]autopsy.Bar, error) {
		found, err := assets.BarsOf(ctx, provider, key, &day, &day, 60)
		if err != nil {
			return nil, err
		}
		var minutes []autopsy.Bar
		for _, row := range found.List("bars") {
			cells, _ := row.([]any) // when it starts, its open, high, low and close
			if len(cells) < 5 || cells[4] == nil {
				continue
			}
			start, _ := pyjson.Number(cells[0])
			high, _ := pyjson.Number(cells[2])
			low, _ := pyjson.Number(cells[3])
			last, _ := pyjson.Number(cells[4])
			minutes = append(minutes, autopsy.Bar{Start: start, High: high, Low: low, Close: last})
		}
		return minutes, nil
	}
}
