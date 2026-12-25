package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/admin/signalrules"
	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
)

// What the engine does in every trouble is held to Python's own stories (stories_test.go). These are the cases to read: what
// protects a signal, and what the operator is told.

// ── signals ──

func TestTheAlertsOfAHistoryAreNoSignals(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.raises = func(int64) []string { return []string{"Up"} }
		w.tick()
		w.is("asked", w.forLive.sinceLast(), "load")
		first, last := w.forLive.given[0], w.forLive.given[len(w.forLive.given)-1]
		w.is("the history begins", openingOf(first), time.Date(2026, 10, 14, 21, 15, 0, 0, time.UTC))
		w.is("and ends", closeOf(last), begins)
		w.is("journaled", len(w.journaled), 0)
		w.is("state", w.now.State+", "+w.now.Detail, "running, 1 rule(s) on")
		// Nor after a restart of the rules, which gives them their history again.
		w.after(6)
		w.is("journaled of the new bar", len(w.journaled), 1)
		w.covered = begins.Add(13*time.Hour + 25*time.Minute).Unix()
		w.after(0)
		w.is("asked", w.forLive.sinceLast(), "append, load")
		w.is("journaled", len(w.journaled), 1)
	}, aRule("mode", "live"))
}

func TestASignalInShadowIsJournaledAndNeverSent(t *testing.T) {
	around(t, func(w *world) {
		w.forShadow.raises = on("Up", 0)
		w.tick()
		w.after(6)
		s := w.journaled[0]
		w.is("journaled", fmt.Sprint(len(w.journaled), s.Mode, s.Outcome, s.Action, *s.AlertTitle, s.Asset, s.Side, s.Bars, s.Index, s.ScriptVersion),
			fmt.Sprint(1, "shadow", "shadow", "long", "Up", "capital/US100", "bid", "1", "us100", 1))
		w.is("its bar", fmt.Sprint(s.BarTime, s.BarClosedAt, s.RaisedAt), fmt.Sprint(begins, begins.Add(time.Minute), begins.Add(time.Minute+settled)))
		w.is("done", w.did, "[journaled shadow]")
		w.is("posted", len(w.server.asked), 0)
	}, aRule())
}

// A signal is journaled before it is sent: whatever happens next, it is known.
func TestALiveSignalIsJournaledThenSentUnderItsKey(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.raises = on("Up", 0)
		w.tick()
		posting := w.server.do
		w.hand.(*sender).ask = func(ctx context.Context, r ask.Request) (*ask.Answer, error) {
			w.did = append(w.did, strings.TrimPrefix(r.URL, w.settings.WebServer))
			return posting(ctx, r)
		}
		w.did = nil
		w.after(6)
		// The rehearsal comes after the tick's signals.
		w.is("done", w.did, "[journaled sending /internal/signal 1 sent /internal/warm]")
		body := w.signals()[0]
		w.is("sent", string(pyjson.MustMarshal(body, pyjson.Style{})),
			`{"action": "long", "indice": "us100", "signal_timestamp": "2026-10-15T08:01:00Z", "alert_timestamp": "2026-10-15T08:01:01Z"}`)
		posted := w.server.asked[1]
		w.is("its key", posted.Headers["X-WATA-Signal-Key"], "aaaaaaaaaaaa:1")
		w.is("became", fmt.Sprint(w.became[0].Outcome, *w.became[0].HTTPStatus, w.became[0].UUID, w.became[0].Detail == nil), fmt.Sprint("sent", 200, signalID, true))
		w.is("the operator heard", w.heard(), "")
	}, aRule("mode", "live"))
}

func TestWhyALiveSignalIsNotSent(t *testing.T) {
	live := func(changes ...any) *pine.Program { return aRule(append([]any{"mode", "live"}, changes...)...) }
	for _, one := range []struct {
		name  string
		rules []*pine.Program
		set   func(*pine.EngineSettings)
		about func(w *world) // before the bar that raises the signal
		why   string
	}{
		{name: "another rule is live on its index", rules: []*pine.Program{live(), live("id", "bbbbbbbbbbbb")},
			why: "refused: More than one rule is live on us100: none of them sends"},
		{name: "TradingView's signals trade its index", about: func(w *world) { w.engine.sources = rules.SourcesFrom(nil) },
			why: "refused: TradingView's signals trade us100 (trade.config.signal_sources): the engine sends it none"},
		{name: "its bar closed too long ago", about: func(w *world) { w.until(begins.Add(135 * time.Second)) },
			why: "refused: The bar closed 75 s ago, more than 60 s"},
		{name: "the feed records no more", set: func(s *pine.EngineSettings) { s.MaxSignalAge = time.Hour }, about: func(w *world) { w.until(begins.Add(6 * time.Minute)) },
			why: "refused: The Capital.com feed is stale"},
	} {
		t.Run(one.name, func(t *testing.T) {
			if one.rules == nil {
				one.rules = []*pine.Program{live()}
			}
			if one.set == nil {
				one.set = func(*pine.EngineSettings) {}
			}
			aroundWith(t, one.set, func(w *world) {
				w.forLive.raises = on("Up", 0)
				w.tick()
				if one.about != nil {
					one.about(w)
				}
				w.covered += 60
				w.until(begins.Add(time.Minute + settled))
				w.tick()
				w.is("posted", len(w.signals()), 0)
				w.is("journaled", w.journaled[0].Outcome, "sending")
				w.is("became", w.why(), one.why)
				if heard := w.heard(); !strings.HasPrefix(heard, "⚠️ WATA TA engine, rule 'Cross on US100': long not sent. ") {
					w.Errorf("the operator heard %q", heard)
				}
			}, one.rules...)
		})
	}
}

// To the last moment: a bar may be as old as the limits say, the feed too.
func TestASignalIsSentUpToItsLimits(t *testing.T) {
	for name, one := range map[string]struct {
		oldest time.Duration // of a signal
		after  time.Duration // the bar's close and the feed's last row
	}{
		"its bar's":  {time.Minute, time.Minute},
		"the feed's": {time.Hour, 90 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			aroundWith(t, func(s *pine.EngineSettings) { s.MaxSignalAge = one.oldest }, func(w *world) {
				w.forLive.raises = on("Up", 0)
				w.tick()
				w.covered += 60
				w.until(begins.Add(time.Minute + one.after))
				w.tick()
				w.is("became", w.why(), "sent")
			}, aRule("mode", "live"))
		})
	}
}

