package restarts

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// scene is a control service over containers made up, and what says that each service is at work again, as told in advance.
type scene struct {
	told      *pyjson.Object
	restarted []string
	looks     map[string]int // at a container since its restart
	works     map[string]int // at whether a service works
	guards    int
}

func newScene(told *pyjson.Object) *scene {
	return &scene{told: told, looks: map[string]int{}, works: map[string]int{}}
}

func (s *scene) of(service string) *pyjson.Object { return s.told.In("services").In(service) }

// state is a container's as it is now, nil when the control service does not say it.
func (s *scene) state(service string) *pyjson.Object {
	state := s.of(service).In("before")
	if !slices.Contains(s.restarted, service) {
		return state
	}
	for _, one := range s.of(service).List("after") {
		pair := one.([]any)
		if from, _ := pyjson.Whole(pair[0]); int64(s.looks[service]) >= from {
			state, _ = pair[1].(*pyjson.Object)
		}
	}
	return state
}

func (s *scene) Services(context.Context, time.Duration) ([]*pyjson.Object, error) {
	if len(s.restarted) > 0 {
		current := s.restarted[len(s.restarted)-1]
		s.looks[current]++
		for _, look := range s.of(current).List("silent") {
			if n, _ := pyjson.Whole(look); int64(s.looks[current]) == n {
				return nil, errors.New("control service: ConnectError")
			}
		}
	}
	var all []*pyjson.Object
	for service := range s.told.In("services").All() {
		if state := s.state(service); state != nil {
			all = append(all, state.Clone().Set("service", service))
		}
	}
	return all, nil
}

func (s *scene) Restart(_ context.Context, service string) (*pyjson.Object, error) {
	if refused := s.of(service).Text("refused"); refused != "" {
		return nil, errors.New(refused)
	}
	s.restarted = append(s.restarted, service)
	return pyjson.Obj("service", service, "requested_at", fmt.Sprintf("2026-10-30T08:%02d:00+00:00", len(s.restarted))), nil
}

func (s *scene) before(string) (line, error) { return line{which: -1}, nil }

func (s *scene) seen(_ context.Context, service string, started time.Time, _ line) (bool, string, error) {
	told := s.of(service).List("work")
	look := told[min(s.works[service], len(told)-1)].([]any)
	s.works[service]++
	is, known := look[0].(bool)
	if !known {
		return false, "", errors.New(look[1].(string))
	}
	return is, look[1].(string) + " since " + pytime.ISO(started), nil
}

func (s *scene) situation(context.Context) (*deploy.Situation, error) {
	told := s.told.List("guards")
	now, is := told[min(s.guards, len(told)-1)].(*pyjson.Object)
	s.guards++
	if !is {
		return nil, deploy.NoObject([]any{})
	}
	found := &deploy.Situation{MarketOpen: now.Get("market_open") == true, PositionsOpen: new(int)}
	if open, known := pyjson.Whole(now.Get("positions_open")); known {
		*found.PositionsOpen = int(open)
	} else if now.Has("positions_open") {
		found.PositionsOpen = nil
	}
	return found, nil
}

// heard is what a plan tells: the pages, Telegram and the log.
type heard struct {
	mu            sync.Mutex
	events, texts []string
	log           bytes.Buffer
}

func (h *heard) publish(kind string, data *pyjson.Object) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, string(pyjson.MustMarshal([]any{kind, data.In("plan").Set("started_at", "<now>")}, pyjson.Style{})))
}

func (h *heard) notify(_ context.Context, text string) error {
	h.texts = append(h.texts, text)
	return nil
}

func (h *heard) lines() []string {
	var lines []string
	for line := range strings.Lines(h.log.String()) {
		lines = append(lines, strings.TrimSpace(line))
	}
	return lines
}

// plans are those of a scene, and what they tell.
func (s *scene) plans() (*Plans, *heard) {
	h := &heard{}
	plain := func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}
	return &Plans{
		Control: s, Work: s, Situation: s.situation, Publish: h.publish, Notify: h.notify,
		Log: slog.New(slog.NewTextHandler(&h.log, &slog.HandlerOptions{ReplaceAttr: plain})),
	}, h
}

