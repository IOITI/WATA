package prices

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/stream"
)

// told is an answer of Saxo's, or how there was none.
type told struct {
	Body  string `json:"body"`
	Name  string `json:"kind"`
	Text  string `json:"text"`
	Takes int64  `json:"takes"`
}

func (a told) Kind() string  { return a.Name }
func (a told) Error() string { return a.Text }

// moment is something asked, in milliseconds since the first question.
type moment struct {
	at   int64
	what string
}

func (m *moment) UnmarshalJSON(written []byte) error {
	return json.Unmarshal(written, &[]any{&m.at, &m.what})
}
func (m moment) String() string { return fmt.Sprintf("%d ms: %s", m.at, m.what) }

func wait(ctx context.Context, ms int64) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Duration(ms) * time.Millisecond):
		return ctx.Err()
	}
}

var random = regexp.MustCompile("probe-[0-9a-f]{12}")

// hidden is a text without the name a stream has at random.
func hidden(text string) string { return random.ReplaceAllString(text, "probe-1") }

// scripted is a Saxo that answers by a script: the last answer to a question again once they were all given.
type scripted struct {
	t      *testing.T
	script map[string][]told
	began  time.Time

	mu    sync.Mutex
	turns map[string]int
	asked []moment
}

func (s *scripted) now() int64 { return time.Since(s.began).Milliseconds() }

func (s *scripted) note(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, moment{s.now(), hidden(what)})
}

func (s *scripted) answer(ctx context.Context, name string, about any) (*pyjson.Object, error) {
	s.note(name + " " + jsonOf(about))
	s.mu.Lock()
	turn := min(s.turns[name], len(s.script[name])-1)
	s.turns[name]++
	s.mu.Unlock()
	one := s.script[name][turn]
	if err := wait(ctx, one.Takes); err != nil {
		return nil, err
	}
	if one.Name != "" {
		return nil, one
	}
	return objectOf(s.t, one.Body), nil
}

func (s *scripted) rows(ctx context.Context, name string, query *pyjson.Object) ([]*pyjson.Object, error) {
	answered, err := s.answer(ctx, name, query)
	return answered.Objects("Data"), err
}

func (s *scripted) Instruments(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	return s.rows(ctx, "search", query)
}

func (s *scripted) InstrumentsDetails(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	return s.rows(ctx, "details", query)
}

func (s *scripted) InfoPrices(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	return s.rows(ctx, "quotes", query)
}

func TestAnInstrumentIsAskedAboutAsPythonAsks(t *testing.T) {
	type question struct {
		UIC        *int              `json:"uic"`
		Keywords   string            `json:"keywords"`
		AssetTypes string            `json:"asset_types"`
		Label      string            `json:"label"`
		Script     map[string][]told `json:"script"`
		Asked      []string          `json:"asked"`
		Said       string            `json:"said"`
		Fails      string            `json:"fails"`
	}
	reference.Each(t, "instruments", func(c question) error {
		saxo := &scripted{t: t, script: c.Script, turns: map[string]int{}, began: time.Now()}
		answers, err := (&sought{uic: c.UIC, keywords: c.Keywords, assetTypes: c.AssetTypes}).answers(t.Context(), saxo, account)
		var asked []string
		for _, one := range saxo.asked {
			asked = append(asked, one.what)
		}
		if err := same(c.Script, strings.Join(asked, "\n"), strings.Join(c.Asked, "\n")); err != nil {
			return err
		}
		if err != nil {
			return same(c.Script, err.Error(), c.Fails)
		}
		return same(c.Script, said(answers, c.Label), c.Said)
	})
}

const account = "AbC|dE=="