// One moment, one trade: an entry sells the other side before it buys, and a close taken after it would sell what it bought.
func TestTheEntryOfABarWinsOverItsClose(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.raises = func(at int64) []string {
			switch at {
			case 0:
				return []string{"Down", "Up"}
			case 60:
				return []string{"Down"}
			}
			return nil
		}
		w.tick()
		w.after(6)
		w.is("journaled", w.did, "[journaled refused journaled sending 2 sent]")
		w.is("the close", w.journaled[0].Action, "")
		if why := w.journaled[0].Detail; !strings.HasPrefix(why, "close-position not sent: the same bar raised an entry, which sells the other side first") {
			w.Errorf("its reason: %s", why)
		}
		w.after(6)
		var sent []string
		for _, signal := range w.signals() {
			sent = append(sent, signal.Text("action"))
		}
		w.is("sent", sent, "[long close-position]")
	}, aRule("mode", "live", "alerts", []any{does("Up", "long"), does("Down", "close-position")}))
}

func TestABarEvaluatedAgainSendsNothingAgain(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.raises = on("Up", 0)
		w.tick()
		w.after(6)
		run := w.runs[0]
		t := &tickMark{}
		t.At = pytime.Now()
		if err := w.engine.signals(w.ctx, t, run, w.forLive.answer(run.rule.ID, w.forLive.given, false), w.forLive.given); err != nil {
			w.Error(err)
		}
		w.is("journaled, sent", fmt.Sprint(len(w.journaled), len(w.signals())), "1 1")
	}, aRule("mode", "live"))
}

// Nor does an alert of an earlier bar, whatever it was then.
func TestAnAlertOfAnEarlierBarIsNoSignal(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.after(12)
		run, given := w.runs[0], w.forLive.given
		w.forLive.raises = on("Up", 0, 60)
		t := &tickMark{}
		t.At = pytime.Now()
		if err := w.engine.signals(w.ctx, t, run, w.forLive.answer(run.rule.ID, given, false), given[1:]); err != nil {
			w.Error(err)
		}
		w.is("journaled", len(w.journaled), 1)
		w.is("its bar", w.journaled[0].BarTime, begins.Add(time.Minute))
	}, aRule("mode", "live"))
}

func TestAMessageThatNoActionIsReadInIsRefused(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.raises, w.forLive.messages = on("Down", 0), map[string]string{"Down": `{"action": "close-long"}`}
		w.tick()
		w.after(6)
		w.is("journaled", w.journaled[0].Outcome+w.journaled[0].Action, "refused")
		w.is("posted", len(w.signals()), 0)
	}, aRule("mode", "live"))
}

func TestWhatBecameOfASignalIsKeptAndSaid(t *testing.T) {
	for _, one := range []struct {
		answers      []any
		became, told string
	}{
		{[]any{taken}, "sent", ""},
		{[]any{noServer, noServer, taken}, "sent: Sent at attempt 3: the web server had not taken it before", ""},
		{[]any{said(503, "unavailable")}, "failed: unavailable", "❌ WATA TA engine, rule 'Cross on US100': long on us100 could not be sent (unavailable)."},
		{[]any{noServer, said(503, "unavailable")}, "failed: unavailable",
			"❌ WATA TA engine, rule 'Cross on US100': long on us100 could not be sent in 2 attempts (unavailable)."},
		{[]any{noServer}, "failed: ConnectError: All connection attempts failed",
			"❌ WATA TA engine, rule 'Cross on US100': long on us100 could not be sent in 5 attempts (ConnectError: All connection attempts failed)."},
	} {
		around(t, func(w *world) {
			w.forLive.raises = on("Up", 0)
			w.tick()
			w.server.answers = one.answers
			w.after(6)
			w.is("became", w.why(), one.became)
			w.is("told", w.heard(), one.told)
		}, aRule("mode", "live"))
	}
}

// Without an answer a signal is sent again, and never once its bar is older than a signal may be.
func TestASignalIsNotSentAgainOnceItIsTooOld(t *testing.T) {
	aroundWith(t, func(s *pine.EngineSettings) { s.MaxSignalAge = 5 * time.Second }, func(w *world) {
		w.forLive.raises = on("Up", 0)
		w.tick()
		w.server.answers = []any{noServer}
		w.after(6) // the bar is 1.5 s old: the pauses of 0.25, 0.75 and 1.5 s fit in the 3.5 s left, that of 2.5 s does not
		w.is("posted", len(w.signals()), 4)
		w.is("became", w.became[0].Outcome, "failed")
	}, aRule("mode", "live"))
}

// ── the token, and the rehearsals ──

func TestTheTokenIsThereBeforeTheFirstSignal(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.is("tokens left with a rule in shadow", len(w.server.tokens), 1)
		w.rules = []*pine.Program{aRule("mode", "live")}
		w.after(1)
		w.is("tokens left with a live one", len(w.server.tokens), 0)
	}, aRule())
	around(t, func(w *world) {
		w.server.tokens = nil
		w.tick()
		w.is("told", w.heard(), "⚠️ WATA TA engine: The web server's token could not be read: PostgresError. A live rule's signal may not be sent.")
		w.after(1)
		w.is("told again a moment later", w.heard(), "")
		w.after(60)
		w.is("told again after ten minutes", w.heard() != "", true)
	}, aRule("mode", "live"))
}

func TestTheWayOfASignalIsRehearsedWhileARuleIsLive(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.is("rehearsed for a rule in shadow", len(w.server.asked), 0)
		w.rules = []*pine.Program{aRule("mode", "live")}
		for range 4 {
			w.after(1)
		}
		w.is("rehearsed in 40 s", w.server.paths(), "[/internal/warm /internal/warm]")
		w.is("with", string(pyjson.MustMarshal(w.server.asked[1].JSON, pyjson.Style{})),
			`{"action": "daily_stats", "indice": "us100", "signal_timestamp": "2026-10-15T08:00:30Z", "alert_timestamp": "2026-10-15T08:00:31Z"}`)
		// It is no signal, and costs nothing when it fails.
		w.is("journaled", len(w.journaled), 0)
		w.server.answers = []any{noServer}
		w.after(1)
		w.is("told", w.heard(), "")
		w.is("state", w.now.State, "running")
	}, aRule())
}

// ── the rows of the feed ──

func TestATickBeginsAsSoonAsTheRowsAreThere(t *testing.T) {
	const ms = time.Millisecond
	for _, one := range []struct {
		name    string
		written time.Duration // after the boundary
		known   int64         // the seconds before the boundary that the last tick knew written
		gone    bool
		begins  time.Duration
	}{
		{"written at once", 10 * ms, 10, false, 30 * ms},
		{"written a little later", 45 * ms, 10, false, 50 * ms},
		{"then the feed is asked less", 300 * ms, 10, false, 350 * ms},
		{"never written", time.Hour, 10, false, 1500 * ms},
		{"a feed that was not writing is not asked", 10 * ms, 30, false, 1500 * ms},
		{"a database that does not answer", 10 * ms, 10, true, 1500 * ms},
	} {
		t.Run(one.name, func(t *testing.T) {
			around(t, func(w *world) {
				boundary := begins.Add(10 * time.Second)
				w.engine.covered = boundary.Unix() - one.known
				w.engine.feed = writing{w, boundary, boundary.Add(one.written)}
				if one.gone {
					w.gone = errors.New("the database is gone")
				}
				w.waitForRows(w.ctx, boundary)
				w.is("begins", time.Since(boundary), one.begins)
			})
		})
	}
	// The feed writes ten seconds within a hundredth of a second of their end: not to be asked before.
	if askFrom <= 10*ms || askFrom > 50*ms {
		t.Errorf("the feed is asked from %v after the boundary", askFrom)
	}
}