func TestAPlanGoesAsTheConsoles(t *testing.T) {
	reference.Each(t, "plans", func(c struct {
		Chosen    []string        `json:"chosen"`
		Forced    bool            `json:"forced"`
		Scene     string          `json:"scene"`
		Begun     string          `json:"begun"`
		Events    []string        `json:"events"`
		Told      []string        `json:"told"`
		Lines     []string        `json:"lines"`
		Restarted []string        `json:"restarted"`
		Seconds   reference.Float `json:"seconds"`
	}) (wrong error) {
		synctest.Test(t, func(t *testing.T) {
			scene := newScene(object(t, c.Scene))
			plans, h := scene.plans()
			start := time.Now()
			begun, err := plans.Start(c.Chosen, c.Forced, "10.8.0.2")
			if err != nil {
				t.Fatal(err)
			}
			plans.ending.Wait()
			lines := h.lines()
			for i, line := range lines {
				level, said, _ := strings.Cut(strings.TrimPrefix(line, "level="), " msg=")
				lines[i] = strings.Replace(level, "WARN", "WARNING", 1) + " " + strings.Trim(said, `"`)
			}
			switch got := string(pyjson.MustMarshal(begun.Set("started_at", "<now>"), pyjson.Style{})); {
			case got != c.Begun:
				wrong = reference.Different("the plan begun", got, c.Begun)
			case !slices.Equal(h.events, c.Events):
				wrong = reference.Different("what the pages are told of "+c.Scene, strings.Join(h.events, "\n"), strings.Join(c.Events, "\n"))
			case !slices.Equal(h.texts, c.Told):
				wrong = reference.Different("what Telegram is told", h.texts, c.Told)
			case !slices.Equal(lines, c.Lines):
				wrong = reference.Different("the log", lines, c.Lines)
			case !slices.Equal(scene.restarted, c.Restarted):
				wrong = reference.Different("what was restarted", scene.restarted, c.Restarted)
			case time.Since(start).Seconds() != float64(c.Seconds):
				wrong = reference.Different("the seconds it took by "+c.Scene, time.Since(start).Seconds(), float64(c.Seconds))
			}
		})
		return wrong
	})
}

// calm is a scene where every service asked runs again and works at once.
func calm(services ...string) *scene {
	told := &pyjson.Object{}
	for i, service := range services {
		before := pyjson.Obj("state", "running", "running", true, "started_at", "2026-10-24T07:00:00Z")
		again := before.Clone().Set("started_at", fmt.Sprintf("2026-10-24T08:%02d:00.5Z", i+1))
		told.Set(service, pyjson.Obj("before", before, "after", []any{[]any{1, again}}, "work", []any{[]any{true, "Beating again"}}))
	}
	return newScene(pyjson.Obj("services", told, "guards", []any{&pyjson.Object{}}))
}

func states(plan *pyjson.Object) string {
	var said []string
	for _, step := range plan.Get("steps").([]*pyjson.Object) {
		said = append(said, step.Text("service")+" "+step.Text("state"))
	}
	return strings.Join(said, ", ")
}

func TestOnePlanAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plans, _ := calm("telegram", "trader").plans()
		if plans.Latest() != nil || plans.Busy() {
			t.Error("a plan before any was asked")
		}
		if _, err := plans.Start([]string{"postgres"}, false, ""); err == nil || err.Error() != "Not WATA services: postgres" || plans.Busy() {
			t.Errorf("another's service gives %v", err)
		}
		begun, err := plans.Start([]string{"telegram"}, false, "")
		if err != nil || !plans.Busy() {
			t.Fatalf("not begun: %v", err)
		}
		_, err = plans.Start([]string{"trader"}, false, "")
		refused(t, err, "A restart is already under way: one at a time")
		plans.ending.Wait()
		if plans.Busy() || states(plans.Latest()) != "telegram ready" || states(begun) != "telegram waiting" {
			t.Errorf("begun with %s, ended with %s", states(begun), states(plans.Latest()))
		}
		if _, err := plans.Start([]string{"trader"}, false, ""); err != nil {
			t.Errorf("the next is refused: %v", err)
		}
		plans.ending.Wait()
	})
}

