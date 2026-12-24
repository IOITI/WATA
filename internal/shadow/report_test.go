package shadow

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
)

var began = time.Date(2027, 1, 14, 9, 0, 0, 0, time.UTC)

func at(seconds float64) time.Time { return began.Add(time.Duration(seconds * float64(time.Second))) }

var running = []postgres.ShadowUsage{
	{Role: "trader", StartedAt: at(-3600), SeenAt: at(3600)},
	{Role: "position_monitor", StartedAt: at(-3600), SeenAt: at(3600)},
}

func line(uuid string, second float64, outcome, reason string) postgres.Journaled {
	return postgres.Journaled{UUID: uuid, Action: "long", Outcome: outcome, Reason: reason, ReceivedAt: at(second), DecidedAt: at(second + 2)}
}

func purchase(uuid string, second float64, uic int, price, amount float64) postgres.Asked {
	return postgres.Asked{By: "trader", Purpose: "open", SignalUUID: uuid, At: at(second), UIC: uic, Price: price, Amount: amount}
}

func shown(c Comparison) string {
	var out bytes.Buffer
	c.Write(&out)
	return out.String()
}

func TestTheTradersAreComparedSignalBySignal(t *testing.T) {
	notSent := "Order rejected: " + NotSent
	live := []postgres.Journaled{
		line("bought", 0, "executed", ""), line("refused", 10, "refused", "Cooldown after loss"),
		line("turbo", 20, "executed", ""), line("decision", 30, "refused", "Max trades per day"),
		line("amount", 40, "executed", ""), line("missed", 50, "executed", ""),
		line("closed", 60, "closed", "Closed 1 position(s). Errors: 0"), line("before", -7200, "executed", ""),
	}
	mine := []postgres.Journaled{
		line("bought", 0, "failed", notSent), line("refused", 10, "refused", "Cooldown after loss"),
		line("turbo", 20, "failed", notSent), line("decision", 30, "failed", notSent),
		line("amount", 40, "failed", notSent),
		line("closed", 60, "ignored", "No open position to close"), line("extra", 70, "refused", "x"),
	}
	asked := []postgres.Asked{
		purchase("bought", 0.5, 211, 5.02, 98), purchase("turbo", 20.5, 211, 5.02, 98),
		purchase("amount", 40.5, 211, 5.02, 98), purchase("missed", 50.5, 211, 5.02, 98),
	}
	would := []postgres.Asked{
		purchase("bought", 0.7, 211, 5.03, 97), purchase("turbo", 20.5, 212, 5.02, 98),
		purchase("decision", 30.5, 211, 5.02, 98), purchase("amount", 40.5, 211, 5.02, 49),
	}
	c := CompareTrader(live, mine, asked, would, running)
	if c.Same != 2 || len(c.Differences) != 5 || c.Compared != 7 {
		t.Fatalf("%+v\n%s", c, shown(c))
	}
	said := shown(c)
	for _, want := range []string{
		"long turbo\n      live:   bought\n      shadow: another turbo (211, 212)",
		"long decision\n      live:   refused: Max trades per day\n      shadow: would have bought",
		"shadow: another amount at the same ask (-50 % in the shadow)",
		"long missed\n      live:   executed: \n      shadow: no line in its journal",
		"long extra\n      live:   no line in its journal",
		"not compared, 1: the live trader had sold before the shadow looked",
		"not compared, 1: the shadow was not running then",
		"live 0.50 s, 0.50 s, shadow 0.50 s, 0.70 s",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("not said: %q\n%s", want, said)
		}
	}
}

func sale(position string, second float64, reason string, bid float64) postgres.Asked {
	return postgres.Asked{By: "position_monitor", Purpose: "close", PositionID: position, At: at(second), Reason: reason, Price: bid}
}

