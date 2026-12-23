package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/telegram"
)

// database is what a command finds, by the name of each question: its rows, each its columns in their order.
type database struct {
	t       *testing.T
	rows    map[string][][]json.RawMessage
	asked   map[string][]any
	failing error
	closed  bool
}

func rowsOf[T any](d *database, name string, arguments ...any) []T {
	if arguments == nil {
		arguments = []any{}
	}
	d.asked[name] = arguments
	found := make([]T, len(d.rows[name]))
	for i, row := range d.rows[name] {
		into := reflect.ValueOf(&found[i]).Elem()
		if into.NumField() != len(row) {
			d.t.Fatalf("%s: %d columns for %T", name, len(row), found[i])
		}
		for column, written := range row {
			var err error
			switch field := into.Field(column).Addr().Interface().(type) {
			case **float64:
				err = json.Unmarshal(written, (**reference.Float)(reflect.ValueOf(field).UnsafePointer()))
			case *float64:
				err = json.Unmarshal(written, (*reference.Float)(field))
			default:
				err = json.Unmarshal(written, field)
			}
			if err != nil {
				d.t.Fatalf("%s, column %d: %v", name, column, err)
			}
		}
	}
	return found
}

func rowOf[T any](d *database, name string, arguments ...any) *T {
	for _, one := range rowsOf[T](d, name, arguments...) {
		return &one
	}
	return nil
}

func (d *database) Services() []postgres.SeenService {
	return rowsOf[postgres.SeenService](d, "services")
}

func (d *database) Pause() (pause postgres.SeenPause) {
	type state struct {
		Key string
		At  *time.Time
	}
	for _, one := range rowsOf[state](d, "pause") {
		switch one.Key {
		case "entries_paused_since":
			pause.Since = one.At
		case "entries_paused_by_account_guard":
			pause.AccountGuard = one.At
		case "entries_paused_by_edge_guard":
			pause.EdgeGuard = one.At
		}
	}
	delete(d.asked, "pause")
	return pause
}

func (d *database) SaxoLogin(environment string) *postgres.SeenLogin {
	return rowOf[postgres.SeenLogin](d, "login", environment)
}
func (d *database) CapitalFeed() *postgres.SeenState { return rowOf[postgres.SeenState](d, "feed") }
func (d *database) Engine() *postgres.SeenState      { return rowOf[postgres.SeenState](d, "engine") }
func (d *database) Recording() *postgres.SeenRecording {
	return rowOf[postgres.SeenRecording](d, "recorder")
}
func (d *database) OpenPositions() []postgres.SeenPosition {
	return rowsOf[postgres.SeenPosition](d, "positions")
}

func (d *database) Worst(ids []string) map[string]float64 {
	type worst struct {
		ID      string
		Percent float64
	}
	found := map[string]float64{}
	for _, one := range rowsOf[worst](d, "worst", ids) {
		found[one.ID] = one.Percent
	}
	return found
}

func (d *database) ClosedBetween(from, until time.Time) []postgres.SeenTrade {
	return rowsOf[postgres.SeenTrade](d, "closed", from.UTC(), until.UTC())
}

func (d *database) OpenedBetween(from, until time.Time) int {
	return rowOf[struct{ Opened int }](d, "opened", from.UTC(), until.UTC()).Opened
}

func (d *database) LastSignals(count int) []postgres.SeenSignal {
	return rowsOf[postgres.SeenSignal](d, "signals", count)
}
func (d *database) Err() error { return d.failing }
func (d *database) Close()     { d.closed = true }

// configured is the tests' configuration, with what a question lays over it.
func configured(t *testing.T, settings json.RawMessage) *config.Config {
	t.Helper()
	c, err := config.Load("../../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	changes, err := pyjson.Unmarshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	for path, value := range changes.(*pyjson.Object).All() {
		c.Lay(path, value)
	}
	return c
}

func redact(text string) string {
	var secrets logging.Secrets
	return secrets.Redact(text)
}