func TestAConsoleThatStopsLeavesItsPlanWhereItIs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := calm("telegram", "trader")
		s.of("telegram").Set("after", []any{}) // it never runs again
		plans, h := s.plans()
		if _, err := plans.Start([]string{"trader", "telegram"}, false, ""); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Second)
		plans.Close()
		if got := states(plans.Latest()); got != "telegram restarting, trader waiting" || plans.Latest().Get("done") != true {
			t.Errorf("it is left with %s", got)
		}
		if len(h.texts) > 0 || !strings.Contains(h.log.String(), "[('telegram', 'restarting'), ('trader', 'waiting')]") {
			t.Errorf("Telegram is told %q, the log %q", h.texts, h.log.String())
		}
		if !slices.Equal(s.restarted, []string{"telegram"}) {
			t.Errorf("restarted after its end: %v", s.restarted)
		}
		plans.Close() // twice is once
	})
}

func TestAFaultInAStepEndsThePlanAsItsFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plans, h := calm("telegram", "trader").plans()
		plans.Situation = func(context.Context) (*deploy.Situation, error) { panic("no such guard") }
		if _, err := plans.Start([]string{"telegram", "trader"}, false, ""); err != nil {
			t.Fatal(err)
		}
		plans.ending.Wait()
		if got := states(plans.Latest()); got != "telegram failed, trader skipped" || plans.Busy() || len(h.texts) != 1 ||
			!strings.Contains(h.texts[0], "no such guard") {
			t.Errorf("it ends with %s, and Telegram is told %q", got, h.texts)
		}
		plans.Publish = func(string, *pyjson.Object) { panic("no page") }
		if _, err := plans.Start([]string{"trader"}, true, ""); err != nil {
			t.Fatal(err)
		}
		plans.ending.Wait()
		if plans.Busy() {
			t.Error("no other plan can be asked for after a fault")
		}
	})
}

func TestATelegramThatNeverAnswersHoldsNoPlan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := calm("trader")
		s.of("trader").Set("refused", "lately")
		plans, h := s.plans()
		plans.Notify = func(ctx context.Context, _ string) error {
			<-ctx.Done()
			return fmt.Errorf("telegram: %w", ctx.Err())
		}
		start := time.Now()
		if _, err := plans.Start([]string{"trader"}, true, ""); err != nil {
			t.Fatal(err)
		}
		time.Sleep(tellWithin - time.Millisecond)
		if !plans.Busy() || plans.Latest().Get("done") != true {
			t.Error("done and still telling, it is under way until it is told")
		}
		plans.ending.Wait()
		if took := time.Since(start); took != tellWithin || !strings.Contains(h.log.String(), "Could not say on Telegram that a restart stopped: TimeoutError()") {
			t.Errorf("given up on after %s, with %q", took, h.log.String())
		}
		plans.Notify = func(context.Context, string) error { return errors.New("refused") }
		if _, err := plans.Start([]string{"trader"}, true, ""); err != nil {
			t.Fatal(err)
		}
		plans.ending.Wait()
		if !strings.Contains(h.log.String(), "a restart stopped: <AMQPConnectionError: ('refused',)>") {
			t.Errorf("the log says %q", h.log.String())
		}
		plans.Notify = nil // no Telegram at all
		if _, err := plans.Start([]string{"trader"}, true, ""); err != nil {
			t.Fatal(err)
		}
		plans.ending.Wait()
	})
}

func TestThePagesMayReadAPlanWhileItGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plans, h := calm("web_server", "telegram", "trader").plans()
		begun, err := plans.Start([]string{"web_server", "telegram", "trader"}, false, "")
		if err != nil {
			t.Fatal(err)
		}
		var readers sync.WaitGroup
		for range 4 {
			readers.Go(func() {
				for plans.Busy() {
					pyjson.MustMarshal(plans.Latest(), pyjson.Style{})
					time.Sleep(time.Second)
				}
			})
		}
		readers.Wait()
		plans.ending.Wait()
		if states(begun) != "web_server waiting, telegram waiting, trader waiting" || len(h.events) != 10 {
			t.Errorf("what was given as it began has moved to %s, over %d events", states(begun), len(h.events))
		}
	})
}
