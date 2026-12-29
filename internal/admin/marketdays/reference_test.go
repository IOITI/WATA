package marketdays_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/admin/marketdays"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/research/experiments"
)

// A note's id is random and its moment the real clock's.
var noted = regexp.MustCompile(`"id": "n[0-9a-f]{8}", "at": "[^"]*"`)

func said(value any) string {
	text := noted.ReplaceAllString(string(pyjson.MustMarshal(value, pyjson.Style{})), `"id": "n", "at": "t"`)
	if os.Getenv("SAID_FULL") != "" || len(text) <= 1500 {
		return text
	}
	sum := sha256.Sum256([]byte(text))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// prices are an index's minute bars, made of whole numbers alone, as the questions make them.
type prices struct{ held *pyjson.Object }

func (p prices) span(key string) (first, last int64, there bool) {
	found := p.held.List(key)
	if len(found) == 0 {
		return 0, 0, false
	}
	first, _ = pyjson.Whole(found[0])
	last, _ = pyjson.Whole(found[1])
	return first, last, true
}

func (p prices) Described(_ context.Context, asset marketdays.Asset) (*marketdays.Described, error) {
	first, last, there := p.span(asset.Key)
	if !there {
		return nil, nil
	}
	return &marketdays.Described{Description: asset.Key + " made up", First: first, Last: last}, nil
}

func (p prices) Minutes(_ context.Context, asset marketdays.Asset, start, end float64) ([]daykind.Bar, error) {
	first, last, there := p.span(asset.Key)
	if !there {
		return nil, nil
	}
	var s int64
	for _, c := range asset.Key {
		s += int64(c)
	}
	var found []daykind.Bar
	begins := int64(start) - int64(start)%60
	for t := max(begins, first-first%60); t <= last && float64(t) < end; t += 60 {
		d, m := t/86400, t%86400/60
		if (d+s)%19 == 3 || (m*7+d*3+s)%41 == 0 || (d+s)%11 == 5 && 600 <= m && m < 900 {
			continue
		}
		amp, slope, period := 1+(d*13+s)%9, (d*7+s)%11-5, 60+(d+s)%5*45
		wave := m%(2*period) - period
		wave = max(wave, -wave)
		o := amp*wave/2 + (slope*m+100000)/8 - 12500 + (d*31+s)%50*6
		c := o + (m*7919+d*104729+s)%23 - 11
		high, low := max(o, c)+(m*13+s)%7, min(o, c)-(m*17+s)%5
		value := func(ticks int64) float64 { return 20000.0 + float64(ticks)/10 }
		found = append(found, daykind.Bar{T: t, Open: value(o), High: value(high), Low: value(low), Close: value(c), Updates: (m + d) % 4})
	}
	return found, nil
}

type runs struct{ runs, paper *pyjson.Object }

func (r runs) run(id string) (*pyjson.Object, error) {
	if !r.runs.Has(id) {
		return nil, refuse.NotFoundf("No such backtest")
	}
	return r.runs.In(id), nil
}

func (r runs) Days(id string) ([]*pyjson.Object, error) {
	found, err := r.run(id)
	return found.Objects("days"), err
}

func (r runs) Trades(id string) ([]*pyjson.Object, error) {
	found, err := r.run(id)
	return found.Objects("trades"), err
}

func (r runs) Signals(id string) ([]*pyjson.Object, error) {
	found, err := r.run(id)
	return found.Objects("signals"), err
}

func (r runs) SettingsOf(id string) (*pyjson.Object, error) {
	found, err := r.run(id)
	return found.In("settings"), err
}

func (r runs) Paper(bool) *pyjson.Object {
	rules := &pyjson.Object{}
	for rule, days := range r.paper.All() {
		rules.Set(rule, pyjson.Obj("days", days))
	}
	return pyjson.Obj("rules", rules, "live", nil)
}

func decoded(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func dayIn(t *testing.T, call *pyjson.Object, key string) *pytime.Date {
	t.Helper()
	if !pyjson.Truthy(call.Get(key)) {
		return nil
	}
	day, err := pytime.ParseDate(call.Text(key))
	if err != nil {
		t.Fatal(err)
	}
	return &day
}

func texts(call *pyjson.Object, key string) []string {
	var found []string
	for _, one := range call.List(key) {
		found = append(found, one.(string))
	}
	return found
}

func flag(call *pyjson.Object, key string) bool { held, _ := call.Get(key).(bool); return held }

func ask(t *testing.T, s *marketdays.Service, call *pyjson.Object, clock *time.Time) (any, error) {
	t.Helper()
	ctx := context.Background()
	asset, window := call.Text("asset"), call.Text("window")
	day := func() pytime.Date { return *dayIn(t, call, "day") }
	switch call.Text("op") {
	case "overview":
		return s.Overview(ctx, marketdays.Asked{
			First: dayIn(t, call, "first"), Last: dayIn(t, call, "last"), Asset: asset, Window: window, By: call.Text("by"),
			Releases: call.Text("releases"), Configurations: texts(call, "configurations"), Shapes: texts(call, "shapes"),
			Sizes: texts(call, "sizes"), ReleaseKinds: texts(call, "kinds"), WithoutRules: !flag(call, "real"),
		})
	case "day":
		return s.Day(ctx, marketdays.DayAsked{
			Day: day(), Asset: asset, Configurations: texts(call, "configurations"), Every: flag(call, "every"),
			Mapped: flag(call, "mapped"), WithoutRules: !flag(call, "real"),
		})
	case "alike":
		return s.Alike(ctx, marketdays.AlikeAsked{
			Day: day(), Asset: asset, Window: window, Configurations: texts(call, "configurations"),
			Mapped: flag(call, "mapped"), WithoutRules: !flag(call, "real"),
		})
	case "similar":
		return s.Similar(ctx, day(), asset, window)
	case "by_kind":
		return s.ByKind(ctx, marketdays.KindAsked{
			Shape: call.Text("shape"), Size: call.Text("size"), Gap: call.Text("gap"), Before: call.Text("before"),
			First: dayIn(t, call, "first"), Last: dayIn(t, call, "last"), Asset: asset, Window: window,
		})
	case "today":
		return s.Today(ctx, asset)
	case "calibration":
		return s.Calibration(ctx, asset, window)
	case "kinds_between":
		found, err := s.KindsBetween(ctx, *dayIn(t, call, "first"), *dayIn(t, call, "last"))
		if found == nil {
			return nil, err
		}
		return found, err
	case "add_note":
		found, err := s.AddNote(ctx, marketdays.NoteAsked{
			Note:  daynotes.Note{By: "claude:mac", Day: day(), Window: window, Causes: texts(call, "causes"), Text: call.Text("text")},
			Asset: asset,
		})
		if err != nil {
			return nil, err
		}
		return found, nil
	case "notes":
		found, err := s.DayNotes(daynotes.Query{Limit: 100})
		return found.Get("total"), err
	case "catch_up":
		most, _ := pyjson.Whole(call.Get("most"))
		return s.CatchUp(ctx, int(most))
	case "recompute":
		return s.Recompute(asset, dayIn(t, call, "first"), dayIn(t, call, "last"))
	case "save":
		return s.SaveSettings(ctx, call.In("body"))
	case "settings":
		found, err := s.Settings(ctx)
		var digest any
		if d := s.TypingDigest(); d != "" {
			digest = d
		}
		return pyjson.Obj("settings", found, "digest", digest), err
	case "finished":
		s.RunFinished()
		return nil, nil
	}
	seconds, _ := pyjson.Whole(call.Get("seconds"))
	*clock = clock.Add(time.Duration(seconds) * time.Second)
	return nil, nil
}

func TestService(t *testing.T) {
	markettest.Pythons(t)
	reference.Each(t, "service", func(c struct {
		World, Calls string
		Answers      []string
		Files        string
	}) error {
		folder := t.TempDir()
		world := decoded(t, c.World).(*pyjson.Object)
		config := filepath.Join(folder, "config.json")
		if err := os.WriteFile(config, pyjson.MustMarshal(world.Get("config"), pyjson.Style{}), 0o600); err != nil {
			return err
		}
		clock, _, err := pytime.Parse(world.Text("now"))
		if err != nil {
			return err
		}
		positions := world.Objects("positions")
		service := marketdays.New(marketdays.Options{
			Backtests: filepath.Join(folder, "backtests"), ConfigPath: config,
			Reader: prices{world.In("held")}, Runs: runs{world.In("runs"), world.In("paper")},
			Configurations: func(context.Context) (*pyjson.Object, error) {
				return pyjson.Obj("items", world.Get("items")), nil
			},
			Rules: func() ([]*pyjson.Object, error) { return world.Objects("rules"), nil },
			Positions: func(_ context.Context, rules []string, from, to time.Time) ([]*pyjson.Object, error) {
				var found []*pyjson.Object
				for _, p := range positions {
					opened, _, err := pytime.Parse(p.Text("execution_time_open"))
					if err != nil {
						return nil, err
					}
					if slices.Contains(rules, p.Text("rule_id")) && !opened.Before(from) && opened.Before(to) {
						found = append(found, p.Clone())
					}
				}
				return found, nil
			},
			LockBox: func() *experiments.LockBox {
				held := world.List("box")
				if len(held) == 0 {
					return nil
				}
				from, _ := pytime.ParseDate(held[0].(string))
				box := &experiments.LockBox{From: from}
				if to, is := held[1].(string); is {
					day, _ := pytime.ParseDate(to)
					box.To = &day
				}
				return box
			},
			Clock: func() time.Time { return clock }, News: market.News(), Days: market.Days(),
			Log: slog.New(slog.DiscardHandler), Redact: func(text string) string { return text },
		})
		var wrong []string
		for i, one := range decoded(t, c.Calls).([]any) {
			call := one.(*pyjson.Object)
			value, err := ask(t, service, call, &clock)
			got := ""
			if refused, is := errors.AsType[*refuse.Error](err); is {
				got = "refused: " + refused.Error()
			} else if err != nil {
				got = "error: " + err.Error()
			} else {
				got = said(value)
			}
			if got != c.Answers[i] {
				wrong = append(wrong, fmt.Sprintf("call %d %s:\n got %.700s\nwant %.700s", i, pyjson.MustMarshal(call, pyjson.Style{}), got, c.Answers[i]))
			}
		}
		top := filepath.Join(folder, "backtests", "market_days", "features")
		entries, _ := os.ReadDir(top)
		var kept []string
		for _, entry := range entries {
			content, err := os.ReadFile(filepath.Join(top, entry.Name()))
			if err != nil {
				return err
			}
			sum := sha256.Sum256(content)
			kept = append(kept, entry.Name()+" "+hex.EncodeToString(sum[:]))
		}
		if found := strings.Join(kept, " "); found != c.Files {
			wrong = append(wrong, "the files kept differ")
		}
		if len(wrong) > 0 {
			return errors.New(strings.Join(wrong[:min(len(wrong), 3)], "\n"))
		}
		return nil
	})
}