func TestTheAnswersArePythons(t *testing.T) {
	type question struct {
		Command  string
		Now      time.Time
		Settings json.RawMessage
		Rows     map[string][][]json.RawMessage
		Asked    map[string][]json.RawMessage
		Said     string
	}
	reference.Each(t, "commands", func(q question) (different error) {
		found := &database{t: t, rows: q.Rows, asked: map[string][]any{}}
		commands, err := New(configured(t, q.Settings), func(context.Context) (Glance, error) { return found, nil }, redact)
		if err != nil {
			return err
		}
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(time.Until(q.Now))
			if said := commands.Answer(t.Context(), q.Command); said != q.Said {
				different = reference.Different(q.Command, said, q.Said)
			}
		})
		if different != nil {
			return different
		}
		if found.closed != (len(q.Rows) > 0) {
			return fmt.Errorf("%s: the connection closed: %v", q.Command, found.closed)
		}
		if q.Command != "/positions" {
			delete(q.Asked, "worst") // Python reads them for /status and /day too, and says nothing of them
		}
		if len(found.asked) != len(q.Asked) {
			return reference.Different("what "+q.Command+" asks", found.asked, q.Asked)
		}
		for name, arguments := range q.Asked {
			got := found.asked[name]
			if len(got) != len(arguments) {
				return reference.Different("what "+q.Command+" asks of "+name, got, arguments)
			}
			for i, written := range arguments {
				want := reflect.New(reflect.TypeOf(got[i]))
				if err := json.Unmarshal(written, want.Interface()); err != nil {
					return err
				}
				if moment, is := want.Elem().Interface().(time.Time); is && moment.Equal(got[i].(time.Time)) {
					continue
				}
				if !reflect.DeepEqual(want.Elem().Interface(), got[i]) {
					return reference.Different("what "+q.Command+" asks of "+name, got[i], string(written))
				}
			}
		}
		return nil
	})
}

func TestTheTextsArePythons(t *testing.T) {
	type question struct {
		Text    string
		Command *string
		Longest int
		Cleaned string
	}
	commands := &Commands{redact: redact}
	reference.Each(t, "texts", func(q question) error {
		if q.Command != nil {
			if command := commandOf(q.Text); command != *q.Command {
				return reference.Different("the command of "+q.Text, command, *q.Command)
			}
			return nil
		}
		if cleaned := commands.cleaned(q.Text, q.Longest); cleaned != q.Cleaned {
			return reference.Different(fmt.Sprintf("%q in %d", q.Text, q.Longest), cleaned, q.Cleaned)
		}
		return nil
	})
}

func TestTheMomentsAreSaidAsPythonDoes(t *testing.T) {
	type question struct {
		Zone           string
		Now            time.Time
		Moment         *time.Time
		At             string
		ToTheSecond    string `json:"to_the_second"`
		Ago            string
		Released, From reference.Float
		Beside         string
		Start, End     time.Time
	}
	reference.Each(t, "clock", func(q question) error {
		now := clock{q.Now.In(pytime.MustZone(q.Zone)), q.Zone}
		got := [4]string{now.say(q.Moment), now.with("15:04:05", q.Moment), now.ago(q.Moment), now.beside(float64(q.From), float64(q.Released))}
		if want := [4]string{q.At, q.ToTheSecond, q.Ago, q.Beside}; got != want {
			return reference.Different(fmt.Sprintf("%v at %v in %s", q.Moment, q.Now, q.Zone), got, want)
		}
		if start, end := now.today(); !start.Equal(q.Start) || !end.Equal(q.End) {
			return reference.Different(fmt.Sprintf("the day of %v in %s", q.Now, q.Zone), []time.Time{start, end}, []time.Time{q.Start, q.End})
		}
		return nil
	})
}

// A script is what Telegram answers, in turn: how long after, its status (0 when it cannot be reached), and its text.
type script struct {
	After  reference.Float
	Status int
	Text   string
}

func (s *script) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &[]any{&s.After, &s.Status, &s.Text})
}

// lines hands each line of a log to a function: its level and its first line.
type lines func(level slog.Level, line string)

func (l lines) Enabled(context.Context, slog.Level) bool { return true }
func (l lines) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l lines) WithGroup(string) slog.Handler            { return l }
func (l lines) Handle(_ context.Context, r slog.Record) error {
	first, _, _ := strings.Cut(r.Message, "\n")
	l(r.Level, first)
	return nil
}

