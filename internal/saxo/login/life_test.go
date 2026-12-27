package login

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/vault"
)

// made up at one moment of a life, in seconds since it began.
type written struct {
	At     int64  `json:"at"`
	Code   string `json:"code"`
	Tokens string `json:"tokens"`
}

// life is that of a service which asks for its token now and then, as Python lived it.
type life struct {
	Environment string `json:"environment"`
	Row         *struct {
		Generation int64  `json:"generation"`
		Tokens     string `json:"tokens"`
	} `json:"row"`
	Spool *struct {
		Environment string `json:"environment"`
		Generation  int64  `json:"generation"`
		Tokens      string `json:"tokens"`
		Text        string `json:"text"`
	} `json:"spool"`
	Codes    []written `json:"codes"`
	Renewed  []written `json:"renewed"`
	Lost     []int     `json:"lost"`
	Given    []answer  `json:"given"`
	Silent   bool      `json:"silent"`
	Redirect bool      `json:"redirect"`
	Calls    []int64   `json:"calls"`
	Gave     []moment  `json:"gave"`
	Done     [][]any   `json:"done"`
	Asked    []asked   `json:"asked"`
	Told     []moment  `json:"told"`
	Said     []string  `json:"said"`
	RowAfter string    `json:"row_after"`
	Spooled  string    `json:"spool_after"`
	Refused  string    `json:"refused"`
}

// moment is what was given, or told, at one: in milliseconds since the life began.
type moment struct {
	at   int64
	what string
}

func (m *moment) UnmarshalJSON(written []byte) error {
	return json.Unmarshal(written, &[]any{&m.at, &m.what})
}

// row is that of saxo_token, its moments in seconds since the life began, nil for none.
type row struct {
	generation      int64
	sealed          *pyjson.Object
	since, reminded any
	refusal         any
}

// table stands in for the database: the row of the environment, the code handed over, what is asked of them, when it is lost.
type table struct {
	begun   time.Time
	seal    func(kind string, value string) *pyjson.Object
	row     *row
	codes   []written
	code    *written
	claimed *written // the one taken last
	renewed []written
	lost    []int
	done    [][]any

	asPython bool // what Go alone asks is not noted

	mu sync.Mutex // of what is done here, a login writing on its own what it could not write before
}

// alone does something of a test's with what is here.
func (d *table) alone(do func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	do()
}

func (d *table) now() float64 { return time.Since(d.begun).Seconds() }

// do does something in it, which is said, unless the database is lost then.
func (d *table) do(what []any, do func()) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := int64(d.now())
	for ; len(d.renewed) > 0 && d.renewed[0].At <= now; d.renewed = d.renewed[1:] {
		if d.row != nil {
			d.row = &row{generation: d.row.generation + 1, sealed: d.seal("tokens", d.renewed[0].Tokens)}
		}
	}
	for ; len(d.codes) > 0 && d.codes[0].At <= now; d.codes = d.codes[1:] {
		d.code = &d.codes[0]
	}
	if slices.Contains(d.lost, len(d.done)) {
		d.done = append(d.done, append([]any{"lost"}, what...))
		return fmt.Errorf("the database: %w", syscall.ECONNREFUSED)
	}
	d.done = append(d.done, what)
	do()
	return nil
}

func (d *table) SaxoTokens(context.Context, string) (found postgres.SaxoTokens, err error) {
	err = d.do([]any{"read"}, func() {
		if d.row != nil {
			found = postgres.SaxoTokens{Sealed: d.row.sealed, Generation: d.row.generation}
		}
	})
	return found, err
}

func (d *table) RenewSaxoTokens(_ context.Context, _ string, over int64, t postgres.RenewedTokens) (written bool, err error) {
	err = d.do([]any{"renew", over, t.By, moments(t.AccessEndsAt), moments(t.RefreshEndsAt)}, func() {
		if written = d.row == nil || d.row.generation == over; written {
			d.row = &row{generation: over + 1, sealed: t.Sealed}
		}
	})
	return written, err
}

