package saxo

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

func TestWhatIsAskedOnceIsGivenWhole(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const whole = `{"__count": 3, "Data": [{"Uic": 211}], "__next": "more"}`
		saxo := &gateway{begun: time.Now(), script: quiet(whole, whole, whole, whole)}
		defer saxo.close()
		log, _ := newLines()
		once := saxo.over(Options{Environment: Environment{API: "http://saxo/"}, Tokens: always("t"), Log: log}).Once()
		for i, one := range []struct {
			ask  func(context.Context, *pyjson.Object) (*pyjson.Object, error)
			path string
		}{
			{once.Charts, "/openapi/chart/v3/charts"}, {once.Instruments, "/openapi/ref/v1/instruments/"},
			{once.InstrumentsDetails, "/openapi/ref/v1/instruments/details"}, {once.InfoPrices, "/openapi/trade/v1/infoprices/list"},
		} {
			answer, err := one.ask(t.Context(), pyjson.Obj("Uics", "211", "Time", "2026-11-24T07:00:00Z"))
			if err != nil || written(answer) != whole {
				t.Errorf("%s gave %s, %v", one.path, written(pyjson.ObjectOrNull(answer)), err)
			}
			if heard, _ := saxo.told(); len(heard) != i+1 || heard[i].Request != "GET "+one.path+"?Uics=211&Time=2026-11-24T07%3A00%3A00Z Bearer t" {
				t.Errorf("Saxo heard %v", heard)
			}
		}
	})
}

// What looks around is given each of Saxo's refusals at once: a limit that ran out is the trading services' to wait for.
func TestWhatIsAskedOnceIsNeverAskedAgain(t *testing.T) {
	full := map[string]string{"X-RateLimit-Session-Remaining": "0", "X-RateLimit-Session-Reset": "40"}
	for name, c := range map[string]struct {
		given scripted
		says  string // the kind of the error, and some of its words
	}{
		"nothing":               {scripted{Status: http.StatusOK}, ""},
		"a limit that ran out":  {scripted{Status: http.StatusTooManyRequests, Headers: full, Body: `{"Message": "slow down"}`}, KindRefused + " Saxo API Error (429): slow down"},
		"a login refused":       {scripted{Status: http.StatusUnauthorized}, KindLoginRefused + " API returned 401"},
		"an unknown instrument": {scripted{Status: http.StatusNotFound, Body: `{"ErrorCode": "NotFound", "Message": "no chart"}`}, KindRefused + " Saxo API Error (404): no chart"},
		"another address":       {scripted{Status: http.StatusFound}, KindRefused + " Saxo API Error (302)"},
		"no JSON":               {scripted{Status: http.StatusOK, Body: "<html>"}, KindFailed + " Unexpected request error"},
		"no object":             {scripted{Status: http.StatusOK, Body: "[1]"}, KindFailed + " Unexpected request error: 'list' object"},
		"a connection closed":   {scripted{Body: "closed"}, KindFailed + " Unexpected request error"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				saxo := &gateway{begun: time.Now(), script: []scripted{c.given}}
				defer saxo.close()
				log, said := newLines()
				answer, err := saxo.over(Options{Environment: Environment{API: "http://saxo/"}, Tokens: always("t"), Log: log}).Once().Charts(t.Context(), nil)
				got := ""
				if err != nil {
					got = Kind(err) + " " + err.Error()
				}
				if answer != nil || !strings.HasPrefix(got, c.says) || (c.says == "") != (err == nil) {
					t.Errorf("it gave %s, %q, and not %q", written(pyjson.ObjectOrNull(answer)), got, c.says)
				}
				if heard, _ := saxo.told(); len(heard) != 1 {
					t.Errorf("Saxo heard %v", heard)
				}
				if took := time.Since(saxo.begun); took > 0 {
					t.Errorf("it waited %v", took)
				}
				if lines := strings.Join(said(), "\n"); strings.Contains(lines, "ERROR") {
					t.Errorf("whoever asks says what is wrong: %s", lines)
				}
			})
		})
	}
}

// What is left of the session's limit is the trading services' too: the next question waits as theirs do.
func TestWhatIsAskedOnceWaitsWhenLittleIsLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		few := scripted{Status: http.StatusOK, Headers: map[string]string{"X-RateLimit-Session-Remaining": "1", "X-RateLimit-Session-Reset": "40"}, Body: "{}"}
		saxo := &gateway{begun: time.Now(), script: []scripted{few, few}}
		defer saxo.close()
		log, _ := newLines()
		once := saxo.over(Options{Environment: Environment{API: "http://saxo/"}, Tokens: always("t"), Log: log}).Once()
		if _, err := once.Charts(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		if _, err := once.Charts(t.Context(), nil); err != nil || time.Since(saxo.begun) < 40*time.Second {
			t.Errorf("asked again after %v: %v", time.Since(saxo.begun), err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := once.Charts(ctx, nil); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("its wait ended by %v", err)
		}
		if heard, _ := saxo.told(); len(heard) != 2 {
			t.Errorf("Saxo heard %v", heard)
		}
	})
}

func TestWhatMayNotBeAskedIsNotAskedOnce(t *testing.T) {
	refused := errors.New("no chart")
	log, _ := newLines()
	client := NewClient(Options{Environment: Environment{API: "http://saxo/"}, Tokens: always("t"), Log: log, Allowed: func(string, string) error { return refused }})
	if _, err := client.Once().Charts(t.Context(), nil); !errors.Is(err, refused) {
		t.Error(err)
	}
}
