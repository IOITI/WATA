package trader

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

type levels struct {
	given  []string // the trade levels, read in turn
	asked  int      // how often the full one was asked for
	refuse error
}

func (l *levels) Session(context.Context) (saxo.Session, error) {
	if len(l.given) == 0 {
		return saxo.Session{}, errors.New("no answer")
	}
	level := l.given[0]
	l.given = l.given[1:]
	return saxo.Session{TradeLevel: level, DataLevel: "Standard"}, nil
}
func (l *levels) TakeFullTrading(context.Context) error {
	l.asked++
	return l.refuse
}

type login struct {
	refusal string
	lapses  time.Time
}

func (l *login) Refused() string                           { return l.refusal }
func (l *login) Lapses(context.Context) (time.Time, error) { return l.lapses, nil }

// watching is a watch that says into a list, on the bubble's clock, which begins at midnight on the first of January 2000.
func watching(l *levels, a *login) (*watch, *[]string) {
	said := &[]string{}
	return &watch{log: slog.New(slog.DiscardHandler), zone: time.UTC, session: l, login: a, hours: func(time.Time) bool { return true },
		say: func(_ context.Context, text string) error { *said = append(*said, text); return nil }}, said
}

// news gives what was said since it was last asked.
func news(said *[]string) []string {
	all := *said
	*said = nil
	return all
}

// silenceOf is the tests' configuration with a number of minutes of silence that is said.
func silenceOf(t *testing.T, minutes any) *config.Config {
	t.Helper()
	content, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		t.Fatal(err)
	}
	data := value.(*pyjson.Object)
	data.Set("reporting", pyjson.Obj("signal_silence_minutes", minutes))
	c, err := config.New(data)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSignalsThatStoppedAreSaidOnceInTradingHours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := silenceOf(t, 30)
		open := false
		w := newWatch(c, time.UTC, func(time.Time) bool { return open }, slog.New(slog.DiscardHandler))
		said := []string{}
		w.say = func(_ context.Context, text string) error { said = append(said, text); return nil }
		check := func(after time.Duration, want ...string) {
			t.Helper()
			time.Sleep(after)
			w.lookForSignals(t.Context())
			if got := news(&said); !slices.Equal(got, want) {
				t.Errorf("said %q, not %q", got, want)
			}
		}
		check(31 * time.Minute) // outside the trading hours
		open = true
		check(0, "No signal for 31 min (the last at 00:00): TradingView's alerts, or the TA engine's signals, may have stopped.")
		check(time.Hour) // once
		w.heard()
		check(29 * time.Minute)
		check(2*time.Minute, "No signal for 31 min (the last at 01:31): TradingView's alerts, or the TA engine's signals, may have stopped.")
	})
}

// A number of minutes, above none, is what has the silence said.
func TestSilenceIsNeverSaidWithoutANumberOfMinutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, value := range []any{"30", true, -5, 0, nil} {
			c := silenceOf(t, value)
			w := newWatch(c, time.UTC, func(time.Time) bool { return true }, slog.New(slog.DiscardHandler))
			said := []string{}
			w.say = func(_ context.Context, text string) error { said = append(said, text); return nil }
			time.Sleep(24 * time.Hour)
			w.lookForSignals(t.Context())
			if len(said) != 0 || w.figures().Get("signal_silence_minutes") != nil {
				t.Errorf("with %v: %q", value, said)
			}
		}
	})
}

func TestALoginSaxoRefusesToRenewIsSaidEveryQuarterOfAnHourAndItsReturn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &login{refusal: "Saxo answered 401", lapses: time.Now().Add(36 * time.Minute)}
		w, said := watching(&levels{}, a)
		look := func(after time.Duration) []string {
			t.Helper()
			time.Sleep(after)
			if err := w.lookAtLogin(t.Context()); err != nil {
				t.Fatal(err)
			}
			return news(said)
		}
		first := look(0)
		if len(first) != 1 || !strings.Contains(first[0], "It lapses at 00:36: then nothing") {
			t.Fatalf("%q: 36 minutes are not yet close", first)
		}
		if w.refusesEntries() == "" {
			t.Error("entries are taken")
		}
		if again := look(15*time.Minute - time.Second); len(again) != 0 {
			t.Errorf("said again too soon: %q", again)
		}
		if again := look(time.Second); len(again) != 1 || !strings.Contains(again[0], "since 00:00") || !strings.Contains(again[0], "It lapses at 00:36: then") {
			t.Errorf("after a quarter of an hour: %q", again)
		}
		if close := look(15 * time.Minute); len(close) != 1 || !strings.Contains(close[0], "It lapses at 00:36, in 6 min: then") {
			t.Errorf("close to its lapse: %q", close)
		}
		a.refusal = ""
		if back := look(time.Minute); !slices.Equal(back, []string{"Saxo renews WATA's login again."}) || w.refusesEntries() != "" {
			t.Errorf("when it renews again: %q, %q", back, w.refusesEntries())
		}
		if again := look(time.Minute); len(again) != 0 {
			t.Errorf("its return is said twice: %q", again)
		}
	})
}

