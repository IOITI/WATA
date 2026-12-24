package watchlist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/stream"
)

// moment is something that happened, in milliseconds since the manager was made.
type moment struct {
	at   int64
	what string
}

func (m *moment) UnmarshalJSON(written []byte) error {
	return json.Unmarshal(written, &[]any{&m.at, &m.what})
}
func (m moment) String() string { return fmt.Sprintf("%d ms: %s", m.at, m.what) }

// diary keeps what happens, and when.
type diary struct {
	began time.Time
	mu    sync.Mutex
	held  []moment
}

func (d *diary) note(what string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.held = append(d.held, moment{time.Since(d.began).Milliseconds(), what})
}

// line is a handler that writes what is said to a log in a diary, for one logger.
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
	level := r.Level.String()
	if r.Level == slog.LevelWarn {
		level = "WARNING"
	}
	l.note(level + " " + l.name + " " + r.Message)
	return nil
}

// failure is how something asked of Saxo failed.
type failure struct {
	Name string `json:"kind"`
	Text string `json:"text"`
}

func (f failure) Kind() string  { return f.Name }
func (f failure) Error() string { return f.Text }

func (f failure) orNil() error {
	if f.Name == "" {
		return nil
	}
	return f
}

func wait(ctx context.Context, ms int64) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Duration(ms) * time.Millisecond):
		return nil
	}
}

// search is what one finds, or how it fails.
type search struct {
	failure

	Takes  int64                `json:"takes"`
	Best   string               `json:"best"`
	Rows   string               `json:"rows"`
	Known  string               `json:"known"`
	Groups [][2]json.RawMessage `json:"groups"`
}

// scripted finds turbos by a script, what each search finds in turn, and chooses as a finder does.
type scripted struct {
	*finder.Finder

	t      *testing.T
	script map[string][]search

	mu   sync.Mutex
	used map[string]int
}

func (s *scripted) Candidates(ctx context.Context, asked finder.Search) (*finder.Candidates, error) {
	what := pytext.Str(asked.Underlying) + " " + string(asked.Direction)
	s.mu.Lock()
	turns := s.script[what]
	one := turns[s.used[what]%len(turns)]
	s.used[what]++
	s.mu.Unlock()
	if asked.Exchange != "CATS_SAXO" {
		s.t.Errorf("searched in %s", asked.Exchange)
	}
	if err := wait(ctx, one.Takes); err != nil {
		return nil, err
	}
	if err := one.orNil(); err != nil {
		return nil, err
	}
	found := &finder.Candidates{Rows: rowsOf(s.t, one.Rows), Known: finder.Known{}}
	found.Best, _ = read(s.t, one.Best).(*pyjson.Object)
	for _, pair := range read(s.t, one.Known).([]any) {
		id, _ := pyjson.Whole(pair.([]any)[0])
		found.Known[id] = finder.Listed{Row: pair.([]any)[1].(*pyjson.Object)}
	}
	for _, group := range one.Groups {
		of := finder.Group{}
		if err := errors.Join(json.Unmarshal(group[0], &of.AssetType), json.Unmarshal(group[1], &of.UICs)); err != nil {
			s.t.Error(err)
		}
		found.Groups = append(found.Groups, of)
	}
	return found, nil
}

// told is what Saxo's stream tells of a subscription, and what the manager says of it.
type told struct {
	At        int64  `json:"at"`
	Reference string `json:"reference"`
	Context   string `json:"context"`
	Rows      string `json:"rows"`
	Error     string `json:"error"`
}

// live is Saxo's stream, by a script.
type live struct {
	diary

	t       *testing.T
	manager *manager
	script  []struct {
		failure

		Takes int64 `json:"takes"`
		Tells int   `json:"tells"`
	}
	tells  []told
	ended  chan struct{}
	active int
	wanted int
	gone   []string // the subscriptions that ended, which Python's plays do not show
}

func (l *live) Follows(reference string) bool { return !slices.Contains(l.gone, reference) }

func (l *live) Run(ctx context.Context) {
	l.note("run")
	<-l.ended
	time.Sleep(40 * time.Millisecond)
	l.note("ended")
}