// writing is a feed that writes the ten seconds before a boundary at a moment.
type writing struct {
	feed
	boundary, at time.Time
}

func (f writing) CapitalWrittenUntil(ctx context.Context) (int64, bool, error) {
	if _, _, err := f.feed.CapitalWrittenUntil(ctx); err != nil || time.Now().Before(f.at) {
		return f.boundary.Unix() - 10, true, err
	}
	return f.boundary.Unix(), true, nil
}

func TestTheEngineStopsAtOnceBetweenTwoTicks(t *testing.T) {
	around(t, func(w *world) {
		ctx, stop := context.WithCancel(w.ctx)
		over := make(chan struct{})
		go func() { w.engine.serve(ctx, func() {}); close(over) }()
		time.Sleep(5 * time.Second)
		asked := time.Now()
		stop()
		<-over
		w.is("stopped after", time.Since(asked), time.Duration(0))
		w.is("its runners run", fmt.Sprint(w.forLive.running, w.forShadow.running), "false false")
		w.is("its measures are written", len(w.measures.ticks), 1)
	}, aRule("mode", "live"), aRule("id", "bbbbbbbbbbbb"))
}

// A signal on its way when the engine is asked to stop is sent, and what became of it kept.
func TestTheTickUnderWayIsFinished(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.raises = on("Up", 0)
		w.forLive.takes = map[string]time.Duration{"append": 2 * time.Second}
		w.tick()
		w.covered += 60
		w.until(begins.Add(time.Minute + settled))
		ctx, stop := context.WithCancel(w.ctx)
		time.AfterFunc(time.Second, stop)
		w.server.answers = []any{noServer, taken}
		w.engine.run(ctx)
		w.is("became", w.why(), "sent: Sent at attempt 2: the web server had not taken it before")
	}, aRule("mode", "live"))
}

func TestATickThatFailsIsSaidAndTheNextOneGoesOn(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.gone = errors.New("the connection is closed")
		if err := w.engine.tick(w.ctx); err == nil {
			w.Error("a tick without a database went well")
		}
		w.gone = nil
		w.forLive.raises = on("Up", 0)
		w.after(6)
		w.is("sent", len(w.signals()), 1)
		w.is("the failure is measured", w.measures.ticks[1].Error, "the connection is closed")
		// So is what no code should do, a run that it cut short ending as it began.
		w.forLive.asking = func(context.Context) { panic("broken") }
		w.covered += 60
		if err := w.engine.tick(w.ctx); err == nil || err.Error() != "broken" {
			w.Error(err)
		}
		synctest.Wait()
		last := w.measures.runs[len(w.measures.runs)-1]
		w.is("its run took", fmt.Sprint(last.EndedAt.Sub(last.StartedAt), last.Took), "0s 0")
		w.is("the failure is measured", w.measures.ticks[3].Error, "broken")
	}, aRule("mode", "live"))
}

// The next tick is that of the next ten seconds, or comes shortly after one that took more than its own.
func TestALongTickIsFollowedShortly(t *testing.T) {
	for took, next := range map[time.Duration]time.Duration{
		3 * time.Second: 11500 * time.Millisecond, 10 * time.Second: 21500 * time.Millisecond, 10*time.Second + time.Millisecond: 13001 * time.Millisecond,
	} {
		around(t, func(w *world) {
			w.forLive.takes = map[string]time.Duration{"load": took}
			ctx, stop := context.WithTimeout(w.ctx, 25*time.Second)
			defer stop()
			w.engine.run(ctx)
			synctest.Wait()
			w.is(fmt.Sprintf("after one of %v, the next begins", took), w.measures.ticks[1].At.Sub(begins), next)
		}, aRule("mode", "live"))
	}
}

// ── rules that change ──

func TestWhatAChangeOfARuleAsksOfItsRunner(t *testing.T) {
	read := func(titles ...string) []any {
		var alerts []any
		for _, title := range titles {
			alerts = append(alerts, does(title, "long"))
		}
		return alerts
	}
	for _, one := range []struct {
		name          string
		before, after []any
		live, shadow  string
	}{
		{"nothing", nil, nil, "", "append"},
		{"its name", nil, []any{"name", "Another"}, "", "append"},
		{"what an alert does", nil, []any{"alerts", []any{does("Up", "short"), does("Down", "message")}}, "", "append"},
		{"fewer alerts", nil, []any{"alerts", read("Up")}, "", "append"},
		{"an alert its runs leave out", []any{"alerts", read("Up")}, []any{"alerts", read("Up", "Down")}, "", "unload, load"},
		{"alert() read as messages", nil, []any{"alert_calls", "message"}, "", "unload, load"},
		{"a plot to read", nil, []any{"confidence_plot", "Confidence"}, "", "unload, load"},
		{"an input", nil, []any{"inputs", []any{pyjson.Obj("id", "in_0", "value", 9)}}, "", "unload, load"},
		{"its history", nil, []any{"history_days", 1}, "", "unload, load"},
		{"switched off", nil, []any{"mode", "off"}, "", "unload"},
		{"switched on", []any{"mode", "off"}, []any{"mode", "shadow"}, "", "load"},
		{"taken live: the live rules' runner", nil, []any{"mode", "live"}, "load", "unload"},
		{"out of live", []any{"mode", "live"}, []any{"mode", "shadow"}, "unload", "load"},
	} {
		t.Run(one.name, func(t *testing.T) {
			// Another rule keeps the shadow rules' runner up.
			another := aRule("id", "bbbbbbbbbbbb", "bars", pyjson.Obj("type", "time", "timeframe", "1440"))
			around(t, func(w *world) {
				w.tick()
				w.forLive.sinceLast()
				w.forShadow.sinceLast()
				w.rules[0] = aRule(append(one.before, one.after...)...)
				w.after(6)
				w.is("the live rules' runner", w.forLive.sinceLast(), one.live)
				w.is("the shadow rules' runner", w.forShadow.sinceLast(), one.shadow)
			}, aRule(one.before...), another)
		})
	}
}