// check looks at the session after each of the waits.
func checked(t *testing.T, w *watch, waits ...time.Duration) {
	t.Helper()
	for _, wait := range waits {
		time.Sleep(wait)
		if err := w.lookAtSession(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestASessionBelowTheFullLevelIsSaidAndItsReturn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &levels{given: []string{saxo.FullTrading, "OrdersOnly", "OrdersOnly", saxo.FullTrading}}
		w, said := watching(l, &login{})
		checked(t, w, 0, 0, 5*time.Minute-time.Second) // read every five minutes, not before
		if len(l.given) != 3 || len(*said) != 0 {
			t.Fatalf("%d left to read, said %q", len(l.given), *said)
		}
		checked(t, w, time.Second, 5*time.Minute, 5*time.Minute)
		got := news(said)
		if len(l.given) != 0 || l.asked != 0 || len(got) != 2 || !strings.HasPrefix(got[0], "Saxo serves WATA's session at OrdersOnly (data Standard), not ") ||
			got[1] != "Saxo serves WATA's session at its full level again ("+saxo.FullTrading+")." {
			t.Errorf("asked %d, said %q", l.asked, got)
		}
	})
}

// With the full level wanted, it is asked for, read back ten seconds later, then every minute; taken by another session, it
// is asked for again and that is said.
func TestTheFullLevelIsAskedForAndAskedForAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &levels{given: []string{"OrdersOnly", saxo.FullTrading, saxo.FullTrading, "OrdersOnly", saxo.FullTrading}}
		w, said := watching(l, &login{})
		w.full = true
		checked(t, w, 0, 9*time.Second)
		if l.asked != 1 || len(l.given) != 4 || len(*said) != 0 {
			t.Fatalf("asked %d, %d left, said %q", l.asked, len(l.given), *said)
		}
		checked(t, w, time.Second)
		if got := news(said); len(got) != 1 || !strings.Contains(got[0], "as asked: real-time prices") {
			t.Fatalf("given: %q", got)
		}
		checked(t, w, time.Minute-time.Second)
		if len(l.given) != 3 {
			t.Fatal("read again before a minute")
		}
		checked(t, w, time.Second, time.Minute)
		if l.asked != 2 || len(l.given) != 1 {
			t.Fatalf("asked %d, %d left", l.asked, len(l.given))
		}
		if got := news(said); len(got) != 1 || !strings.HasPrefix(got[0], "Another session of the account took the full level") || !strings.Contains(got[0], "at 00:02.") {
			t.Fatalf("taken: %q", got)
		}
		checked(t, w, 10*time.Second)
		if got := news(said); len(got) != 1 || !strings.Contains(got[0], "as asked") {
			t.Errorf("given back: %q", got)
		}
	})
}

func TestARefusalOfTheFullLevelIsSaidOnceAQuarterOfAnHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &levels{given: []string{"OrdersOnly", "OrdersOnly", "OrdersOnly"}, refuse: errors.New("403 Forbidden")}
		w, said := watching(l, &login{})
		w.full = true
		checked(t, w, 0, time.Minute)
		if got := news(said); l.asked != 2 || len(got) != 1 || !strings.Contains(got[0], "403 Forbidden. The session stays at OrdersOnly") {
			t.Fatalf("asked %d, said %q", l.asked, got)
		}
		checked(t, w, 14*time.Minute)
		if got := news(said); l.asked != 3 || len(got) != 1 {
			t.Errorf("a quarter of an hour later, asked %d, said %q", l.asked, got)
		}
	})
}

// A check that fails does not stop the others.
func TestAWatchCheckThatFailsStopsNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, said := watching(&levels{}, &login{refusal: "Saxo answered 401"})
		w.look(t.Context())
		if len(*said) != 1 {
			t.Error(*said)
		}
	})
}