func (l *live) Stop(ctx context.Context) {
	if ctx.Err() != nil {
		l.t.Error("Saxo cannot be told of the stop")
	}
	l.note("stop")
	close(l.ended)
}

func (l *live) Subscriptions() (active, wanted int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.active, l.wanted
}

func (l *live) Follow(ctx context.Context, wanted []stream.Subscription) error {
	all := []any{}
	for _, one := range wanted {
		all = append(all, []any{one.Reference, one.AssetType, one.UICs, one.FieldGroups})
	}
	l.note("follow " + text(all))
	one := l.script[0]
	l.script = l.script[1:]
	l.mu.Lock()
	l.wanted = len(wanted)
	l.mu.Unlock()
	if err := wait(ctx, one.Takes); err != nil {
		return err
	}
	for _, of := range wanted[:min(one.Tells, len(wanted))] {
		l.tell(of.Reference)
	}
	l.mu.Lock()
	l.active = min(one.Tells, len(wanted))
	l.mu.Unlock()
	return one.orNil()
}

// tell tells what Saxo tells next, of this subscription; of any, "", when it does so now.
func (l *live) tell(reference string) {
	at := time.Since(l.began).Milliseconds()
	l.mu.Lock()
	if len(l.tells) == 0 || reference == "" && l.tells[0].At != at {
		l.mu.Unlock()
		return
	}
	one := l.tells[0]
	l.tells = l.tells[1:]
	l.mu.Unlock()
	if at != one.At || reference != "" && reference != one.Reference {
		l.t.Errorf("%s is told at %d ms, not %s at %d ms", reference, at, one.Reference, one.At)
	}
	said := ""
	if err := l.manager.takePrices(l.t.Context(), stream.Prices{
		Of: stream.Subscription{Reference: one.Reference}, ContextID: one.Context, Rows: rowsOf(l.t, one.Rows),
	}); err != nil {
		said = saxo.Kind(err) + ": " + err.Error()
	}
	if said != one.Error {
		l.t.Errorf("told of %s, the manager says %q, not %q", one.Reference, said, one.Error)
	}
}

