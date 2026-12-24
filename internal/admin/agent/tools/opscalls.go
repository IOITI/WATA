package tools

import (
	"context"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	logLines  = 300
	logMoment = "%Y-%m-%d %H:%M"
	logLayout = "2006-01-02 15:04"
	// The newest lines of a log read, of which the window keeps its own.
	logRead         = 2000
	changesHours    = 24
	changesMostHour = 168
)

// valueError is a failure nobody foresaw: the schema's pattern lets a line break end a moment, which reading it refuses.
type valueError struct{ cause error }

func (e valueError) Error() string      { return e.cause.Error() }
func (e valueError) Unwrap() error      { return e.cause }
func (e valueError) PythonName() string { return "ValueError" }

func readMoment(text string) (time.Time, error) {
	at, err := pytime.Strptime(text, logMoment)
	if err != nil {
		return at, valueError{err}
	}
	return at, nil
}

// ops reads the admin's own state.
func (s *Session) ops(ctx context.Context, name string, arguments *pyjson.Object) (*loop.Answer, error) {
	ops := s.tools.config.Ops
	switch name {
	case opsHealth:
		health, err := ops.Health(ctx)
		if err != nil {
			return nil, err
		}
		services := []any{}
		for _, entry := range health.Objects("services") {
			services = append(services, pyjson.Obj("id", entry.Get("id"), "name", entry.Get("name"),
				"status", entry.Get("status"), "detail", entry.Get("detail")))
		}
		return fittedAnswer(name, pyjson.Obj("status", health.Get("status"), "checked_at", health.Get("checked_at"),
			"services", services, "queues", health.Get("queues")))
	case opsChanges:
		until := s.tools.config.Now().UTC()
		if text := arguments.Text("until"); text != "" {
			var err error
			if until, err = readMoment(text); err != nil {
				return nil, err
			}
		}
		hours := float64(changesHours)
		if given, is := pyjson.Number(arguments.Get("hours")); is {
			hours = given
		}
		hours = min(hours, changesMostHour)
		found, err := ops.Changes(ctx, until.Add(-time.Duration(hours*float64(time.Hour)).Round(time.Microsecond)), until)
		if err != nil {
			return nil, err
		}
		return fittedAnswer(name, found)
	case opsTrading, opsEngine, opsRelease:
		read := map[string]func(context.Context) (*pyjson.Object, error){
			opsTrading: ops.Trading, opsEngine: ops.Engine, opsRelease: ops.Release}[name]
		found, err := read(ctx)
		if err != nil {
			// The database or a file out of reach: said as a refusal the agent can work around.
			return refused(pytext.Head(name+" could not be read now: "+err.Error(), 500)), nil //nolint:nilerr // told to the agent
		}
		return fittedAnswer(name, found)
	}
	return s.logs(arguments)
}

// logs are a service's lines around a moment.
func (s *Session) logs(arguments *pyjson.Object) (*loop.Answer, error) {
	around, err := readMoment(arguments.Text("around"))
	if err != nil {
		return nil, err
	}
	minutes := 10.0
	if given, is := pyjson.Number(arguments.Get("minutes")); is {
		minutes = given
	}
	span := time.Duration(minutes * float64(time.Minute))
	service := arguments.Text("service")
	found, err := s.tools.config.Ops.Logs(service, logRead, arguments.Text("level"), arguments.Text("contains"))
	if err != nil {
		return nil, err
	}
	window := []any{}
	for _, entry := range found.Objects("entries") {
		at, err := pytime.Strptime(pytext.Head(entry.Text("timestamp"), 19), "%Y-%m-%d %H:%M:%S")
		if err == nil && at.Sub(around).Abs() <= span {
			window = append(window, entry)
		}
	}
	kept := window[max(len(window)-logLines, 0):]
	written := pyjson.Obj("service", service, "file", found.Get("exists"), "from", around.Add(-span).Format(logLayout),
		"to", around.Add(span).Format(logLayout), "lines", len(window), "shown", len(kept), "entries", slices.Clone(kept))
	text, err := dumps(written)
	if err != nil {
		return nil, err
	}
	// The newest lines kept when they are long: the cut said.
	for pytext.Len(text) > AnswerChars && len(kept) > 0 {
		cut := len(kept) / 4
		if cut == 0 {
			cut = 1
		}
		kept = kept[cut:]
		written.Set("entries", slices.Clone(kept)).Set("shown", len(kept)).
			Set("cut", "the oldest lines of the window were left out: ask for fewer minutes or a level")
		if text, err = dumps(written); err != nil {
			return nil, err
		}
	}
	return said(text), nil
}