func moments(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return pytime.ISO(at)
}

func (d *table) SaxoLogin(context.Context, string) (postgres.SaxoLogin, bool, error) {
	return postgres.SaxoLogin{}, false, errors.New("nobody asked")
}

func (d *table) SaxoLoginLapsed(_ context.Context, _, refusal string) (first bool, err error) {
	err = d.do([]any{"lapsed", refusal}, func() {
		if d.row == nil {
			d.row = &row{}
		}
		if first = d.row.since == nil || d.row.since == d.now(); first {
			d.row.since = d.now()
		}
		if refusal != "" {
			d.row.refusal = refusal
		}
	})
	return first, err
}

func (d *table) SaxoReminderDue(_ context.Context, _ string, every time.Duration) (due bool, err error) {
	err = d.do([]any{"remind"}, func() {
		if d.row == nil || d.row.since == nil {
			return
		}
		last := d.row.since.(float64)
		if d.row.reminded != nil {
			last = d.row.reminded.(float64)
		}
		if due = last <= d.now()-every.Seconds(); due {
			d.row.reminded = d.now()
		}
	})
	return due, err
}

func (d *table) NoteSaxoRefusal(_ context.Context, _, refusal string) error {
	return d.do([]any{"refusal", refusal}, func() {
		if d.row != nil {
			d.row.refusal = refusal
		}
	})
}

func (d *table) ClaimSaxoCode(_ context.Context, _, role string) (sealed *pyjson.Object, err error) {
	if n := len(d.done); d.asPython && n > 0 && slices.Contains(d.done[n-1], "refusal") {
		return nil, nil // once a renewal is refused, Go alone looks for a code: TestACodeIsTakenOnceARenewalIsRefused
	}
	err = d.do([]any{"claim", role}, func() {
		if d.code != nil && float64(d.code.At) >= d.now()-600 {
			sealed = d.seal("code", string(pyjson.MustMarshal(pyjson.Obj("code", d.code.Code), pyjson.Style{})))
		}
		d.claimed, d.code = d.code, nil
	})
	return sealed, err
}

func (d *table) GiveSaxoCodeBack(_ context.Context, _, role string) error {
	return d.do([]any{"given back", role}, func() { d.code = d.claimed })
}

// toldOnce leaves out of a list what repeats itself, one or two things at a time: a code looked for sixty times.
func toldOnce[T any](all []T, of func(T) string) []T {
	kept, names := []T{}, []string{}
	for _, one := range all {
		kept, names = append(kept, one), append(names, of(one))
		for _, size := range [...]int{1, 2} {
			if n := len(names); n >= 2*size && slices.Equal(names[n-size:], names[n-2*size:n-size]) {
				kept, names = kept[:n-size], names[:n-size]
				break
			}
		}
	}
	return kept
}

// aView makes a folder of keys as the containers of a role see it.
func aView(t testing.TB, role string) vault.Keys {
	t.Helper()
	root := t.TempDir()
	if _, err := vault.MakeKeys(root, vault.SaxoReaders); err != nil {
		t.Fatal(err)
	}
	return viewOf(t, root, role)
}

func viewOf(t testing.TB, root, role string) vault.Keys {
	t.Helper()
	view := t.TempDir()
	if err := errors.Join(os.Symlink(filepath.Join(root, role), filepath.Join(view, "own")), os.Symlink(filepath.Join(root, "public"), filepath.Join(view, "public"))); err != nil {
		t.Fatal(err)
	}
	return vault.Keys{Folder: view}
}

func TestAServiceLogsInAsPythonDoes(t *testing.T) {
	keys := aView(t, "trader")
	reference.Each(t, "logins", func(python life) (different error) {
		folder := t.TempDir()
		synctest.Test(t, func(t *testing.T) { different = python.again(t, keys, folder) })
		return different
	})
}

