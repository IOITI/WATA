package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/market/markettest"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/telegram"
)

// found is what a command finds in the database: the rows Python was given, by the name of each question.
type found struct {
	t      *testing.T
	rows   map[string][][]json.RawMessage
	asked  map[string][]any
	closed bool
	// failsAt is which of its reads fails, the first being 1; none when 0.
	failsAt, reads int
}

var errGone = &net.OpError{Op: "read", Err: syscall.ECONNRESET}

// ask gives a question's rows, and notes what it was asked with.
func (f *found) ask(name string, arguments ...any) ([][]json.RawMessage, error) {
	f.asked[name] = append([]any{}, arguments...)
	if f.reads++; f.reads == f.failsAt {
		return nil, errGone
	}
	return f.rows[name], nil
}

// scan reads a row's columns, a null leaving what is there.
func (f *found) scan(row []json.RawMessage, into ...any) {
	if len(row) != len(into) {
		f.t.Fatalf("%d columns, and %d are read", len(row), len(into))
	}
	for i, written := range row {
		var x *reference.Float
		var err error
		switch into := into[i].(type) {
		case *float64:
			if err = json.Unmarshal(written, &x); x != nil {
				*into = float64(*x)
			}
		case **float64:
			if err = json.Unmarshal(written, &x); x != nil {
				*into = (*float64)(x)
			}
		default:
			err = json.Unmarshal(written, into)
		}
		if err != nil {
			f.t.Fatalf("%s: %v", written, err)
		}
	}
}

func (f *found) Ping(context.Context) error { return nil }
func (f *found) Close()                     { f.closed = true }

func (f *found) Heartbeats(context.Context) (map[string]postgres.Heartbeat, error) {
	rows, err := f.ask("services")
	beats := map[string]postgres.Heartbeat{}
	for _, row := range rows {
		var service, figures string
		var beat postgres.Heartbeat
		f.scan(row, &service, &beat.At, &beat.Version, &figures)
		value, _ := pyjson.UnmarshalString(figures)
		beat.Figures, _ = value.(*pyjson.Object)
		beats[service] = beat
	}
	return beats, err
}

func (f *found) ShownRiskState(context.Context) (state postgres.RiskState, err error) {
	rows, err := f.ask("pause")
	delete(f.asked, "pause") // whose keys are the statement's own business
	for _, row := range rows {
		var key string
		var at time.Time
		f.scan(row, &key, &at)
		switch key {
		case "entries_paused_since":
			state.PausedSince = at
		case "entries_paused_by_account_guard":
			state.PausedByAccountGuard = at
		case "entries_paused_by_edge_guard":
			state.PausedByEdgeGuard = at
		}
	}
	return state, err
}

func (f *found) SaxoLogin(_ context.Context, environment string) (login postgres.SaxoLogin, there bool, err error) {
	rows, err := f.ask("login", environment)
	for _, row := range rows {
		f.scan(row, &login.RefreshEndsAt, &login.LapsedSince)
	}
	return login, len(rows) > 0, err
}

func (f *found) sign(name string) (sign postgres.Sign, err error) {
	rows, err := f.ask(name)
	for _, row := range rows {
		f.scan(row, &sign.At, &sign.State)
	}
	return sign, err
}

func (f *found) CapitalFeedSign(context.Context) (postgres.Sign, error) { return f.sign("feed") }
func (f *found) EngineSign(context.Context) (postgres.Sign, error)      { return f.sign("engine") }
func (f *found) RecorderSign(context.Context) (at time.Time, bars int, err error) {
	rows, err := f.ask("recorder")
	for _, row := range rows {
		f.scan(row, &at, &bars)
	}
	return at, bars, err
}

func (f *found) ShownPositions(context.Context) (positions []postgres.ShownPosition, err error) {
	rows, err := f.ask("positions")
	ids := []string{}
	for _, row := range rows {
		var p postgres.ShownPosition
		f.scan(row, &p.ID, &p.Direction, &p.Name, &p.Amount, &p.OpenPrice, &p.OpenedAt, &p.Best, &p.Bid, &p.Percent, &p.SeenAt)
		positions, ids = append(positions, p), append(ids, p.ID)
	}
	if len(ids) > 0 {
		f.asked["worst"] = []any{ids}
	}
	for _, row := range f.rows["worst"] {
		var id string
		var worst *float64
		f.scan(row, &id, &worst)
		positions[slices.Index(ids, id)].Worst = worst
	}
	return positions, err
}