func text(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func read(t *testing.T, written string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(written)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func rowsOf(t *testing.T, written string) []*pyjson.Object {
	t.Helper()
	rows := []*pyjson.Object{}
	for _, row := range read(t, written).([]any) {
		rows = append(rows, row.(*pyjson.Object))
	}
	return rows
}

// configured is a configuration with these values, by their paths.
func configured(t *testing.T, settings *pyjson.Object) *config.Config {
	t.Helper()
	c, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("trade.config.turbo_preference.exchange_id", "CATS_SAXO")
	for path, value := range settings.All() {
		c.Lay(path, value)
	}
	return c
}

func TestTheTurbosAreKeptReadyAsPythonKeepsThem(t *testing.T) {
	type question struct {
		Settings string              `json:"settings"`
		Script   map[string][]search `json:"script"`
		Follows  []struct {
			failure

			Takes int64 `json:"takes"`
			Tells int   `json:"tells"`
		} `json:"follows"`
		Lasts   int64    `json:"lasts"`
		Began   int64    `json:"began"`
		Stopped int64    `json:"stopped"`
		Told    []told   `json:"told"`
		Done    []moment `json:"done"`
		Said    []moment `json:"said"`
		Events  []struct {
			At    int64  `json:"at"`
			State string `json:"state"`
			Asked []struct {
				Index      string    `json:"index"`
				Underlying string    `json:"underlying"`
				Way        direction `json:"way"`
			} `json:"asked"`
			Ready []string `json:"ready"`
		} `json:"events"`
	}
	relive := func(t *testing.T, c question) error {
		began := time.Now()
		saw := &diary{began: began}
		settings := configured(t, read(t, c.Settings).(*pyjson.Object))
		found := &scripted{finder.New(settings, nil, saxo.Account{}, slog.New(slog.DiscardHandler)), t, c.Script, sync.Mutex{}, map[string]int{}}
		m := newManager(settings, found, slog.New(line{saw, "root"}))
		followed := &live{diary: diary{began: began}, t: t, manager: m, script: c.Follows, tells: c.Told, ended: make(chan struct{})}
		m.stream = followed
		var different error
		var happening sync.WaitGroup
		happening.Go(func() {
			for _, event := range c.Events {
				time.Sleep(time.Duration(event.At)*time.Millisecond - time.Since(began))
				followed.tell("")
				if _, state := m.state(); text(state) != event.State {
					different = reference.Different(fmt.Sprintf("the state at %d ms", event.At), text(state), event.State)
					return
				}
				for i, one := range event.Asked {
					if got := text(orNull(m.ready(one.Index, one.Underlying, one.Way))); got != event.Ready[i] {
						different = reference.Different(fmt.Sprintf("%+v at %d ms", one, event.At), got, event.Ready[i])
						return
					}
				}
			}
		})
		err := m.run(t.Context(), func() error {
			if at := time.Since(began).Milliseconds(); at != c.Began {
				return reference.Different("began", at, c.Began)
			}
			return wait(t.Context(), c.Lasts-c.Began)
		})
		happening.Wait()
		if at := time.Since(began).Milliseconds(); err == nil && at != c.Stopped {
			err = reference.Different("stopped", at, c.Stopped)
		}
		if err == nil {
			err = different
		}
		if err == nil && len(followed.tells) > 0 {
			err = fmt.Errorf("%d are not told", len(followed.tells))
		}
		if err == nil && !slices.Equal(followed.held, c.Done) {
			err = reference.Different("done", followed.held, c.Done)
		}
		if err == nil && !slices.Equal(saw.held, c.Said) {
			err = reference.Different("said", saw.held, c.Said)
		}
		return err
	}
	reference.Each(t, "lives", func(c question) (err error) {
		synctest.Test(t, func(t *testing.T) { err = relive(t, c) })
		return err
	})
}

func orNull(o *pyjson.Object) any {
	if o == nil {
		return nil
	}
	return o
}

func TestWhoeverAsksIsAnswered(t *testing.T) {
	m := newManager(configured(t, pyjson.Obj("trade.rules", []any{
		pyjson.Obj("rule_type", "allowed_indices", "rule_config", pyjson.Obj("indice_ids", pyjson.Obj("us100", "1909050"))),
	})), nil, slog.New(slog.DiscardHandler))
	m.stream = &live{}
	answers := m.handler(slog.New(slog.DiscardHandler))
	ask := func(address string) (int, string) {
		w := httptest.NewRecorder()
		answers.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, address, nil))
		body, _ := io.ReadAll(w.Body)
		return w.Code, string(body)
	}
	if status, said := ask("/healthz"); status != http.StatusServiceUnavailable || !strings.HasPrefix(said, `{"service":"watchlist_manager","ready":false,`) {
		t.Errorf("before a search: %d %s", status, said)
	}
	for address, want := range map[string]string{
		"/watchlist/best?direction=long":                          `400 {"detail":"Either 'indice' or 'underlying_uic' must be provided"}`,
		"/watchlist/best?direction=long&indice=&underlying_uic=":  `400 {"detail":"Either 'indice' or 'underlying_uic' must be provided"}`,
		"/watchlist/best?direction=long&indice=us100":             `404 {"detail":"No cached turbo available for the requested key"}`,
		"/watchlist/best?direction=long&underlying_uic=1909050":   `404 {"detail":"No cached turbo available for the requested key"}`,
		"/watchlist/best?direction=long&underlying_uic=no%20such": `404 {"detail":"No cached turbo available for the requested key"}`,
	} {
		if status, said := ask(address); fmt.Sprintf("%d %s", status, said) != want {
			t.Errorf("%s: %d %s, not %s", address, status, said, want)
		}
	}
	for _, address := range []string{"/watchlist/best?indice=us100", "/watchlist/best?indice=us100&direction=LONG", "/watchlist/best?indice=us100&direction=longer"} {
		if status, _ := ask(address); status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", address, status)
		}
	}
}