// asking is a run of Tradable, as Python lived it.
type asking struct {
	Plot  string `json:"plot"`
	Asked struct {
		UICs    []int            `json:"uics"`
		Minutes reference.Float  `json:"minutes"`
		Refresh int              `json:"refresh"`
		Amount  *reference.Float `json:"amount"`
	} `json:"asked"`
	Environment string            `json:"environment"`
	Refresh     int               `json:"refresh"`
	Indices     string            `json:"indices"`
	Searches    map[string]told   `json:"searches"`
	Script      map[string][]told `json:"script"`
	Trips       []struct {
		told

		Status  int    `json:"status"`
		Version string `json:"version"`
	} `json:"trips"`
	Tokens    [][4]any `json:"tokens"`
	Authorise []struct {
		told

		Status int `json:"status"`
	} `json:"authorise"`
	Frames      [][3]any `json:"frames"`
	Ending      []any    `json:"ending"`
	Stops       int64    `json:"stops"`
	Unreachable bool     `json:"unreachable"`
	Diary       []moment `json:"diary"`
	Said        string   `json:"said"`
	Fails       string   `json:"fails"`
	Found       string   `json:"found"`
	Quotes      int      `json:"quotes"`
	Each        string   `json:"each"`
}

// around is the Saxo of a run, its stream and the trader's search.
type around struct {
	scripted

	run     *asking
	indices *pyjson.Object

	authorised int
	opened     time.Time
	next       int
}

func (a *around) Session(ctx context.Context) (saxo.Session, error) {
	answered, err := a.answer(ctx, "session", pyjson.Obj())
	return saxo.Session{TradeLevel: answered.Text("TradeLevel"), DataLevel: answered.Text("DataLevel")}, err
}

func (a *around) Trips(ctx context.Context, n int) (trips []saxo.Trip, err error) {
	for _, one := range a.run.Trips[:n] {
		a.note("trip")
		if err := wait(ctx, one.Takes); err != nil {
			return trips, err
		}
		if one.Name != "" {
			return trips, &ask.Unanswered{Kind: one.Name, Words: one.Text}
		}
		trips = append(trips, saxo.Trip{Took: time.Duration(one.Takes) * time.Millisecond, Version: one.Version, Status: one.Status})
	}
	return trips, nil
}

func (a *around) Token(context.Context) (string, bool, error) {
	last := a.run.Tokens[0]
	for _, one := range a.run.Tokens {
		if int64(one[0].(float64)) <= a.now() {
			last = one
		}
	}
	if last[2] != "" {
		return "", false, told{Name: last[2].(string), Text: last[3].(string)}
	}
	return last[1].(string), false, nil
}

func (a *around) Authorise(_ context.Context, _, token string) error {
	one := a.run.Authorise[min(a.authorised, len(a.run.Authorise)-1)]
	a.authorised++
	a.note("authorises " + token)
	switch {
	case one.Name != "":
		return &ask.Unanswered{Kind: one.Name, Words: one.Text}
	case one.Status != 202:
		return saxo.Refused(one.Status, "", "")
	}
	return nil
}

func (a *around) Subscribe(ctx context.Context, feed saxo.Feed, asked *pyjson.Object) (*pyjson.Object, error) {
	if feed == saxo.PriceFeed {
		return a.answer(ctx, "tradable", asked)
	}
	return a.answer(ctx, "info", asked)
}

func (a *around) Unsubscribe(ctx context.Context, feed saxo.Feed, contextID, reference string) error {
	name := "infoprices"
	if feed == saxo.PriceFeed {
		name = "prices"
	}
	_, err := a.answer(ctx, "leaves", "openapi/trade/v1/"+name+"/subscriptions/"+contextID+"/"+reference)
	return err
}

func (a *around) InBand(bid float64) bool { return 4 <= bid && bid <= 15 }

func (a *around) Candidates(ctx context.Context, s finder.Search) (*finder.Candidates, error) {
	for index, underlying := range a.indices.All() {
		if jsonOf(underlying) != jsonOf(s.Underlying) {
			continue
		}
		way := index + " " + string(s.Direction)
		a.note("searches " + s.Exchange + " " + way)
		one := a.run.Searches[way]
		if err := wait(ctx, one.Takes); err != nil {
			return nil, err
		}
		if one.Name != "" {
			return nil, one
		}
		return &finder.Candidates{Rows: objectOf(a.t, `{"Data": `+one.Body+`}`).Objects("Data")}, nil
	}
	return nil, fmt.Errorf("a search for %v", s.Underlying)
}

func (a *around) Close() *stream.Closed {
	a.note("closes")
	return nil
}

