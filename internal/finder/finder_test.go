package finder

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/turbo"
)

var account = saxo.Account{Key: "AbC|dE=="} // as Python's questions name it

// event is something that happened, in milliseconds since the finder was made.
type event struct {
	at   int64
	what string
}

func (e *event) UnmarshalJSON(written []byte) error {
	return json.Unmarshal(written, &[]any{&e.at, &e.what})
}

func (e event) String() string { return fmt.Sprintf("%d ms: %s", e.at, e.what) }

// diary keeps what is said to a log, and when.
type diary struct {
	began time.Time
	mu    sync.Mutex
	said  []event
}

// line is a diary's handler, for one logger.
type line struct {
	*diary
	name string
}

func (l line) Enabled(context.Context, slog.Level) bool { return true }
func (l line) WithGroup(string) slog.Handler            { return l }
func (l line) WithAttrs(attributes []slog.Attr) slog.Handler {
	return line{l.diary, attributes[0].Value.String()}
}

func (l line) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	level := r.Level.String()
	if r.Level == slog.LevelWarn {
		level = "WARNING"
	}
	l.said = append(l.said, event{time.Since(l.began).Milliseconds(), level + " " + l.name + " " + r.Message})
	return nil
}

// told is an answer of Saxo's, or how there was none.
type told struct {
	Body  string `json:"body"`
	Name  string `json:"kind"`
	Text  string `json:"text"`
	Takes int64  `json:"takes"`
}

func (a told) Kind() string  { return a.Name }
func (a told) Error() string { return a.Text }

// scripted is a Saxo that answers by a script: the last answer to a question again once they were all given.
type scripted struct {
	script map[string][]told
	began  time.Time

	mu    sync.Mutex
	turns map[string]int
	asked []event
}

func (s *scripted) answer(ctx context.Context, what string, query *pyjson.Object) ([]*pyjson.Object, error) {
	s.mu.Lock()
	s.asked = append(s.asked, event{time.Since(s.began).Milliseconds(), text(query)})
	turn := s.turns[what]
	s.turns[what]++
	s.mu.Unlock()
	answers := s.script[what]
	if len(answers) == 0 {
		return nil, fmt.Errorf("asked for %s", what)
	}
	turn = min(turn, len(answers)-1)
	if err := pause.For(ctx, time.Duration(answers[turn].Takes)*time.Millisecond); err != nil {
		return nil, err
	}
	if answers[turn].Name != "" {
		return nil, answers[turn]
	}
	read, err := pyjson.UnmarshalString(answers[turn].Body)
	object, _ := read.(*pyjson.Object)
	return object.Objects("Data"), err
}

func (s *scripted) Instruments(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	return s.answer(ctx, "search", query)
}

func (s *scripted) InfoPrices(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	what := "Terms "
	if query.Text("FieldGroups") == "Quote" {
		what = "Quote "
	}
	return s.answer(ctx, what+query.Text("AssetType"), query)
}