func (python life) again(t *testing.T, keys vault.Keys, folder string) error {
	begun, name := time.Now(), "saxo."+python.Environment+"."
	sealed := func(kind string, value string) *pyjson.Object {
		read, err := pyjson.UnmarshalString(value)
		if err != nil {
			t.Fatal(err)
		}
		object, _ := read.(*pyjson.Object)
		if object == nil || object.Has("broken") {
			return object
		}
		envelope, err := seal(name+kind, object, keys)
		if err != nil {
			t.Fatal(err)
		}
		return envelope
	}
	rows := &table{begun: begun, seal: sealed, codes: slices.Clone(python.Codes), renewed: python.Renewed, lost: python.Lost, asPython: true}
	if python.Row != nil {
		rows.row = &row{generation: python.Row.Generation, sealed: sealed("tokens", python.Row.Tokens)}
	}
	log, said := newLines()
	e := &endpoint{t: t, given: python.Given, begun: begun}
	c := settled(t, python.Environment, folder, pyjson.Obj("AppKey", made.key, "AppSecret", made.secret))
	told := []moment{}
	l, err := New(c, Options{
		Role: "trader", Credentials: &vault.Credentials{}, Keys: keys, Rows: rows, Log: &logging.Log{Logger: log, Secrets: &logging.Secrets{}},
		Say: func(_ context.Context, text string) error {
			if python.Silent {
				return errors.New("RabbitMQ is away")
			}
			told = append(told, moment{e.now(), text})
			return nil
		},
		Variable: func(string) string {
			if python.Redirect {
				return made.redirect
			}
			return ""
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	l.server.address, l.server.dial = "http://saxo.test/token", e.dial
	spool := filepath.Join(folder, "token_spool.json")
	if s := python.Spool; s != nil {
		text := s.Text
		if text == "" {
			text = string(pyjson.MustMarshal(pyjson.Obj("environment", s.Environment, "generation", s.Generation, "sealed", sealed("tokens", s.Tokens)), pyjson.Style{}))
		}
		if err := os.WriteFile(spool, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gave := []moment{}
	for _, at := range python.Calls {
		time.Sleep(time.Until(begun.Add(time.Duration(at) * time.Second)))
		token, err := l.Token(t.Context())
		if err != nil {
			token = named(err)
		}
		gave = append(gave, moment{e.now(), token})
	}

	opened := func(envelope *pyjson.Object) any {
		if envelope == nil {
			return nil
		}
		if value, err := l.open(l.tokensName(), envelope); err == nil {
			return value
		}
		return envelope
	}
	after, spooled := any(nil), any(nil)
	if r := rows.row; r != nil {
		milliseconds := func(at any) any {
			if at, is := at.(float64); is {
				return int64(math.Round(at * 1000))
			}
			return nil
		}
		after = pyjson.Obj("generation", r.generation, "tokens", opened(r.sealed), "since", milliseconds(r.since), "reminded", milliseconds(r.reminded), "refusal", r.refusal)
	}
	if text, err := os.ReadFile(spool); err == nil {
		read, err := pyjson.Unmarshal(text)
		if kept, is := read.(*pyjson.Object); is {
			envelope, _ := kept.Get("sealed").(*pyjson.Object)
			spooled = pyjson.Obj("environment", kept.Get("environment"), "generation", kept.Get("generation"), "tokens", opened(envelope))
		} else if err != nil {
			spooled = pyjson.Obj("text", string(text))
		}
	}
	written := func(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }
	whole := func(what []any) string { return fmt.Sprint(what...) }
	return errors.Join(
		same("given", gave, python.Gave),
		same("the database", fmt.Sprint(toldOnce(rows.done, whole)), fmt.Sprint(python.Done)),
		same("the login server", append([]asked{}, e.asked...), python.Asked),
		same("told", told, python.Told),
		same("the log", toldOnce(said(), func(line string) string { return strings.Split(line, ", current time: ")[0] }), python.Said),
		same("the row", written(after), python.RowAfter),
		same("the spool", written(spooled), python.Spooled),
		same("the refusal", l.Refused(), python.Refused),
	)
}