func TestARuleThatIsDeletedIsUnloaded(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.rules = nil
		w.after(6)
		w.is("asked", w.forLive.sinceLast(), "load, unload")
		w.is("state", w.now.State+", "+w.now.Detail, "idle, No rule is on")
		w.is("rules", len(w.fares), 0)
	}, aRule("mode", "live"))
	around(t, func(w *world) {
		w.tick()
		w.rules = w.rules[1:]
		w.after(6)
		w.is("asked, the other one kept", w.forShadow.sinceLast(), "load, load bbbbbbbbbbbb, unload, append bbbbbbbbbbbb")
	}, aRule(), aRule("id", "bbbbbbbbbbbb"))
}

// One live rule takes the place of another in one save: the one switched off sends nothing more.
func TestALiveRuleTakesThePlaceOfAnother(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.raises = on("Up", 0)
		w.tick()
		w.rules = []*pine.Program{aRule("id", "bbbbbbbbbbbb", "mode", "live"), aRule("mode", "off")}
		w.after(6)
		w.is("asked", w.forLive.sinceLast(), "load, unload, load bbbbbbbbbbbb")
		w.is("posted", len(w.signals()), 0)
	}, aRule("mode", "live"))
}

// Two rules of one epic have a history of their own each: the one that comes later has what it needs read from before.
func TestARuleHasTheHistoryItAsksFor(t *testing.T) {
	around(t, func(w *world) {
		w.from = begins.AddDate(0, 0, -3).Unix()
		w.tick()
		w.rules = append(w.rules, aRule("id", "bbbbbbbbbbbb", "history_days", 1))
		w.after(6)
		restart := begins.Add(-10*time.Hour - 45*time.Minute)
		w.is("asked", w.forShadow.sinceLast(), "load, load bbbbbbbbbbbb, append")
		w.is("the first begins", openingOf(w.forShadow.loads[0].Bars[0]), restart)
		w.is("the second begins", openingOf(w.forShadow.loads[1].Bars[0]), restart.AddDate(0, 0, -1))
		w.is("read", w.read, "[US100 -38700 to 0 US100 -125100 to -38700 US100 0 to 60]")
		// The rows from before moved the place of the first in them: it has its new bar, and that one alone.
		w.is("given", w.ran(), "b load 2086, a append 1")
		w.after(6)
		w.is("then", w.ran()+" "+openingOf(w.forShadow.given[0]).String(), "a append 1, b append 1 "+begins.Add(time.Minute).String())
	}, aRule())
}

// The page of the signal rules says how many bars a rule would run on before it is made: as many as the engine loads.
func TestTheConsoleCountsTheBarsThatTheEngineLoads(t *testing.T) {
	minutes := func(timeframe string) *pyjson.Object { return pyjson.Obj("type", "time", "timeframe", timeframe) }
	ticks := func(count int) *pyjson.Object { return pyjson.Obj("type", "range", "ticks", count) }
	for _, asked := range []struct {
		bars *pyjson.Object
		days int
	}{{minutes("1"), 0}, {minutes("1"), 1}, {minutes("45S"), 1}, {minutes("60"), 2}, {ticks(60), 1}, {ticks(25), 2}} {
		rule := aRule("bars", asked.bars, "history_days", asked.days)
		around(t, func(w *world) {
			w.from = begins.Add(-60 * time.Hour).Unix()
			w.tick()
			loaded, atRestart := w.forShadow.loads[0].Bars, 0
			for _, bar := range loaded {
				if bar.CloseTime <= w.restarted.UnixMilli() {
					atRestart++
				}
			}
			count := signalrules.CountHistory(asked.days, 21*60+15, float64(begins.Unix()))
			rows, _ := w.CapitalBars(w.ctx, 0, time.Unix(count.First(), 0), begins)
			if err := count.Count(rule.Bars, rule.Side, new(1), rows); err != nil {
				t.Fatal(err)
			}
			w.is(fmt.Sprintf("counted of %+v, %d days", rule.Bars, asked.days), []int{count.AtRestart, count.Loaded}, []int{atRestart, len(loaded)})
			if len(loaded) == atRestart || (atRestart == 0) != (asked.days == 0) {
				t.Errorf("%+v, %d days: %d bars loaded, %d of them before the restart: nothing is held", rule.Bars, asked.days, len(loaded), atRestart)
			}
		}, rule)
	}
}

// What is read of an epic, and from when, is no other's.
func TestTheEpicsOfTheRulesAreReadApart(t *testing.T) {
	gold, unknown := pyjson.Obj("provider", "capital", "key", "GOLD"), pyjson.Obj("provider", "capital", "key", "DE40")
	around(t, func(w *world) {
		w.from = begins.AddDate(0, 0, -3).Unix()
		w.tick()
		w.is("sought, each once", w.sought, "[US100 GOLD DE40]")
		w.is("read, each once", w.read, "[US100 -38700 to 0 GOLD -38700 to 0]")
		w.is("run", w.ran(), "a load 645, b load 645, c load 645")
		w.is("a rule without bars", w.fares["dddddddddddd"].State+", "+w.fares["dddddddddddd"].Detail, "waiting, The Capital.com feed has not recorded DE40")
		w.rules = append(w.rules, aRule("id", "ffffffffffff", "history_days", 1))
		w.after(6)
		w.is("run with one that has more history", w.ran(), "f load 2086, a append 1, b append 1, c append 1")
	}, aRule(), aRule("id", "bbbbbbbbbbbb"), aRule("id", "cccccccccccc", "asset", gold), aRule("id", "dddddddddddd", "asset", unknown), aRule("id", "eeeeeeeeeeee", "asset", unknown))
}

func TestARunnerIsToldWhatItsRuleReads(t *testing.T) {
	for _, one := range []struct {
		changes []any
		want    string
	}{
		{nil, "{false [Down Up] false false}"},
		{[]any{"alerts", []any{does("Up", "long"), does("Down", "ignore")}, "alert_calls", "message", "confidence_plot", "Confidence"}, "{false [Up] true true}"},
	} {
		around(t, func(w *world) {
			w.tick()
			w.is("told", *w.forShadow.loads[0].Reads, one.want)
		}, aRule(one.changes...))
	}
}

// ── scripts that fail, runners that end ──

func undeclared() error {
	return &runner.Failed{Said: pyjson.Obj("message", "Undeclared identifier", "file", "script", "line", 4)}
}

func TestAScriptThatFailsIsLeftAloneForAWhile(t *testing.T) {
	around(t, func(w *world) {
		w.forShadow.fails = map[string]error{"load": undeclared()}
		w.tick()
		w.is("state", w.fares["aaaaaaaaaaaa"].State+", "+w.fares["aaaaaaaaaaaa"].Detail, "error, The script does not run: Undeclared identifier (script, line 4)")
		w.is("told", w.heard(), "⚠️ WATA TA engine, rule 'Cross on US100': The script does not run: Undeclared identifier (script, line 4)")
		w.after(6)
		w.is("asked", w.forShadow.sinceLast(), "load")
		w.forShadow.fails = nil
		w.after(24)
		w.is("asked five minutes later", w.forShadow.sinceLast(), "load")
		w.is("state", w.fares["aaaaaaaaaaaa"].State, "running")
	}, aRule())
}

