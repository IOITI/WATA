package trader

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/broker/brokertest"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/turbo"
)

// scripted is WATA's web server or its watchlist manager, which answers what is written for it once it took its time:
// Scripted in conformance/reference/trader.py.
type scripted struct {
	stage *brokertest.Stage
	left  []*pyjson.Object
	heard []any
}

func newScripted(t *testing.T, answers string) *scripted {
	s := &scripted{stage: brokertest.New(t, &pyjson.Object{})}
	for _, one := range must(pyjson.UnmarshalString(answers))(t).([]any) {
		s.left = append(s.left, one.(*pyjson.Object))
	}
	return s
}

func (s *scripted) at() int64 {
	return time.Since(s.stage.Begun).Round(time.Millisecond).Milliseconds()
}

func (s *scripted) RoundTrip(request *http.Request) (*http.Response, error) {
	var bearer any
	if with := request.Header.Get("Authorization"); with != "" {
		bearer = with
	}
	address := *request.URL
	if address.Port() == "80" { // httpx leaves it out
		address.Host = strings.TrimSuffix(address.Host, ":80")
	}
	s.heard = append(s.heard, []any{s.at(), request.Method, address.String(), bearer})
	one := s.left[0]
	s.left = s.left[1:]
	httptrace.ContextClientTrace(request.Context()).GotConn(httptrace.GotConnInfo{}) // as the network's transport says it
	after, _ := pyjson.Whole(one.Get("after"))
	time.Sleep(milli(after))
	switch one.Text("fault") {
	case "refused":
		httptrace.ContextClientTrace(request.Context()).GetConn("")
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	case "silent":
		<-request.Context().Done()
		return nil, request.Context().Err()
	}
	status, _ := pyjson.Whole(one.Get("status"))
	return &http.Response{
		StatusCode: int(status), Status: fmt.Sprintf("%d %s", status, http.StatusText(int(status))), Header: http.Header{},
		Body: io.NopCloser(strings.NewReader(one.Text("body"))), Request: request, ContentLength: int64(len(one.Text("body"))),
	}, nil
}

// lines are those logged, without the module's name. An answer waited for in vain has no words in Python; Go says its kind.
func (s *scripted) lines(t *testing.T) []any {
	all := []any{}
	for _, one := range s.stage.Told("log") {
		line := must(pyjson.UnmarshalString(one))(t).([]any)
		all = append(all, []any{line[2], strings.TrimSuffix(line[3].(string), "ReadTimeout")})
	}
	return all
}

// written is an error as the question has it: its kind and its words.
func written(err error) []any {
	if silent, is := errors.AsType[*ask.Unanswered](err); is {
		return []any{silent.Kind, silent.Words}
	}
	return []any{broker.Kind(err), err.Error()}
}

func settingsUnder(t *testing.T, section, settings string) *config.Config {
	c, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c.Lay("trade.config."+section, must(pyjson.UnmarshalString(settings))(t))
	return c
}

func objects(some []*pyjson.Object) []any {
	all := []any{}
	for _, one := range some {
		all = append(all, one)
	}
	return all
}

// same compares what was asked, logged and found with Python's, whose lines have their moment too.
func (s *scripted) same(t *testing.T, found []any, want string) error {
	python := must(pyjson.UnmarshalString(want))(t).(*pyjson.Object)
	lines := []any{}
	for _, one := range python.List("lines") {
		lines = append(lines, one.([]any)[1:])
	}
	for _, one := range []struct {
		name      string
		got, want []any
	}{{"heard", s.heard, python.List("heard")}, {"found", found, python.List("found")}, {"lines", s.lines(t), lines}} {
		if got, answered := brokertest.Written(one.got), brokertest.Written(one.want); got != answered && len(one.got)+len(one.want) > 0 {
			return fmt.Errorf("%s: Go says %s, Python %s", one.name, got, answered)
		}
	}
	return nil
}

func TestTheWebServerIsAskedForItsSignalsAsPythonAsksIt(t *testing.T) {
	type polled struct {
		Settings string
		Token    *string
		Answers  string
		Want     string
	}
	reference.Each(t, "polls", func(c polled) (differs error) {
		synctest.Test(t, func(t *testing.T) {
			server, settings := newScripted(t, c.Answers), settingsUnder(t, "signal_polling", c.Settings)
			poller := newPoller(settings, func() (string, error) {
				if c.Token == nil {
					return "", errors.New("No web server token é")
				}
				return *c.Token, nil
			}, server.stage.Log())
			ask.Over(server)(poller.client)
			found := []any{}
			for len(server.left) > 0 {
				held := poller.held()
				var made any
				signals, err := poller.next(t.Context())
				if made = any(objects(signals)); err != nil {
					made = written(err)
				}
				found = append(found, []any{server.at(), held, made, poller.newest})
			}
			differs = server.same(t, found, c.Want)
		})
		return differs
	})
}

func TestTheWatchlistIsAskedForATurboAsPythonAsksIt(t *testing.T) {
	type looked struct{ Settings, Asked, Answers, Want string }
	reference.Each(t, "lookups", func(c looked) (differs error) {
		synctest.Test(t, func(t *testing.T) {
			server, watchlist := newScripted(t, c.Answers), newWatchlist(settingsUnder(t, "watchlist_manager", c.Settings))
			ask.Over(server)(watchlist.client)
			found := []any{}
			for _, one := range must(pyjson.UnmarshalString(c.Asked))(t).([]any) {
				var made any
				best, err := watchlist.best(t.Context(), one.([]any)[0], turbo.Direction(one.([]any)[1].(string)), server.stage.Log())
				switch {
				case err != nil:
					made = written(err)
				case best != nil:
					made = best
				}
				found = append(found, []any{server.at(), made})
			}
			differs = server.same(t, found, c.Want)
		})
		return differs
	})
}

func TestAStopIsLeftOnAStepThatSaxoTakes(t *testing.T) {
	type stopped struct {
		Details  string
		Price    reference.Float
		Decimals int
		Want     *reference.Float
		Why      string
	}
	reference.Each(t, "stops", func(c stopped) error {
		price := float64(c.Price)
		got, err := onStep(price, stepAt(brokertest.Object(t, c.Details), price, c.Decimals))
		switch {
		case err != nil && c.Why != "":
			if said := broker.Words(err); said != c.Why {
				return fmt.Errorf("Go says %s, Python %s", said, c.Why)
			}
			return nil
		case err != nil || c.Want == nil:
			return fmt.Errorf("Go says %v (%v), Python %v (%s)", got, err, c.Want, c.Why) //nolint:errorlint // said beside a value
		case got != float64(*c.Want):
			return fmt.Errorf("Go says %s, Python %s", pynum.Repr(got), pynum.Repr(float64(*c.Want)))
		}
		return nil
	})
}