func TestTheMonitorsSalesAreCompared(t *testing.T) {
	live := []postgres.Asked{
		sale("same", 0, "Stoploss -8.0% reached", 4.60), sale("same", 20, "Stoploss -8.0% reached", 4.55),
		sale("missed", 100, "Takeprofit", 6), sale("reason", 200, "Takeprofit at 20.1%", 6),
		sale("late", 300, "Takeprofit", 6), sale("bid", 400, "Takeprofit", 6), sale("admin", 500, "Explicit Close (position admin)", 5),
	}
	mine := []postgres.Asked{
		sale("same", 1, "Stoploss -8.2% reached", 4.61), sale("reason", 200, "Trailing stop at 20.1%", 6),
		sale("late", 345, "Takeprofit", 6), sale("bid", 400, "Takeprofit", 6.5), sale("extra", 600, "Stoploss", 4),
	}
	saw := []postgres.Seen{
		{PositionID: "gone", Bid: 5.00, At: at(640)}, // watched, never its 4.10
		{PositionID: "missed", Bid: 6, At: at(99)},   // it had the quote
		{PositionID: "between", Bid: 5, At: at(700)},
	}
	gone := sale("gone", 650, "Stoploss", 4.10)
	gone.Outcome = "accepted"
	between := sale("between", 700, "Stoploss; US100 between quotes: 4.10 from 4.20, 3 s", 4.10)
	between.Outcome = "accepted"
	live = append(live, gone, between)
	c := CompareMonitor(live, mine, saw, running)
	said := shown(c)
	if c.Same != 1 || len(c.Differences) != 6 || c.Asked != 1 {
		t.Fatalf("%s", said)
	}
	for _, want := range []string{
		"position missed\n      live:   sold: Takeprofit\n      shadow: not sold",
		"shadow: Trailing stop at 20.1%", "shadow: at 09:05:45", "shadow: on 6.5",
		"position extra\n      live:   not sold\n      shadow: would sell: Stoploss",
		"not compared, 1: the live sale took the position away before the shadow had the quote that decided it",
		"asked, not decided: 1", "position between",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("not said: %q\n%s", want, said)
		}
	}
}

func TestNothingOfTheAccountIsPrinted(t *testing.T) {
	for _, reason := range []string{
		"Insufficient funds: 1234.56 EUR for 98 units", "Balance 4,321 under the floor",
		`{'AccountKey': 'abcdEFGH1234ijkl|x==', 'ClientKey': 'zzzz9999YYYY'}`,
	} {
		said := printable(reason)
		for _, secret := range []string{"1234", "4,321", "abcdEFGH", "zzzz9999"} {
			if strings.Contains(said, secret) {
				t.Errorf("%q is said as %q", reason, said)
			}
		}
	}
	if said := printable("Max trades per day (8) reached"); said != "Max trades per day (8) reached" {
		t.Errorf("%q", said)
	}
}

func raised(key string, second float64, action, outcome string) postgres.Raised {
	return postgres.Raised{Rule: "r1", Name: "a rule", Key: key, Action: action, Mode: "live", Outcome: outcome,
		Bar: at(second), BarClosedAt: at(second + 10), RaisedAt: at(second + 10.1), Confidence: 1}
}

func TestTheEnginesSignalsAreComparedBarForBar(t *testing.T) {
	usage := []postgres.ShadowUsage{{Role: "ta_engine", StartedAt: at(-3600), SeenAt: at(3600)}}
	live := []postgres.Raised{
		raised("Up", 0, "long", "sent"), raised("Up", 60, "long", "failed"), raised("Down", 120, "short", "sent"),
		raised("Exit", 180, "close-position", "refused"),
	}
	mine := []postgres.Raised{
		raised("Up", 0, "long", "sent"), raised("Up", 60, "long", "sent"), raised("Exit", 180, "close-position", "sent"),
		raised("Up", 240, "long", "sent"),
	}
	c := CompareEngine(live, mine, usage)
	said := shown(c)
	if c.Same != 2 || len(c.Differences) != 3 {
		t.Fatalf("%s", said)
	}
	for _, want := range []string{
		"live:   short (live, sent, confidence 1)\n      shadow: not raised",
		"live:   close-position (live, refused, confidence 1)\n      shadow: close-position (live, sent, confidence 1)",
		"live:   not raised\n      shadow: long",
		"bar closed to signal raised: live 0.10 s, 0.10 s",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("not said: %q\n%s", want, said)
		}
	}
}