func TestTheTroublesOfAnAgentsRuleAreSaidOnceADay(t *testing.T) {
	for madeBy, times := range map[string]int{"": 4, "claude": 1} {
		around(t, func(w *world) {
			w.forShadow.fails = map[string]error{"load": undeclared()}
			w.tick()
			for range 3 {
				w.after(60)
			}
			w.is("told", len(w.told), times)
		}, aRule("made_by", madeBy))
	}
}

// A shadow rule that ends its runner makes the shadow rules load again. The live rules miss nothing.
func TestAShadowRunnerThatEndsCostsTheLiveRulesNothing(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.raises = on("Up", 0)
		w.tick()
		w.forShadow.ends = map[string]bool{"append": true}
		w.after(6)
		w.is("the live rules' runner", w.forLive.sinceLast(), "load, append")
		w.is("sent", len(w.signals()), 1)
		w.is("the shadow rule", w.fares["bbbbbbbbbbbb"].State+", "+w.fares["bbbbbbbbbbbb"].Detail, "error, The Pine runner ended (exit code 9)")
		w.is("the engine", w.now.State, "running")
		w.is("told", w.heard(), "⚠️ WATA TA engine: The Pine runner ended (exit code 9), while running 'Shadow'.")
		w.forLive.raises = nil
		w.after(6)
		w.is("the live rules' runner", w.forLive.sinceLast(), "append")
		w.is("the shadow rules'", fmt.Sprint(w.forShadow.sinceLast(), w.forShadow.starts), fmt.Sprint("load bbbbbbbbbbbb, append bbbbbbbbbbbb", 1))
		w.after(5 * 60 / 10)
		w.is("the shadow rules', five minutes later", fmt.Sprint(w.forShadow.sinceLast(), w.forShadow.starts), fmt.Sprint("load bbbbbbbbbbbb", 2))
	}, aRule("mode", "live"), aRule("id", "bbbbbbbbbbbb", "name", "Shadow"))
}

// What the Python does wrong and the Go does not (docs/go-port/README.md): this fails on the Python's way, and so does the
// test before it, whose shadow rule was run again at the next tick.
func TestTheLiveRulesDoNotWaitForTheShadowRulesRunner(t *testing.T) {
	around(t, func(w *world) {
		var live, shadow time.Duration
		began := time.Now()
		w.forShadow.takes = map[string]time.Duration{"start": 100 * time.Millisecond}
		w.forLive.asking = func(context.Context) { live = time.Since(began) }
		w.forShadow.asking = func(context.Context) { shadow = time.Since(began) }
		w.tick()
		w.is("after its runner began, a live rule runs", live, time.Duration(0))
		w.is("a shadow rule", shadow, 100*time.Millisecond)
		// Gone between two ticks, it is started again at the turn of its first rule too.
		w.forShadow.running = false
		w.covered += 10
		w.until(time.Unix(w.covered, 0).Add(settled))
		began = time.Now()
		w.tick()
		w.is("again, a live rule runs", live, time.Duration(0))
		w.is("and a shadow rule", shadow, 100*time.Millisecond)
	}, aRule("mode", "live"), aRule("id", "bbbbbbbbbbbb"))
}

// The other rules of a runner that ended are not given to it: they would be said to have ended it.
func TestOnlyTheRuleThatEndedItsRunnerIsBlamed(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.forShadow.ends = map[string]bool{"append": true}
		w.after(6)
		w.is("asked", w.forShadow.sinceLast(), "load, load bbbbbbbbbbbb, append")
		w.is("told", w.heard(), "⚠️ WATA TA engine: The Pine runner ended (exit code 9), while running 'Cross on US100'.")
		w.is("the other rule", w.fares["bbbbbbbbbbbb"].State, "loading")
		w.is("skipped", w.measures.ticks[1].Skipped, 1)
	}, aRule(), aRule("id", "bbbbbbbbbbbb", "name", "Another"))
}

func TestTheShadowRulesRunWithoutTheLiveRulesRunner(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.fails = map[string]error{"start": errors.New("no such file")}
		w.tick()
		w.is("asked", w.forShadow.sinceLast(), "load bbbbbbbbbbbb")
		w.is("skipped", w.measures.ticks[0].Skipped, 1)
	}, aRule("mode", "live"), aRule("id", "bbbbbbbbbbbb"))
}

func TestALiveRunnerThatEndsLeavesTheShadowRulesTheirs(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.forLive.ends = map[string]bool{"append": true}
		w.after(6)
		w.is("the shadow rules' runner", w.forShadow.sinceLast(), "load bbbbbbbbbbbb, append bbbbbbbbbbbb")
	}, aRule("mode", "live"), aRule("id", "bbbbbbbbbbbb"))
}

// The kernel may stop a runner between two ticks. Its rules begin again, with nothing to say.
func TestARunnerGoneBetweenTwoTicksIsStartedAgain(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.forShadow.running = false
		w.after(6)
		w.is("asked", w.forShadow.sinceLast(), "load, load")
		w.is("told", w.heard(), "")
		w.is("state", w.now.State, "running")
	}, aRule())
}

func TestARunnerThatDoesNotStartIsTriedLessAndLess(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.fails = map[string]error{"start": errors.New("no such file")}
		var tried []int64
		for range 60 {
			before := w.forLive.starts
			w.after(1)
			if w.forLive.starts > before {
				tried = append(tried, w.covered-begins.Unix())
			}
		}
		w.is("tried", tried, "[10 20 40 100 400]")
		w.is("state", w.now.State+", "+w.now.Detail, "runner_down, The Pine runner does not start: no such file")
		w.is("told once in ten minutes", w.heard(), "⚠️ WATA TA engine: The Pine runner does not start: no such file")
	}, aRule("mode", "live"))
}

// ── two runners, and a tick of ten seconds ──

func TestTheLiveRulesComeFirst(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.after(6)
		var ran []string
		for _, run := range w.measures.runs {
			ran = append(ran, run.RuleID[:1]+" "+run.Kind)
		}
		w.is("ran", strings.Join(ran, ", "), "b load, d load, a load, c load, b append, d append, a append, c append")
	}, aRule(), aRule("id", "bbbbbbbbbbbb", "mode", "live"), aRule("id", "cccccccccccc"), aRule("id", "dddddddddddd", "mode", "live", "indice", "dax"))
}

