package protections

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func read(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

// same is Go's answer set beside Python's, both as json.dumps writes them.
func same(t *testing.T, asked string, got any, python string) error {
	t.Helper()
	if found, want := reference.Spaced(written(got)), written(read(t, python)); found != want {
		return reference.Different(asked, found, want)
	}
	return nil
}

func amount(value any) *float64 {
	if found, is := pyjson.Real(value); is {
		return &found
	}
	return nil
}

func TestPythonSaysTheSameProtections(t *testing.T) {
	markettest.Pythons(t)
	reference.Each(t, "checks", func(c struct{ Which, Given, Said string }) error {
		given := read(t, c.Given).(*pyjson.Object)
		object := func(key string) *pyjson.Object { found, _ := given.Get(key).(*pyjson.Object); return found }
		flag := func(key string) bool { return given.Get(key) == true }
		var said *pyjson.Object
		switch c.Which {
		case "signal_source":
			said = signalSource(object("rule"), object("webhook"))
		case "saxo":
			said = saxoCheck(object("status"), object("session"), flag("full"))
		case "paused":
			var since time.Time
			if text, is := given.Get("since").(string); is {
				found, err := time.Parse(time.RFC3339, text)
				if err != nil {
					return err
				}
				since = found
			}
			zone, err := pytime.Zone(given.Text("zone"))
			if err != nil {
				return err
			}
			said = pausedCheck(since, flag("account"), flag("edge"), zone)
		case "day_limits":
			said = dayLimits(object("config"))
			said.Set("detail", strings.TrimSuffix(said.Text("detail"), notSized)) // which the Python does not say
		case "breakers":
			said = breakersCheck(object("config"))
		case "account_guard":
			said = accountGuard(object("config"), amount(given.Get("value")))
		case "edge_guard":
			least, _ := pyjson.Real(given.Get("least_trades"))
			said = edgeGuard(object("rule"), guardFacts{
				enabled: flag("enabled"), on: flag("guard_on"), liveReference: flag("live_reference"),
				riskRule: flag("risk_rule"), entry: object("entry"), leastTrades: int(least),
			})
		case "release_window":
			today, err := pytime.ParseDate(given.Text("today"))
			if err != nil {
				return err
			}
			said = releaseWindow(object("config"), market.News(), today)
		case "telegram":
			set, known := given.Get("set").(bool)
			said = telegram(set, known)
		}
		return same(t, c.Which+" "+c.Given, said, c.Said)
	}, reference.Renamed{Was: "after a stop-loss", Is: "after a loss"}) // whatever ended the position
}

func objects(value any) []*pyjson.Object {
	found := []*pyjson.Object{}
	for _, one := range value.([]any) {
		found = append(found, one.(*pyjson.Object))
	}
	return found
}

func TestPythonBuysTheSame(t *testing.T) {
	reference.Each(t, "funds", func(c struct {
		Trades, Signals, Settings, Value, Source, Entries, Check string
		WhatIf                                                   string `json:"what_if"`
	}) error {
		asked := c.Trades + " " + c.Signals + " " + c.Settings + " " + c.Value
		entries := EntriesOf(objects(read(t, c.Trades)), objects(read(t, c.Signals)))
		made := []any{}
		for _, entry := range entries {
			var sure any
			if entry.Confidence != nil {
				sure = *entry.Confidence
			}
			made = append(made, pyjson.Obj("at", entry.At, "ask", entry.Ask, "confidence", sure))
		}
		if err := same(t, "entries "+asked, made, c.Entries); err != nil {
			return err
		}
		live, err := settings.Read(read(t, c.Settings).(*pyjson.Object))
		if err != nil {
			return err
		}
		whatIf, err := FundsWhatIf(&live, amount(read(t, c.Value)), entries, read(t, c.Source))
		if err != nil {
			return err
		}
		if err := same(t, "what_if "+asked, whatIf, c.WhatIf); err != nil {
			return err
		}
		return same(t, "check "+asked, fundsCheck(whatIf), c.Check)
	})
}

// The page lists the checks in one order, whichever could be read.
func TestTheChecksComeInThePagesOrder(t *testing.T) {
	listed := ordered(map[string]*pyjson.Object{
		"telegram":      telegram(true, true),
		"paused":        pausedCheck(time.Time{}, false, false, time.UTC),
		"signal_source": notRead("signal_source", "Signal source", errors.New("the web server did not answer")),
	})
	ids := []string{}
	for _, one := range listed {
		ids = append(ids, one.Text("id"))
	}
	if got := written(ids); got != `["signal_source", "paused", "telegram"]` {
		t.Fatal(got)
	}
	want := `{"id": "signal_source", "label": "Signal source", "state": "open", ` +
		`"detail": "Not read: the web server did not answer", "link": null}`
	if got := written(listed[0]); got != want {
		t.Fatal(got)
	}
}

// A session below the full level that nobody asked to raise is left open, and leads to the setting that would ask.
func TestALowerSessionNotAskedForLeadsToTheSetting(t *testing.T) {
	said := saxoCheck(pyjson.Obj("where", "database", "has_token", true, "refresh_token_expired", false),
		pyjson.Obj("trade_level", "OrdersOnly"), false)
	want := `{"config": {"group": "saxo", "path": "trade.config.saxo_session.full_trading_level"}}`
	if said.Text("state") != open || written(said.Get("link")) != want {
		t.Fatal(written(said))
	}
}
