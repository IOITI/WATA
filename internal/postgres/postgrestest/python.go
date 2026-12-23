package postgrestest

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Python is WATA's Python at work on a test's database, asked one call at a time (conformance/tables.py): what it writes
// there, and what it gives, is what Go must.
type Python struct {
	t       testing.TB
	asks    *bufio.Writer
	answers *bufio.Reader
	said    bytes.Buffer // on its standard error
}

// Raised is what a call of the Python raised.
type Raised struct{ Type, Words string }

func (e *Raised) Error() string { return e.Type + ": " + e.Words }

// Python starts it, until the test ends. Its interpreter is the one WATA_TEST_PYTHON names, or python3, with WATA's
// libraries. Without one the test is passed over, or fails where WATA_TEST_REQUIRE_LIVE is set.
func (d *Database) Python(t testing.TB) *Python {
	t.Helper()
	interpreter := os.Getenv("WATA_TEST_PYTHON")
	if interpreter == "" {
		interpreter = "python3"
	}
	if err := exec.CommandContext(t.Context(), interpreter, "-c", "import asyncpg, cryptography, pytz").Run(); err != nil {
		if os.Getenv("WATA_TEST_REQUIRE_LIVE") != "" {
			t.Fatalf("%s has not WATA's libraries, and this run is meant to hold Go to Python: %v", interpreter, err)
		}
		t.Skipf("%s has not WATA's libraries: WATA_TEST_PYTHON names one that has", interpreter)
	}
	_, here, _, _ := runtime.Caller(0)
	// It leaves by itself, once it is asked nothing more.
	command := exec.CommandContext(context.WithoutCancel(t.Context()), interpreter, "-m", "conformance.tables", d.dsn, d.schema)
	command.Dir = filepath.Join(filepath.Dir(here), "..", "..", "..")
	// As in the containers: a clock in UTC.
	command.Env = append(os.Environ(), "TZ=UTC", "PYTHONDONTWRITEBYTECODE=1", "PYTHONIOENCODING=utf-8")
	p := &Python{t: t}
	command.Stderr = &p.said
	asks, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	answers, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	p.asks, p.answers = bufio.NewWriter(asks), bufio.NewReader(answers)
	t.Cleanup(func() {
		_ = asks.Close()
		late := time.AfterFunc(10*time.Second, func() { _ = command.Process.Kill() })
		defer late.Stop()
		_ = command.Wait()
	})
	return p
}

// By are the arguments of a call that are given by their names, after the others.
type By struct{ *pyjson.Object }

// Of is what the object of a method is made of besides the database, by the names of its constructor's arguments. It is
// given first.
type Of struct{ *pyjson.Object }

// Asked is a call as Python is asked for it.
func Asked(call string, arguments ...any) *pyjson.Object {
	asked, with := pyjson.Obj("call", call), []any{}
	for _, argument := range arguments {
		switch a := argument.(type) {
		case Of:
			asked.Set("of", Plain(a.Object))
		case By:
			asked.Set("by", Plain(a.Object))
		default:
			with = append(with, Plain(argument))
		}
	}
	return asked.Set("with", with)
}

// Ask calls a method of an object made on the database, or a function given the database, and gives what it returned; the
// error is the *Raised of what it raised. call is "src.database.postgres:AsyncDbRiskStateManager.pause_entries".
func (p *Python) Ask(call string, arguments ...any) (any, error) {
	p.t.Helper()
	line, err := pyjson.Marshal(Asked(call, arguments...), pyjson.Style{})
	if err != nil {
		p.t.Fatalf("%s: %v", call, err)
	}
	_, _ = p.asks.Write(append(line, '\n'))
	if err := p.asks.Flush(); err != nil {
		p.t.Fatalf("%s: Python is gone: %v\n%s", call, err, &p.said)
	}
	answer, err := p.answers.ReadBytes('\n')
	if err != nil {
		p.t.Fatalf("%s: Python is gone: %v\n%s", call, err, &p.said)
	}
	read, err := pyjson.Unmarshal(answer)
	if err != nil {
		p.t.Fatalf("%s: Python answered %s", call, answer)
	}
	answered := read.(*pyjson.Object)
	if raised, is := answered.Get("raised").(*pyjson.Object); is {
		return nil, &Raised{raised.Get("type").(string), raised.Get("words").(string)}
	}
	return answered.Get("gave"), nil
}

// Plain is a value as the two sides write it in JSON, which has no moment and no day: a moment, NULL when it is the zero
// one, is {"$moment": ...}, a day {"$day": ...}, and a pointer what it leads to.
func Plain(value any) any {
	switch v := value.(type) {
	case time.Time:
		if v.IsZero() {
			return nil
		}
		return pyjson.Obj("$moment", pytime.ISO(v.UTC().Truncate(time.Microsecond)))
	case pytime.Date:
		return pyjson.Obj("$day", v.String())
	case *string:
		if v != nil {
			return *v
		}
		return nil
	case *int:
		if v != nil {
			return *v
		}
		return nil
	case *int64:
		if v != nil {
			return *v
		}
		return nil
	case *float64:
		if v != nil {
			return *v
		}
		return nil
	case *bool:
		if v != nil {
			return *v
		}
		return nil
	case []any:
		all := make([]any, len(v))
		for i, item := range v {
			all[i] = Plain(item)
		}
		return all
	case *pyjson.Object:
		if v == nil {
			return nil
		}
		all := &pyjson.Object{}
		for key, item := range v.All() {
			all.Set(key, Plain(item))
		}
		return all
	}
	return value
}