// Past its share of a tick, a shadow rule keeps its bars for the next one, and is then the first.
func TestTheShadowRulesHaveAShareOfTheTick(t *testing.T) {
	aroundWith(t, func(s *pine.EngineSettings) { s.ShadowTime = time.Second }, func(w *world) {
		w.forShadow.takes = map[string]time.Duration{"load": 2 * time.Second, "append": 2 * time.Second}
		for _, want := range []string{"load bbbbbbbbbbbb", "load cccccccccccc", "load dddddddddddd", "append bbbbbbbbbbbb"} {
			w.tick()
			w.is("the shadow rules' runner", w.forShadow.sinceLast(), want)
			w.covered += 60
			w.until(time.Unix(w.covered, 0).Add(settled))
		}
		w.is("the bars it was given", len(w.forShadow.given), 3)
		w.is("the live rules' runner", w.forLive.sinceLast(), "load, append, append, append")
		w.is("put off", fmt.Sprint(w.measures.ticks[0].Deferred, w.measures.ticks[1].Deferred), "[cccccccccccc dddddddddddd] [dddddddddddd bbbbbbbbbbbb]")
	}, aRule("mode", "live"), aRule("id", "bbbbbbbbbbbb"), aRule("id", "cccccccccccc"), aRule("id", "dddddddddddd"))
}

func TestTheShadowRulesRunnerIsThereOnlyForThem(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.is("started", fmt.Sprint(w.forLive.starts, w.forShadow.starts), "1 0")
		w.rules = append(w.rules, aRule("id", "bbbbbbbbbbbb"))
		w.after(1)
		w.is("with one of them on", w.forShadow.running, true)
		w.rules = w.rules[:1]
		w.after(1)
		w.is("without", w.forShadow.running, false)
	}, aRule("mode", "live"))
}

func TestEveryRuleStartsAgainOnceADay(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		restart := begins.Add(13*time.Hour + 15*time.Minute)
		w.covered = restart.Add(10 * time.Minute).Unix()
		w.after(0)
		w.is("asked", w.forShadow.sinceLast(), "load, load")
		w.is("a new process", w.forShadow.starts, 2)
		w.is("from", openingOf(w.forShadow.given[0]), restart)
		w.is("measured", fmt.Sprint(w.measures.ticks[0].Restarted, w.measures.ticks[1].Restarted), "false true")
	}, aRule())
}

func TestTheStateSaysWhatTheEngineDoes(t *testing.T) {
	around(t, func(w *world) {
		w.tick()
		w.is("figures", string(pyjson.MustMarshal(w.now.Figures, pyjson.Style{})), `{"rules": 2, "live": 1, "shadow": 0, "failing": 0, "covered_until": 1792051200, `+
			`"runner": {"pinets": "0.13.1", "node": "v24"}, "runner_starts": 1, "shadow_runner_starts": 0, `+
			`"monitoring": {"days": 7, "waiting": 0, "dropped": 0, "written_at": null, "purged_at": null, "error": null}}`)
		w.is("a rule that is off", w.fares["bbbbbbbbbbbb"].State, "off")
		w.until(begins.Add(10 * time.Minute))
		w.tick()
		w.is("state", w.now.State+", "+w.now.Detail, "stale_feed, The Capital.com feed is not recording: nothing is sent")
		w.engine.programs = func() (pine.Programs, error) {
			return pine.Programs{Refused: []pine.Refused{{ID: "*", Why: "rules.json is not JSON"}, {ID: "cccccccccccc", Why: "The script changed on disk"}}}, nil
		}
		w.after(60)
		w.is("state", w.now.State+", "+w.now.Detail, "error, rules.json is not JSON")
		w.is("a rule that cannot run", w.fares["cccccccccccc"].State+", "+w.fares["cccccccccccc"].Detail, "error, The script changed on disk")
	}, aRule("mode", "live"), aRule("id", "bbbbbbbbbbbb", "mode", "off"))
}

// ── continued runs, and what checks them ──

func always(why string) func(string) string { return func(string) string { return why } }

func TestAContinuedRunIsCheckedNowAndThen(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.holds = always("")
		w.tick()
		w.after(6)
		w.after(6)
		w.after(6)
		w.is("asked", w.forLive.sinceLast(), "load, append, check, append, append")
		for range 9 {
			w.after(6)
		}
		w.is("ten minutes later", w.forLive.sinceLast(), "append, append, append, append, append, append, append, append, check, append")
		w.is("figures", string(pyjson.MustMarshal(w.fares["aaaaaaaaaaaa"].Figures, pyjson.Style{})),
			`{"milliseconds": 3, "continued": true, "whole": null, "checks": 2, "whole_since": null, "whole_for": null, "runner": "live"}`)
	}, aRule("mode", "live"))
	around(t, func(w *world) {
		w.tick()
		w.after(6)
		w.is("a script that is run whole", w.forLive.sinceLast(), "load, append")
		w.is("why", w.fares["aaaaaaaaaaaa"].Figures.Text("whole"), "this runner runs every rule whole")
	}, aRule("mode", "live"))
}

// One check a tick, the live rules' first, and none that would hold the next tick.
func TestACheckWaitsForATickThatHasTheTime(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.holds, w.forShadow.holds = always(""), always("")
		w.tick()
		w.after(6)
		w.is("the live rules' runner", w.forLive.sinceLast(), "load bbbbbbbbbbbb, append bbbbbbbbbbbb, check bbbbbbbbbbbb")
		w.is("the shadow rules'", w.forShadow.sinceLast(), "load, append")
		w.after(1)
		w.is("at the next tick", w.forShadow.sinceLast(), "check")
	}, aRule(), aRule("id", "bbbbbbbbbbbb", "mode", "live"))
	around(t, func(w *world) {
		// A whole run took 8 s: a check would end after the next tick began, but once it is ten minutes late it is made.
		w.forLive.holds, w.forLive.takes = always(""), map[string]time.Duration{"load": 8 * time.Second}
		w.tick()
		w.after(6)
		w.is("asked", w.forLive.sinceLast(), "load, append")
		w.after(48)
		w.is("asked", w.forLive.sinceLast(), "append")
		w.after(6)
		w.is("late", w.forLive.sinceLast(), "append, check")
	}, aRule("mode", "live"))
	around(t, func(w *world) {
		// Four seconds are gone, and five are expected: it ends a second before the next tick, which is what it may do.
		w.forLive.holds, w.forLive.takes = always(""), map[string]time.Duration{"load": 4 * time.Second, "append": 4 * time.Second}
		w.tick()
		w.after(6)
		w.is("asked", w.forLive.sinceLast(), "load, append, check")
	}, aRule("mode", "live"))
	for compared, want := range map[int64]string{0: "append, check", 1: "append"} {
		around(t, func(w *world) {
			// How long a whole run takes is known from the last check, if it ran one.
			w.forLive.holds, w.forLive.takes, w.forLive.compares = always(""), map[string]time.Duration{"check": 8 * time.Second}, &compared
			w.tick()
			w.after(6)
			w.is("asked", w.forLive.sinceLast(), "load, append, check")
			w.after(60)
			w.is(fmt.Sprintf("ten minutes after a check of %d bars", compared), w.forLive.sinceLast(), want)
		}, aRule("mode", "live"))
	}
}