func (f *found) ClosuresBetween(_ context.Context, from, until time.Time) (closed []postgres.ShownClosure, err error) {
	rows, err := f.ask("closed", from.UTC(), until.UTC())
	for _, row := range rows {
		var c postgres.ShownClosure
		f.scan(row, &c.Direction, &c.OpenedAt, &c.ClosedAt, &c.Percent, &c.Profit, &c.Reason)
		closed = append(closed, c)
	}
	return closed, err
}

func (f *found) OpenedBetween(_ context.Context, from, until time.Time) (opened int, err error) {
	rows, err := f.ask("opened", from.UTC(), until.UTC())
	for _, row := range rows {
		f.scan(row, &opened)
	}
	return opened, err
}

func (f *found) LastDecisions(_ context.Context, most int) (last []postgres.Decision, err error) {
	rows, err := f.ask("signals", most)
	for _, row := range rows {
		var d postgres.Decision
		f.scan(row, &d.Action, &d.Index, &d.Confidence, &d.ReceivedAt, &d.DecidedAt, &d.Outcome, &d.Reason)
		last = append(last, d)
	}
	return last, err
}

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

// answering makes the commands of a configuration, on what is found.
func answering(t *testing.T, settings json.RawMessage, open func() (reader, error)) *Commands {
	t.Helper()
	commands, err := New(configured(t, settings), slog.New(slog.DiscardHandler), redact)
	if err != nil {
		t.Fatal(err)
	}
	commands.open = open
	return commands
}

func TestTheAnswersArePythons(t *testing.T) {
	markettest.Pythons(t)
	type question struct {
		Command  string
		Now      time.Time
		Settings json.RawMessage
		Rows     map[string][][]json.RawMessage
		Asked    map[string][]json.RawMessage
		Said     string
	}
	reference.Each(t, "commands", func(q question) (different error) {
		db := &found{t: t, rows: q.Rows, asked: map[string][]any{}}
		commands := answering(t, q.Settings, func() (reader, error) { return db, nil })
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(time.Until(q.Now))
			if said := commands.Answer(t.Context(), q.Command); said != q.Said {
				different = reference.Different(q.Command, said, q.Said)
			}
		})
		if different != nil {
			return different
		}
		if db.closed != (len(q.Rows) > 0) {
			return fmt.Errorf("%s: the connection closed: %v", q.Command, db.closed)
		}
		if len(db.asked) != len(q.Asked) {
			return reference.Different("what "+q.Command+" asks", db.asked, q.Asked)
		}
		for name, arguments := range q.Asked {
			got := db.asked[name]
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
	}, reference.Renamed{Was: "(the admin's Saxo page)", Is: "(System page, Saxo connection)"})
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
		Moment         time.Time // the zero one for none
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
						return telegram.Answer{}, &telegram.Unreachable{Kind: "ConnectionError"}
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
// queue, and of the database what the interface reader names.
func TestThePackageKnowsNothingThatWritesPublishesOrTrades(t *testing.T) {
	const module = "github.com/IOITI/wata/internal/"
	allowed := []string{"config", "fault", "market", "postgres", "program", "pyjson", "pynum", "pytext", "pytime", "rules", "telegram"}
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
}

// Where the configuration says the database is, on a connection of which PostgreSQL takes nothing that writes.
func TestTheDatabaseIsOnlyRead(t *testing.T) {
	database := postgrestest.New(t)
	settings := pyjson.MustMarshal(pyjson.Obj("postgresql.dsn", database.Address()), pyjson.Style{})
	commands, err := New(configured(t, settings), slog.New(slog.DiscardHandler), redact)
	if err != nil {
		t.Fatal(err)
	}
	if said := commands.Answer(t.Context(), "/signals"); said != "No signal in the journal" {
		t.Errorf("before there is a table: %s", said)
	}
	if err := database.Open(t, nil).CreateTables(t.Context()); err != nil {
		t.Fatal(err)
	}
	if said := commands.Answer(t.Context(), "/status"); !strings.Contains(said, "Entries: taken (not paused)\nSaxo login: none in the database") {
		t.Errorf("before anything is written: %s", said)
	}
	db, err := commands.open()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.(*postgres.DB).RecordLoss(t.Context(), time.Now()); err == nil || !strings.Contains(err.Error(), "read-only transaction") {
		t.Errorf("a write: %v", err)
	}
	if open := database.Connections(t); open != 1 {
		t.Errorf("%d connections are open: each command closes its own", open)
	}
}