func TestTheUpdatesAreReadAndAnsweredAsPythonDoes(t *testing.T) {
	type question struct {
		Start  reference.Float
		Script []script
		Events [][]json.RawMessage
	}
	reference.Each(t, "polled", func(q question) (different error) {
		var events []string
		synctest.Test(t, func(t *testing.T) {
			start := time.UnixMicro(int64(float64(q.Start) * 1e6))
			time.Sleep(time.Until(start))
			happened := func(what ...any) {
				at := reference.Float(time.Since(start).Seconds())
				events = append(events, fmt.Sprintln(append([]any{at}, what...)...))
			}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			poller := Poller{
				Chat: "4242",
				Log:  slog.New(lines(func(level slog.Level, line string) { happened(level.String(), line) })),
				Ask: func(_ context.Context, method string, arguments *pyjson.Object, within time.Duration) (telegram.Answer, error) {
					if text, _ := arguments.Get("text").(string); pytext.Len(text) > 200 {
						arguments.Set("text", fmt.Sprintf("%d characters: %s to %s", pytext.Len(text), pytext.Head(text, 1), pytext.Tail(text, 1)))
					}
					happened(method, string(pyjson.MustMarshal(arguments, pyjson.Style{})), reference.Float(within.Seconds()))
					if len(q.Script) == 0 {
						stop()
						return telegram.Answer{}, ctx.Err()
					}
					one := q.Script[0]
					q.Script = q.Script[1:]
					time.Sleep(time.Duration(float64(one.After) * float64(time.Second)))
					if one.Status == 0 {
						return telegram.Answer{}, &telegram.Unreachable{Requests: "ConnectionError"}
					}
					answer := telegram.Answer{Status: one.Status}
					if body, err := pyjson.UnmarshalString(one.Text); err == nil {
						answer.Body, _ = body.(*pyjson.Object)
					}
					return answer, nil
				},
				Answer: func(_ context.Context, command string) string {
					switch {
					case command == "/a":
						panic("ValueError")
					case command == "/day":
						return strings.Repeat("é", 4000)
					case pytext.Len(command) > 50:
						return strings.Repeat("x", 4001)
					}
					return "answer to " + command
				},
			}
			poller.Run(ctx)
		})
		for i, event := range q.Events {
			var at, within reference.Float
			var kind, text string
			var arguments json.RawMessage
			want := ""
			if err := json.Unmarshal(event[1], &kind); err != nil {
				return err
			}
			if err := json.Unmarshal(event[0], &at); err != nil {
				return err
			}
			if len(event) == 4 {
				arguments = event[2]
				if err := json.Unmarshal(event[3], &within); err != nil {
					return err
				}
				value, err := pyjson.Unmarshal(arguments)
				if err != nil {
					return err
				}
				want = fmt.Sprintln(at, kind, string(pyjson.MustMarshal(value, pyjson.Style{})), within)
			} else {
				if err := json.Unmarshal(event[2], &text); err != nil {
					return err
				}
				want = fmt.Sprintln(at, strings.TrimSuffix(kind, "ING"), text)
			}
			if i >= len(events) || events[i] != want {
				return reference.Different(fmt.Sprintf("what happens, %d of %d", i+1, len(q.Events)), slices.Concat(events[i:min(i+1, len(events))]), want)
			}
		}
		if len(events) != len(q.Events) {
			return reference.Different("how much happens", len(events), len(q.Events))
		}
		return nil
	})
}