// The run whose check is due the longest comes first, and one that was checked a moment ago hides no other.
func TestTheChecksTakeTurns(t *testing.T) {
	around(t, func(w *world) {
		w.forShadow.holds = always("")
		w.tick()
		w.after(6)
		w.is("both due as long", w.forShadow.sinceLast(), "load, load bbbbbbbbbbbb, append, append bbbbbbbbbbbb, check")
		w.after(6)
		w.is("then", w.forShadow.sinceLast(), "append, append bbbbbbbbbbbb, check bbbbbbbbbbbb")
	}, aRule(), aRule("id", "bbbbbbbbbbbb"))
	minutes := func(count string) *pyjson.Object { return pyjson.Obj("type", "time", "timeframe", count) }
	around(t, func(w *world) {
		w.forShadow.holds = always("")
		w.tick()
		w.after(30)
		w.is("after five minutes", w.forShadow.sinceLast(), "load, load bbbbbbbbbbbb, append, check")
		w.after(60)
		w.is("after fifteen, the second due since its load", w.forShadow.sinceLast(), "append, append bbbbbbbbbbbb, check bbbbbbbbbbbb")
		w.after(1)
		w.is("then", w.forShadow.sinceLast(), "check")
		w.after(60)
		w.is("ten minutes later, the second without a new bar", w.forShadow.sinceLast(), "append, check")
	}, aRule("bars", minutes("5")), aRule("id", "bbbbbbbbbbbb", "bars", minutes("15")))
}

func TestARunThatAWholeOneDiffersFromIsNeverContinuedAgain(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.holds, w.forLive.differs = always(""), []string{`alertcondition "Up" at 2026-10-15T08:00:00Z only in the whole run`}
		w.tick()
		w.after(6)
		w.is("told", w.heard(), `⚠️ WATA TA engine, rule 'Cross on US100': a whole run differed from its continued run: alertcondition "Up" at 2026-10-15T08:00:00Z only in the whole run. `+
			`Each new bar runs its script whole from now on.`)
		w.is("figures", string(pyjson.MustMarshal(w.fares["aaaaaaaaaaaa"].Figures, pyjson.Style{})), `{"milliseconds": 3, "continued": false, `+
			`"whole": "a whole run differed from its continued run: alertcondition \"Up\" at 2026-10-15T08:00:00Z only in the whole run", "checks": 0, `+
			`"whole_since": "2026-10-15T08:01:01.500000+00:00", "whole_for": "differed", "runner": "live"}`)
		// Not after the daily restart either.
		w.covered = begins.Add(13*time.Hour + 25*time.Minute).Unix()
		w.after(0)
		w.is("asked", fmt.Sprint(*w.forLive.loads[0].Continued, *w.forLive.loads[1].Continued), "true false")
		w.is("why", strings.HasSuffix(w.fares["aaaaaaaaaaaa"].Figures.Text("whole"), "only in the whole run, until the engine starts again"), true)
	}, aRule("mode", "live"))
	around(t, func(w *world) {
		w.forLive.holds, w.forLive.differs = always(""), []string{}
		w.tick()
		w.after(6)
		w.is("told", w.heard(), "⚠️ WATA TA engine, rule 'Cross on US100': a whole run differed from its continued run: no detail. Each new bar runs its script whole from now on.")
	}, aRule("mode", "live"))
}

// A runner that ended while it held continued runs may have run short of memory for them.
func TestARunnerThatEndedWithContinuedRunsHoldsNoneUntilTheRestart(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.holds = always("")
		w.tick()
		w.forLive.ends = map[string]bool{"append": true}
		w.after(6)
		w.after(5*60/10 + 1)
		w.is("why", w.fares["aaaaaaaaaaaa"].Figures.Text("whole"), "its runner ended while it held continued runs, until 2026-10-15T21:15:00+00:00")
		w.covered = begins.Add(13*time.Hour + 25*time.Minute).Unix()
		w.after(0)
		var continued []bool
		for _, load := range w.forLive.loads {
			continued = append(continued, *load.Continued)
		}
		w.is("asked", continued, "[true false true]")
	}, aRule("mode", "live"))
}

const heapFull = "the runner's heap would be 72 % full at its next check, past the 60 % it may be at holding runs"

// A run let go for its runner's heap costs a whole run at each new bar until the daily restart: said once, with what holds it.
func TestARunLetGoForTheHeapIsSaidWithWhatHoldsIt(t *testing.T) {
	aroundWith(t, func(s *pine.EngineSettings) { s.RunnerMemory = 512 }, func(w *world) {
		w.forLive.holds, w.forLive.raises = always(""), on("Up", 60)
		w.tick()
		w.after(6)
		w.is("told", w.heard(), "")
		w.forLive.holds = always(heapFull)
		w.after(6)
		w.is("the signal of its bar is sent", len(w.signals()), 1)
		w.is("told", w.heard(), "⚠️ WATA TA engine, rule 'Cross on US100': "+heapFull+". Each new bar runs its script whole over its 1 bars from now on, slower as they grow, "+
			"until the daily restart at 21:15 UTC. A larger heap for its runner holds it: trade.config.ta_engine.runner_memory_mb, 512 MB now, read at the engine's start.")
		last := w.measures.runs[len(w.measures.runs)-1]
		w.is("on its measure", string(pyjson.MustMarshal(last.Figures, pyjson.Style{})), `{"left_continued": "`+heapFull+`", "cause": "heap"}`)
		w.is("in its state", w.fares["aaaaaaaaaaaa"].Figures.Text("whole_since")+" "+w.fares["aaaaaaaaaaaa"].Figures.Text("whole_for"), "2026-10-15T08:02:01.500000+00:00 heap")
		w.after(6)
		w.is("told again", w.heard(), "")
	}, aRule("mode", "live"))
	aroundWith(t, func(s *pine.EngineSettings) { s.ShadowRunnerMemory = 256 }, func(w *world) {
		w.forShadow.holds = always(heapFull)
		w.tick()
		w.is("from its load", strings.HasSuffix(w.heard(), "trade.config.ta_engine.shadow_runner_memory_mb, 256 MB now, read at the engine's start."), true)
	}, aRule())
}

// ── what a script asks for ──