func TestADatabaseThatCannotBeReadIsSaidWithoutDetails(t *testing.T) {
	const secret = "made-up-password"
	never := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	for name, one := range map[string]struct {
		open func() (reader, error)
		said string
		took time.Duration
	}{
		"its address cannot be read": {func() (reader, error) { return nil, errors.New("postgresql.dsn: " + secret) }, "PostgresError", 0},
		"it cannot be reached": {func() (reader, error) {
			return unreachable{ping: func(context.Context) error {
				return fmt.Errorf("postgresql://wata:%s@nowhere: %w", secret, context.DeadlineExceeded)
			}}, nil
		}, "TimeoutError", 0},
		"it refuses": {func() (reader, error) {
			return unreachable{ping: func(context.Context) error { return errors.New("password authentication failed for user " + secret) }}, nil
		}, "PostgresError", 0},
		"it never answers": {func() (reader, error) { return unreachable{ping: never}, nil }, "TimeoutError", 5 * time.Second},
		"nor what it is asked": {func() (reader, error) {
			return unreachable{ping: func(context.Context) error { return nil }, ask: never}, nil
		}, "TimeoutError", 15 * time.Second},
	} {
		commands := answering(t, json.RawMessage("{}"), one.open)
		synctest.Test(t, func(t *testing.T) {
			asked := time.Now()
			if said := commands.Answer(t.Context(), "/signals"); said != "Could not read WATA's database ("+one.said+"): nothing was answered." {
				t.Errorf("%s: %s", name, said)
			}
			if took := time.Since(asked); took != one.took {
				t.Errorf("%s: said after %s", name, took)
			}
		})
	}
}

// unreachable is a database that is not there, or no longer.
type unreachable struct {
	reader
	ping, ask func(context.Context) error
}

func (u unreachable) Close()                         {}
func (u unreachable) Ping(ctx context.Context) error { return u.ping(ctx) }
func (u unreachable) LastDecisions(ctx context.Context, _ int) ([]postgres.Decision, error) {
	return nil, u.ask(ctx)
}

func TestWhatCannotBeReadWholeIsNotAnswered(t *testing.T) {
	all := json.RawMessage(`{"trade.config.capital_feed.enabled": true, "trade.config.price_recorder.enabled": true, "trade.config.ta_engine.enabled": true}`)
	for command, reads := range map[string]int{"/status": 8, "/positions": 1, "/day": 3, "/signals": 1} {
		for failsAt := 1; failsAt <= reads+1; failsAt++ {
			db := &found{t: t, asked: map[string][]any{}, failsAt: failsAt}
			said := answering(t, all, func() (reader, error) { return db, nil }).Answer(t.Context(), command)
			if failed := said == "Could not read WATA's database (ConnectionResetError): nothing was answered."; failed != (failsAt <= reads) {
				t.Errorf("%s, whose read %d failed: %s", command, failsAt, said)
			}
			if db.reads != min(failsAt, reads) || !db.closed {
				t.Errorf("%s, whose read %d failed: %d reads, closed %v", command, failsAt, db.reads, db.closed)
			}
		}
	}
}

func TestACommandWaitsForTheDatabaseAsLongAsPythonDoes(t *testing.T) {
	reference.Each(t, "limits", func(q struct{ Connects, Reads float64 }) error {
		if got := []float64{connectWithin.Seconds(), readWithin.Seconds()}; !slices.Equal(got, []float64{q.Connects, q.Reads}) {
			return reference.Different("how long", got, q)
		}
		return nil
	})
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