func (a *around) Next(ctx context.Context) (stream.Frame, error) {
	at, ending := int64(3_600_000), a.run.Ending
	if len(ending) > 0 {
		at = int64(ending[0].(float64))
	}
	since := func(at int64) int64 { return max(at-time.Since(a.opened).Milliseconds(), 0) }
	if a.next < len(a.run.Frames) {
		one := a.run.Frames[a.next]
		if when := int64(one[0].(float64)); when <= at {
			if err := wait(ctx, since(when)); err != nil {
				return stream.Frame{}, err
			}
			a.next++
			data, err := hex.DecodeString(one[2].(string))
			return stream.Frame{Data: data, Text: one[1].(bool)}, err
		}
	}
	if err := wait(ctx, since(at)); err != nil {
		return stream.Frame{}, err
	}
	return stream.Frame{}, &stream.Closed{Code: int(ending[1].(float64)), Reason: ending[2].(string)}
}

func TestARunEndsWithItsContextAndWithAQuestionOfNoOne(t *testing.T) {
	over, stop := context.WithCancel(t.Context())
	stop()
	refusal := &saxo.Refusal{Status: 400}
	if !ends(over, refusal) || !ends(t.Context(), fmt.Errorf("asked: %w", &notAllowed{})) {
		t.Error("the run goes on")
	}
	if ends(t.Context(), refusal) {
		t.Error("the run ends of a refusal")
	}
}

func TestTheTurbosAreAskedAboutAsPythonAsks(t *testing.T) {
	reference.Each(t, "runs", func(run asking) (differs error) {
		synctest.Test(t, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			a := &around{scripted: scripted{t: t, script: run.Script, turns: map[string]int{}, began: time.Now()}, run: &run, indices: objectOf(t, run.Indices)}
			if run.Stops > 0 {
				time.AfterFunc(time.Duration(run.Stops)*time.Millisecond, stop)
			}
			p := &probe{
				environment: run.Environment, saxo: a, search: a, account: account, exchange: "CATS_SAXO", indices: a.indices, infoRefresh: run.Refresh,
				connect: func(context.Context, string, string) (connection, error) {
					a.note("connects")
					if run.Unreachable {
						return nil, told{Name: "OSError", Text: "no way to the stream"}
					}
					a.opened = time.Now()
					return a, nil
				},
			}
			found, err := p.ask(ctx, &comparison{
				uics: run.Asked.UICs, minutes: float64(run.Asked.Minutes), refresh: run.Asked.Refresh, amount: (*float64)(run.Asked.Amount),
			})
			differs = run.lived(a, found, err)
		})
		return differs
	})
}

// lived compares a run with Python's.
func (run *asking) lived(a *around, found *answers, err error) error {
	for i := range max(len(a.asked), len(run.Diary)) {
		got, want := "nothing", "nothing"
		if i < len(a.asked) {
			got = a.asked[i].String()
		}
		if i < len(run.Diary) {
			want = run.Diary[i].String()
		}
		if err := same(fmt.Sprintf("%s, question %d", run.Plot, i), got, want); err != nil {
			return err
		}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return same(run.Plot, "stopped", run.Fails)
		}
		return same(run.Plot, err.Error(), run.Fails)
	}
	if run.Fails != "" {
		return reference.Different(run.Plot, "nothing wrong", run.Fails)
	}
	found.began = time.Date(2026, 11, 18, 14, 30, 0, 0, time.UTC)
	var written bytes.Buffer
	to := bufio.NewWriter(&written)
	if err := errors.Join(found.write(to), to.Flush()); err != nil {
		return err
	}
	first, rest, _ := strings.Cut(strings.TrimSuffix(written.String(), "\n"), "\n")
	if err := same(run.Plot, hidden(first), run.Found); err != nil {
		return err
	}
	each := ""
	if rest != "" {
		sum := sha256.Sum256([]byte(rest))
		each = hex.EncodeToString(sum[:])[:16]
	}
	if err := same(run.Plot+", its quotes: "+rest, fmt.Sprint(len(found.quotes), " ", each), fmt.Sprint(run.Quotes, " ", run.Each)); err != nil {
		return err
	}
	if len(found.quotes) > 0 {
		found.writtenTo = "run.jsonl.gz"
	}
	return same(run.Plot, hidden(found.report()), run.Said)
}