func (s *scripted) InstrumentDetails(ctx context.Context, _ saxo.Account, uic int, assetType string) (*pyjson.Object, error) {
	rows, err := s.answer(ctx, "details", pyjson.Obj("Uic", uic, "AssetType", assetType))
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// text is a value as Python writes it, "null" for none.
func text(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func read(t *testing.T, written string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(written)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// configured is a configuration with these values, by their paths.
func configured(t *testing.T, settings *pyjson.Object) *config.Config {
	t.Helper()
	c, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	for path, value := range settings.All() {
		c.Lay(path, value)
	}
	return c
}

func TestASearchIsPythons(t *testing.T) {
	type question struct {
		Settings string            `json:"settings"`
		Script   map[string][]told `json:"script"`
		Steps    []struct {
			Wait       int64           `json:"wait"`
			What       string          `json:"what"`
			Direction  turbo.Direction `json:"direction"`
			Underlying string          `json:"underlying"`
		} `json:"steps"`
		Asked   []event `json:"asked"`
		Said    []event `json:"said"`
		Results []struct {
			Found  string `json:"found"`
			Rows   string `json:"rows"`
			Known  string `json:"known"`
			Groups string `json:"groups"`
			Error  string `json:"error"`
			At     int64  `json:"at"`
		} `json:"results"`
	}
	relive := func(t *testing.T, c question) error {
		began := time.Now()
		saw := &diary{began: began}
		client := &scripted{script: c.Script, began: began, turns: map[string]int{}}
		f := New(configured(t, read(t, c.Settings).(*pyjson.Object)), client, account, slog.New(line{saw, "root"}))
		for i, step := range c.Steps {
			time.Sleep(time.Duration(step.Wait) * time.Millisecond)
			search, want := Search{"CATS_SAXO", read(t, step.Underlying), step.Direction}, c.Results[i]
			var got [4]string
			var err error
			if step.What == "find" {
				var one *pyjson.Object
				if one, err = f.Find(t.Context(), search); err == nil {
					got[0] = text(one)
				}
			} else {
				var all *Candidates
				if all, err = f.Candidates(t.Context(), search); err == nil {
					got = [4]string{text(orNull(all.Best)), text(all.Rows), known(all.Known), groupsOf(all.Groups)}
				}
			}
			said := ""
			if err != nil {
				said = saxo.Kind(err) + ": " + err.Error()
			}
			asked := fmt.Sprintf("%s, step %d (%s)", c.Settings, i, step.What)
			if strings.Contains(said, account.Key) {
				t.Errorf("the account's key is said: %s", said)
			}
			want.Error = strings.Replace(want.Error, "'AccountKey': "+pytext.Repr(account.Key)+", ", "", 1) // which Python says
			if said != want.Error {
				return reference.Different(asked, said, want.Error)
			}
			if wanted := [4]string{want.Found, want.Rows, want.Known, want.Groups}; got != wanted {
				return reference.Different(asked, got, wanted)
			}
			if at := time.Since(began).Milliseconds(); at != want.At {
				return reference.Different(asked+": when", at, want.At)
			}
		}
		// What is asked at once is asked in any order.
		for _, asked := range [][]event{client.asked, c.Asked} {
			slices.SortFunc(asked, func(a, b event) int { return cmp.Or(cmp.Compare(a.at, b.at), strings.Compare(a.what, b.what)) })
		}
		if !slices.Equal(client.asked, c.Asked) {
			return reference.Different(c.Settings+": asked", client.asked, c.Asked)
		}
		if !slices.Equal(saw.said, c.Said) {
			return reference.Different(c.Settings+": said", saw.said, c.Said)
		}
		return nil
	}
	reference.Each(t, "searches", func(c question) (err error) {
		synctest.Test(t, func(t *testing.T) { err = relive(t, c) })
		return err
	})
}

// orNull is an object, or a null that JSON writes.
func orNull(o *pyjson.Object) any {
	if o == nil {
		return nil
	}
	return o
}

func known(of Known) string {
	all := []any{}
	for _, id := range slices.Sorted(maps.Keys(of)) {
		one := of[id]
		all = append(all, []any{id, []any{one.Row.Get("Symbol"), one.Name.Index, one.Name.Kind, one.Name.Direction, one.Name.Level, one.Name.Issuer}})
	}
	return text(all)
}

func groupsOf(groups []Group) string {
	all := []any{}
	for _, one := range groups {
		uics := []any{}
		for _, uic := range one.UICs {
			uics = append(uics, uic)
		}
		all = append(all, []any{one.AssetType, uics})
	}
	return text(all)
}

func TestTheTurboChosenAmongThoseFollowedIsPythons(t *testing.T) {
	type question struct {
		Exchange   string            `json:"exchange"`
		Underlying string            `json:"underlying"`
		Direction  turbo.Direction   `json:"direction"`
		Rows       string            `json:"rows"`
		Known      string            `json:"known"`
		Wanted     string            `json:"wanted"`
		Context    string            `json:"context"`
		References map[string]string `json:"references"`
		Found      string            `json:"found"`
		Error      string            `json:"error"`
	}
	reference.Each(t, "choices", func(c question) error {
		wanted := read(t, c.Wanted).([]any)
		f := New(configured(t, pyjson.Obj(
			"trade.config.turbo_preference.price_range", pyjson.Obj("min", wanted[0], "max", wanted[1]),
			"trade.config.turbo_preference.max_spread_percent", wanted[2],
		)), nil, account, slog.New(slog.DiscardHandler))
		var rows []*pyjson.Object
		for _, row := range read(t, c.Rows).([]any) {
			rows = append(rows, row.(*pyjson.Object))
		}
		listed := Known{}
		for _, pair := range read(t, c.Known).([]any) {
			id, _ := pyjson.Whole(pair.([]any)[0])
			listed[id] = Listed{Row: pair.([]any)[1].(*pyjson.Object)}
		}
		by := Subscribed{ContextID: c.Context, References: map[int64]string{}}
		for uic, reference := range c.References {
			number, _ := strconv.ParseInt(uic, 10, 64)
			by.References[number] = reference
		}
		got, said := "", ""
		if one, err := f.Choose(Search{c.Exchange, read(t, c.Underlying), c.Direction}, rows, listed, by); err != nil {
			said = saxo.Kind(err) + ": " + err.Error()
		} else {
			got = text(one)
		}
		asked := c.Rows + " in " + c.Wanted
		if said != c.Error {
			return reference.Different(asked, said, c.Error)
		}
		if got != c.Found {
			return reference.Different(asked, got, c.Found)
		}
		return nil
	})
}

func TestWhoeverNoLongerWaitsIsAnsweredAtOnce(t *testing.T) {
	const listed = `{"Data": [{"AssetType": "MiniFuture", "Description": "NASDAQ 100 Turbo Long 24000 Saxo", "Identifier": 7}]}`
	failing := told{Name: saxo.KindFailed, Text: "no answer"}
	for name, script := range map[string]map[string][]told{
		"while the search is answered":      {"search": {{Body: listed, Takes: 60_000}}},
		"while the quotes are answered":     {"search": {{Body: listed}}, "Quote MiniFuture": {{Body: "{}", Takes: 60_000}}},
		"between two tries at a request":    {"search": {{Body: listed}}, "Quote MiniFuture": {{Name: saxo.KindFailed, Text: "no answer", Takes: 900}, failing, failing}},
		"between two tries at the quotes":   {"search": {{Body: listed}}, "Quote MiniFuture": {{Body: "{}", Takes: 990}, {Body: "{}"}}},
		"while the terms are asked of none": {"search": {{Body: listed}}, "Quote MiniFuture": {{Body: `{"Data": [{"AssetType": "MiniFuture", "Uic": 1}]}`}}, "Terms MiniFuture": {{Body: "{}", Takes: 60_000}}},
	} {
		synctest.Test(t, func(t *testing.T) {
			began := time.Now()
			saw := &diary{began: began}
			f := New(configured(t, nil), &scripted{script: script, began: began, turns: map[string]int{}}, account, slog.New(line{saw, "root"}))
			ctx, leave := context.WithTimeout(t.Context(), time.Second)
			defer leave()
			_, err := f.Candidates(ctx, Search{"CATS_SAXO", "1909050", turbo.Long})
			if !errors.Is(err, context.DeadlineExceeded) || time.Since(began) != time.Second {
				t.Errorf("%s: %v after %s", name, err, time.Since(began))
			}
			for _, one := range saw.said {
				if strings.Contains(one.what, "failed") {
					t.Errorf("%s: said %s", name, one)
				}
			}
		})
	}
}

func TestHowAnInstrumentIsTradedIsAskedOnce(t *testing.T) {
	client := &scripted{turns: map[string]int{}, script: map[string][]told{"details": {
		{Name: saxo.KindFailed, Text: "no answer"}, {Body: `{"Data": [{"SupportedOrderTypes": ["Market"]}]}`}, {Body: "{}"},
	}}}
	f := New(configured(t, nil), client, account, slog.New(slog.DiscardHandler))
	if _, err := f.Details(t.Context(), 101, "MiniFuture"); err == nil {
		t.Error("a failure is kept from whoever asked")
	}
	for range 2 {
		told, err := f.Details(t.Context(), 101, "MiniFuture")
		if err != nil || len(told.List("SupportedOrderTypes")) != 1 {
			t.Errorf("told %v (%v)", told, err)
		}
	}
	for range 2 {
		if told, err := f.Details(t.Context(), 101, "WarrantKnockOut"); err != nil || told.Len() != 0 {
			t.Errorf("another type is another instrument: %v (%v)", told, err)
		}
	}
	if len(client.asked) != 3 {
		t.Errorf("asked %v", client.asked)
	}
}

func TestATurboIsReadAsTheTraderBuysIt(t *testing.T) {
	ask := func(price pynum.Number) saxo.Figure { return saxo.Figure{Number: price, Known: true} }
	whole := Turbo{
		UIC: 101, AssetType: "MiniFuture", Description: "A turbo", Symbol: "T1:xpar", Currency: "EUR", Decimals: 3, Ask: ask(pynum.Real(5.07)),
		AskTime: "14:31:07Z", CostBuy: 2.5, CostSell: int64(3),
	}
	for written, want := range map[string]Turbo{
		`{"selected_instrument": {"uic": 101, "asset_type": "MiniFuture", "description": "A turbo", "symbol": "T1:xpar", "currency": "EUR", "decimals": 3,
			"quote": {"Ask": 5.08, "AskTime": "14:31:07Z"}, "commissions": {"CostBuy": 2.5, "CostSell": 3}, "latest_ask": 5.07, "latest_bid": 5.06}}`: whole,
		// What Saxo leaves out: the ask is then the quote's, a price is taken to the cent.
		`{"selected_instrument": {"uic": 101, "asset_type": "MiniFuture", "latest_ask": null, "quote": {"Ask": 5}}}`: {
			UIC: 101, AssetType: "MiniFuture", Decimals: 2, Ask: ask(pynum.Whole(5))},
		`{"selected_instrument": {"uic": 101, "asset_type": "MiniFuture"}}`: {UIC: 101, AssetType: "MiniFuture", Decimals: 2},
	} {
		if got, err := TurboOf(read(t, written).(*pyjson.Object)); err != nil || got != want {
			t.Errorf("%s: read as %+v (%v), not %+v", written, got, err, want)
		}
	}
	for written, want := range map[string]string{
		`{}`: "KeyError: 'selected_instrument'", `{"selected_instrument": {"asset_type": "MiniFuture"}}`: "KeyError: 'uic'",
		`{"selected_instrument": {"uic": 7}}`: "KeyError: 'asset_type'",
	} {
		if _, err := TurboOf(read(t, written).(*pyjson.Object)); err == nil || saxo.Kind(err)+": "+err.Error() != want {
			t.Errorf("%s: %v, not %s", written, err, want)
		}
	}
}