func TestAScriptReadsTheOtherBarsOfTheFeed(t *testing.T) {
	around(t, func(w *world) {
		var got []string
		asks := []runner.Ask{
			{Ticker: "CAPITAL_US100", Timeframe: "5"}, {Ticker: "CAPITAL_US100", Timeframe: "5", From: new(float64(begins.Add(-time.Hour).UnixMilli()))},
			{Ticker: "CAPITAL_US100.ASK", Timeframe: "10S", From: new(float64(begins.Add(-10 * time.Minute).UnixMilli())), To: new(float64(begins.Add(-5 * time.Minute).UnixMilli()))},
			{Ticker: "CAPITAL_US100", Timeframe: "5S"}, {Ticker: "DUKASCOPY_US100", Timeframe: "5"}, {Ticker: "CAPITAL_DE40", Timeframe: "5"},
		}
		w.forShadow.holds = always("")
		w.forShadow.asking = func(ctx context.Context) {
			for _, one := range asks {
				if made, err := w.series(ctx, one); err != nil {
					got = append(got, err.Error())
				} else {
					got = append(got, fmt.Sprintf("%d from %s", len(made), openingOf(made[0]).Format("15:04:05")))
				}
			}
		}
		w.tick()
		w.is("given", strings.Join(got, "\n"), strings.Join([]string{
			"129 from 21:15:00", "12 from 07:00:00", "31 from 07:50:00",
			"No bars of '5S': from 10 seconds (10S) to a day (1440)", "WATA has no live bars of 'DUKASCOPY_US100': only Capital.com's (CAPITAL_<EPIC>)",
			"The Capital.com feed has not recorded DE40",
		}, "\n"))
		w.is("measured", w.measures.runs[0].Asks, len(asks))
		// From where the rule's own bars begin, whatever history another one has.
		got, asks = nil, asks[:1]
		w.from = begins.AddDate(0, 0, -3).Unix()
		w.rules = append(w.rules, aRule("id", "bbbbbbbbbbbb", "history_days", 1))
		w.after(30)
		w.is("asked", w.forShadow.sinceLast(), "load, load bbbbbbbbbbbb, append, check")
		w.is("given", got, "[418 from 21:15:00 130 from 21:15:00 130 from 21:15:00]")
		w.after(60)
		w.is("asked", w.forShadow.sinceLast(), "append, append bbbbbbbbbbbb, check bbbbbbbbbbbb")
		got = nil
		w.after(6)
		// A check runs its own rule's script, whichever rule came last.
		w.is("asked", w.forShadow.sinceLast(), "append, append bbbbbbbbbbbb, check")
		w.is("given", got, "[132 from 21:15:00 420 from 21:15:00 132 from 21:15:00]")
	}, aRule())
}

// ── what the engine measures of itself ──

func TestARunIsMeasuredWithItsSignals(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.raises, w.forLive.takes = on("Up", 0), map[string]time.Duration{"append": 250 * time.Millisecond}
		w.tick()
		w.after(6)
		run, tick := w.measures.runs[1], w.measures.ticks[1]
		w.is("the run", fmt.Sprint(run.Kind, run.Mode, run.Runner, run.Took, *run.PineTS, run.BarsGiven, *run.BarsHeld, run.Alerts, run.Signals, run.Outcome), fmt.Sprint("append", "live", "live", 250, 3, 1, 1, 1, 1, "ok"))
		// Its signal is found by its rule and its moment.
		w.is("its moment", run.Tick, w.journaled[0].RaisedAt)
		w.is("its bar", run.BarClosedAt, begins.Add(time.Minute))
		w.is("done", run.DoneAt.Sub(run.StartedAt), 250*time.Millisecond)
		w.is("the tick", fmt.Sprint(tick.At, tick.Took, tick.RowsRead, tick.CoveredUntil, tick.RulesOn, tick.Runs, tick.Loads, tick.Failed), fmt.Sprint(run.Tick, 250, 6, begins.Add(time.Minute), 1, 1, 0, 0))
		w.is("the first one says so", fmt.Sprint(w.measures.ticks[0].Figures.Get("first"), tick.Figures.Get("first")), "true <nil>")
	}, aRule("mode", "live"))
}

func TestTheRunsThatFailAreToldApart(t *testing.T) {
	around(t, func(w *world) {
		w.forLive.fails = map[string]error{"load": undeclared()}
		w.tick()
		w.forLive.fails = nil
		w.after(30)
		w.forLive.ends = map[string]bool{"append": true}
		w.after(6)
		var outcomes []string
		var failed []int
		for i, run := range w.measures.runs {
			outcomes, failed = append(outcomes, run.Outcome), append(failed, w.measures.ticks[i].Failed)
		}
		w.is("outcomes", fmt.Sprint(outcomes, failed), "[failed ok ended] [1 0 1]")
	}, aRule("mode", "live"))
}

func TestATickIsARow(t *testing.T) {
	long := strings.Repeat("é", detailCharacters)
	tick := tickMark{EngineTick: postgres.EngineTick{At: begins, Error: long + "é"}}
	row, _ := tick.row(begins.Add(-time.Second), memory{
		live: &process.Memory{Held: 1.5, Most: 2.5}, shadow: &process.Memory{Held: 3.5, Most: 4.5}, engine: &process.Memory{Held: 5.5},
		container: &process.Usage{Used: 3 << 20, Limit: 1<<30 + 1<<19}, kills: new(6),
	})
	// The clock may step back.
	if !row.EndedAt.Equal(begins) || row.Took != 0 || row.Error != long {
		t.Errorf("ended %v in %d ms, %.20s", row.EndedAt, row.Took, row.Error)
	}
	if got := fmt.Sprint(*row.LiveRSS, *row.LivePeak, *row.ShadowRSS, *row.ShadowPeak, *row.EngineRSS, *row.MemoryUsed, *row.MemoryLimit, *row.OOMKills); got != "1.5 2.5 3.5 4.5 5.5 3 1024.5 6" {
		t.Error(got)
	}
	// What the system does not say is not known.
	row, _ = tick.row(begins, memory{})
	if row.LiveRSS != nil || row.ShadowPeak != nil || row.EngineRSS != nil || row.MemoryLimit != nil || row.OOMKills != nil {
		t.Errorf("%+v", row)
	}
}

// The measures are not what a signal waits for.
func TestASignalIsSentWhateverBecomesOfTheMeasures(t *testing.T) {
	for _, store := range []*kept{{fails: errors.New("the database is gone")}, {takes: time.Hour}} {
		around(t, func(w *world) {
			w.engine.measured.store = store
			w.forLive.raises = on("Up", 0)
			w.tick()
			w.after(6)
			w.is("sent", len(w.signals()), 1)
			time.Sleep(measuresWithin)
			synctest.Wait()
			w.is("lost", w.engine.measured.dropped, 2)
		}, aRule("mode", "live"))
	}
}
