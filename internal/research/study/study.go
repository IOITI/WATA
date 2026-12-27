// Package study makes the studies of a Pine script that Claude and the console ask: whether it compiles and what it
// declares (check), what it plots and raises over recorded days (run), what a signal rule would make of it (signals),
// whether it can be a signal rule as it is (rule), and a day of it as a backtest runs it (view). Nothing is sent and
// nothing is written but what the replay keeps of the runner's answers.
//
// What cannot be made as asked is an answer too, {"ok": false, "error": …}. An error is what no answer can say: a bad
// configuration, a timezone nobody has, a file or a database that cannot be read.
package study

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The modes of a study.
const (
	Check   = "check"
	Run     = "run"
	Signals = "signals"
	Rule    = "rule"
	View    = "view"
)

// Modes are all of them.
var Modes = []string{Check, Run, Signals, Rule, View}

const (
	// DefaultMemory is what the runner of a study is given, in megabytes.
	DefaultMemory = 768
	// DefaultTimeout is how long it may take over one request.
	DefaultTimeout = 90 * time.Second

	draftID = "draft0000000"
	// A script's study asks for its days; a view and a signal rule have no more of the engine's than these.
	mostStudyDays = 31
)

// Study is where the studies find what they read.
type Study struct {
	Config  *config.Config // nil where there is none
	Scripts *pine.Scripts
	Engine  pine.EngineSettings
	Prices  string // the price history folder
	// Files is a folder of recorded days that Capital.com's and Saxo's bars are read from, instead of the database.
	Files string
	// Node runs the runner and the checker, at these paths. Command, when given, is the runner's instead.
	Node, Runner, Checker string
	Command               []string
	Memory                int // megabytes of the runner
	Timeout               time.Duration
	Cache                 string // the folder of the runner's answers kept, shared with the backtests; "" for none
	Log                   *slog.Logger

	doubt error
}

// Doubt is what may be this server's doing, and no script's, in the answer that Do gave: a runner that the kernel stopped, a series
// that could not be read, which a script may go on without. nil when there is nothing of the kind.
func (s *Study) Doubt() error { return s.doubt }

// doubts notes an error of that kind.
func (s *Study) doubts(err error) {
	var down *runner.Down
	if s.doubt == nil && (ofTheServer(err) || errors.As(err, &down) && strings.Contains(down.Why, killed)) {
		s.doubt = err
	}
}

// killed is how the end of a runner that the kernel stopped is said.
var killed = (-process.Exit(syscall.SIGKILL)).Said()

// Do makes one study of a mode.
func (s *Study) Do(ctx context.Context, mode string, request *pyjson.Object) (*pyjson.Object, error) {
	var answer *pyjson.Object
	var err error
	s.doubt = nil
	switch mode {
	case Check:
		answer, err = s.check(ctx, request)
	case Run:
		answer, err = s.run(ctx, request)
	case Signals:
		answer, err = s.signals(ctx, request)
	case Rule:
		answer, err = s.rule(ctx, request)
	case View:
		answer, err = s.view(ctx, request)
	default:
		return nil, fmt.Errorf("A study is one of %s", strings.Join(Modes, ", ")) //nolint:staticcheck // the sentence of the Python
	}
	if err == nil {
		return answer, nil
	}
	s.doubts(err)
	return Failed(err)
}

// Failed is the answer a study gives of what stopped it, when it can say it.
func Failed(err error) (*pyjson.Object, error) {
	var failed *runner.Failed
	var down *runner.Down
	said := func(message any) (*pyjson.Object, error) {
		return pyjson.Obj("ok", false, "error", message), nil
	}
	switch {
	case errors.As(err, &failed):
		return said(failed.Said)
	case errors.As(err, &down):
		return said(pyjson.Obj("message", "The script did not finish: "+down.Why))
	case ofTheServer(err):
		return nil, err // on another server, it is asked again on this one (internal/elsewhere)
	}
	return said(pyjson.Obj("message", err.Error()))
}

// ofTheServer says whether an error is no fault of what was asked.
func ofTheServer(err error) bool {
	var file *fs.PathError
	var network net.Error
	var broken *crash
	return errors.As(err, &broken) || errors.As(err, &file) || errors.As(err, &network) || postgres.Failed(err) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// crash is what no answer can say.
type crash struct{ err error }

func (c *crash) Error() string { return c.err.Error() }
func (c *crash) Unwrap() error { return c.err }

// refused is a study that cannot be made as asked, said in a sentence.
type refused string

func (r refused) Error() string { return string(r) }

func refuse(format string, args ...any) error { return refused(fmt.Sprintf(format, args...)) }

func zoneOf(name string) (*time.Location, error) {
	zone, err := pytime.Zone(name)
	if err != nil {
		return nil, &crash{err}
	}
	return zone, nil
}

// or is value or otherwise, as Python reads "value or otherwise".
func or(value, otherwise any) any {
	if pyjson.Truthy(value) {
		return value
	}
	return otherwise
}

// given is request.get(key, otherwise).
func given(request *pyjson.Object, key string, otherwise any) any {
	if request.Has(key) {
		return request.Get(key)
	}
	return otherwise
}

// contains is "name in container" of a list, a text or a dict.
func contains(container any, name string) bool {
	switch of := container.(type) {
	case []any:
		return slices.ContainsFunc(of, func(one any) bool { return one == name })
	case string:
		return strings.Contains(of, name)
	case *pyjson.Object:
		return of.Has(name)
	}
	return false
}

// BarsOf reads the bars of a chart as a study is given them: 5, 45S, R60, "1" when nothing is said.
func BarsOf(text any) (pine.Bars, error) {
	said := pytext.Strip(pytext.Str(or(text, "1")))
	if said == "" || said[0] != 'R' && said[0] != 'r' {
		return pine.CheckBars(pyjson.Obj("type", pine.TimeBars, "timeframe", said))
	}
	ticks, err := strconv.ParseUint(said[1:], 10, 63)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		ticks = 0
	}
	return pine.CheckBars(pyjson.Obj("type", pine.RangeBars, "ticks", int64(ticks)))
}

func assetOf(text any) (pine.Asset, error) {
	provider, key, _ := strings.Cut(pytext.Str(or(text, "")), "/")
	if provider != pine.Capital && provider != pine.Dukascopy && provider != pine.Saxo || key == "" {
		return pine.Asset{}, refused("The asset is capital/<EPIC>, saxo/<id> or dukascopy/<label>")
	}
	return pine.Asset{Provider: provider, Key: key}, nil
}

func sideOf(request *pyjson.Object) (string, error) {
	side := given(request, "side", "bid")
	if side != "bid" && side != "ask" {
		return "", refused("The side is bid or ask")
	}
	return side.(string), nil
}

// mappings are what each alert of a study becomes, given by its title.
func mappings(value any) ([]pine.Mapping, error) {
	mapping, is := or(value, &pyjson.Object{}).(*pyjson.Object)
	if !is {
		return nil, refused(`What each alert becomes is given by its title: {"Long": "long"}`)
	}
	var list []any
	for title, action := range mapping.All() {
		list = append(list, pyjson.Obj("title", title, "action", action))
	}
	return pine.CheckAlerts(list)
}