// What the package may import of WATA's own: what computes, what reads, what says things. Nothing that puts a message in a
// queue, and of the database its reading alone (the interface Glance).
func TestThePackageKnowsNothingThatWritesPublishesOrTrades(t *testing.T) {
	const module = "github.com/IOITI/wata/internal/"
	allowed := []string{"config", "market", "postgres", "program", "pyjson", "pynum", "pytext", "pytime", "rules", "telegram"}
	output, err := exec.Command("go", "list", "-f", `{{join .Imports "\n"}}`, ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, imported := range strings.Fields(string(output)) {
		if name, ours := strings.CutPrefix(imported, module); ours && !slices.Contains(allowed, name) {
			t.Errorf("it imports internal/%s", name)
		}
		if slices.Contains([]string{"os", "os/exec", "net", "net/http", "database/sql"}, imported) {
			t.Errorf("it imports %s", imported)
		}
	}
	for method := range reflect.TypeFor[*postgres.Glance]().Methods() {
		if _, known := reflect.TypeFor[Glance]().MethodByName(method.Name); !known {
			t.Errorf("a command cannot ask %s, and a Glance can", method.Name)
		}
	}
}

func TestADatabaseThatCannotBeReadIsSaidWithoutDetails(t *testing.T) {
	c := configured(t, json.RawMessage("{}"))
	const secret = "made-up-password"
	for name, one := range map[string]struct {
		look func(context.Context) (Glance, error)
		said string
	}{
		"it cannot be reached": {func(context.Context) (Glance, error) {
			return nil, fmt.Errorf("postgresql://wata:%s@nowhere: %w", secret, context.DeadlineExceeded)
		}, "TimeoutError"},
		"it refuses": {func(context.Context) (Glance, error) {
			return nil, errors.New("password authentication failed for user " + secret)
		}, "PostgresError"},
		"a question fails": {func(context.Context) (Glance, error) {
			return &database{t: t, asked: map[string][]any{}, failing: context.DeadlineExceeded}, nil
		}, "TimeoutError"},
		"it never answers": {func(ctx context.Context) (Glance, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}, "TimeoutError"},
	} {
		synctest.Test(t, func(t *testing.T) {
			commands, err := New(c, one.look, redact)
			if err != nil {
				t.Fatal(err)
			}
			asked := time.Now()
			if said := commands.Answer(t.Context(), "/signals"); said != "Could not read WATA's database ("+one.said+"): nothing was answered." {
				t.Errorf("%s: %s", name, said)
			}
			if took := time.Since(asked); took != 0 && took != 15*time.Second || name == "it never answers" && took == 0 {
				t.Errorf("%s: said after %s", name, took)
			}
		})
	}
}

func TestSettingsThatCannotBeReadMakeNoCommands(t *testing.T) {
	for _, settings := range []string{
		`{"trade.config.general.timezone": "Mars/Olympus"}`,
		`{"trade.rules": [{"rule_type": "macro_news", "rule_config": {"minutes_before": -1}}]}`,
	} {
		if _, err := New(configured(t, json.RawMessage(settings)), nil, nil); err == nil {
			t.Errorf("made of %s", settings)
		}
	}
}

// Whatever it is doing when the service is stopped, it leaves at once and says nothing of it.
func TestThePollerLeavesOnceItIsStopped(t *testing.T) {
	const update = `{"ok": true, "result": [{"update_id": 1, "message": {"chat": {"id": 4242}, "text": "/status"}}, {"update_id": 2, "message": {"chat": {"id": 4242}, "text": "/day"}}]}`
	body, err := pyjson.UnmarshalString(update)
	if err != nil {
		t.Fatal(err)
	}
	brings := telegram.Answer{Status: 200, Body: body.(*pyjson.Object)}
	untilTheEnd := func(ctx context.Context) (telegram.Answer, error) { <-ctx.Done(); return telegram.Answer{}, ctx.Err() }
	for name, one := range map[string]struct {
		ask   map[string]func(context.Context) (telegram.Answer, error)
		asked string
	}{
		"while it waits for an update": {map[string]func(context.Context) (telegram.Answer, error){"getUpdates": untilTheEnd}, "getUpdates"},
		"while it sends an answer": {map[string]func(context.Context) (telegram.Answer, error){
			"getUpdates": func(context.Context) (telegram.Answer, error) { return brings, nil }, "sendMessage": untilTheEnd,
		}, "getUpdates sendMessage"},
		"while it waits after a failure": {map[string]func(context.Context) (telegram.Answer, error){
			"getUpdates": func(context.Context) (telegram.Answer, error) { return telegram.Answer{Status: 401}, nil },
		}, "getUpdates"},
	} {
		synctest.Test(t, func(t *testing.T) {
			var asked []string
			var said bytes.Buffer
			ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
			defer stop()
			poller := Poller{
				Chat: "4242", Log: slog.New(slog.NewTextHandler(io.MultiWriter(&said), nil)),
				Answer: func(context.Context, string) string { return "said" },
				Ask: func(ctx context.Context, method string, _ *pyjson.Object, _ time.Duration) (telegram.Answer, error) {
					asked = append(asked, method)
					return one.ask[method](ctx)
				},
			}
			began := time.Now()
			poller.Run(ctx)
			if took := time.Since(began); took != 30*time.Second || strings.Join(asked, " ") != one.asked {
				t.Errorf("%s: asked %v, left after %s", name, asked, took)
			}
			if strings.Contains(said.String(), "reached") || strings.Contains(said.String(), "did not take") {
				t.Errorf("%s: %s", name, said.String())
			}
		})
	}
}
