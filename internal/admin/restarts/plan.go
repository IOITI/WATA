package restarts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rabbit"
)

const (
	lookEvery   = 2 * time.Second
	runsWithin  = 180 * time.Second // from a restart asked until the container runs again
	worksWithin = 180 * time.Second // from then until the service is seen at work
	tellWithin  = 10 * time.Second
)

// console is this program's own service.
const console = "admin"

// state is how far the restart of a service has gone.
type state string

const (
	waiting    state = "waiting"
	restarting state = "restarting"
	starting   state = "starting"
	ready      state = "ready"
	failed     state = "failed"
	held       state = "held"
	skipped    state = "skipped"
)

// step is the restart of one service.
type step struct {
	service string
	state   state
	detail  *string
	started time.Time // once it runs again
}

// plan is the restart of several, as far as it has gone.
type plan struct {
	steps   []*step
	forced  bool
	by      string
	started time.Time
	done    bool
}

func (p *plan) object() *pyjson.Object {
	services, steps, names := make([]string, len(p.steps)), make([]*pyjson.Object, len(p.steps)), &pyjson.Object{}
	for i, one := range p.steps {
		services[i] = one.service
		steps[i] = pyjson.Obj("service", one.service, "state", string(one.state), "detail", pyjson.OrNull(one.detail))
		if !one.started.IsZero() {
			steps[i].Set("started_at", pytime.ISO(one.started))
		}
		names.Set(one.service, nameOf(one.service))
	}
	return pyjson.Obj(
		"services", services, "forced", p.forced, "by", p.by, "started_at", pytime.ISO(p.started), "steps", steps, "done", p.done,
		"names", names,
	)
}

// nameOf is a service's name, as the pages say it.
func nameOf(service string) string {
	for _, one := range catalog.Services() {
		if one.ID == service {
			return one.Name
		}
	}
	return service
}

// Restarter is what restarts the containers and says what each is doing: the control service.
type Restarter interface {
	Services(ctx context.Context, within time.Duration) ([]*pyjson.Object, error)
	Restart(ctx context.Context, service string) (*pyjson.Object, error)
}

// Seer is what says that a service is at work again: Work.
type Seer interface {
	before(service string) (line, error)
	seen(ctx context.Context, service string, started time.Time, before line) (atWorkAgain bool, said string, err error)
}

// Plans are the restarts the operator asks, one plan at a time. A plan takes one service at a time, and goes on once that one
// runs again and shows that it works, so that two are never stopped together. The guards are read again before each: they
// end a plan that is not forced. The console goes last, and its own restart ends the plan.
type Plans struct {
	Control   Restarter
	Work      Seer
	Situation func(ctx context.Context) (*deploy.Situation, error)
	Publish   func(kind string, data *pyjson.Object)
	// Notify says on Telegram that a plan stopped: whoever asked for it may have left the page. Nil for nobody.
	Notify func(ctx context.Context, text string) error
	Log    *slog.Logger

	mu     sync.Mutex
	latest *plan
	stop   context.CancelFunc // of the plan under way, nil without one
	ending sync.WaitGroup
}

// Busy says whether a plan is under way.
func (p *Plans) Busy() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stop != nil
}

// Latest is the plan under way, or the last there was; nil for none.
func (p *Plans) Latest() *pyjson.Object {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.latest == nil {
		return nil
	}
	return p.latest.object()
}

// Start begins a plan, and gives it as it begins.
func (p *Plans) Start(services []string, forced bool, by string) (*pyjson.Object, error) {
	wanted, err := deploy.Ordered(services)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stop != nil {
		return nil, errors.New("A restart is already under way: one at a time")
	}
	begun := &plan{forced: forced, by: by, started: pytime.Now()}
	for _, service := range wanted {
		begun.steps = append(begun.steps, &step{service: service, state: waiting})
	}
	ctx, stop := context.WithCancel(context.Background()) // it outlives the request that asks for it
	p.latest, p.stop = begun, stop
	p.ending.Go(func() {
		fault.Guard(p.Log, "A restart plan failed", func() { p.run(ctx, begun) })
		p.mu.Lock()
		defer p.mu.Unlock()
		begun.done = true
		p.stop()
		p.stop = nil
	})
	return begun.object(), nil
}

// Close leaves the plan under way where it is.
func (p *Plans) Close() {
	p.mu.Lock()
	if p.stop != nil {
		p.stop()
	}
	p.mu.Unlock()
	p.ending.Wait()
}

func (p *Plans) run(ctx context.Context, plan *plan) {
	for _, one := range plan.steps {
		goesOn := false
		err := fault.Try(func() (err error) { goesOn, err = p.restart(ctx, plan, one); return err })
		if ctx.Err() != nil {
			p.end(plan)
			return
		}
		if err != nil {
			p.turns(one, failed, new(wordsOf(err)))
			break
		}
		if !goesOn {
			break
		}
	}
	var stopped []string
	for _, one := range plan.steps {
		switch one.state {
		case waiting:
			p.turns(one, skipped, new("Not restarted: the plan stopped before it"))
		case failed, held:
			stopped = append(stopped, nameOf(one.service)+": "+*one.detail)
		}
	}
	p.end(plan)
	if len(stopped) == 0 || p.Notify == nil {
		return
	}
	telling, cancel := context.WithTimeout(ctx, tellWithin)
	defer cancel()
	if err := p.Notify(telling, "⚠️ WATA Admin: a restart stopped\n"+strings.Join(stopped, "\n")); err != nil {
		p.Log.Warn("Could not say on Telegram that a restart stopped: " + shown(err))
	}
}

// wordsOf is what an error says of itself, one of the database in Python's words.
func wordsOf(err error) string {
	if postgres.Failed(err) {
		_, words := postgres.Words(err)
		return words
	}
	return err.Error()
}

// shown is why RabbitMQ took no message, as Python shows the error.
func shown(err error) string {
	kind := rabbit.Kind(err)
	if kind == "TimeoutError" {
		return kind + "()"
	}
	return fmt.Sprintf("<%s: (%s,)>", kind, pytext.Repr(err.Error()))
}

func (p *Plans) end(plan *plan) {
	p.mu.Lock()
	plan.done = true
	p.mu.Unlock()
	p.publish(plan)
	steps := make([]string, len(plan.steps))
	for i, one := range plan.steps {
		steps[i] = fmt.Sprintf("('%s', '%s')", one.service, one.state)
	}
	p.Log.Info("Restart plan done: [" + strings.Join(steps, ", ") + "]")
}

// turns is a step gone further, which a page may be reading.
func (p *Plans) turns(one *step, into state, detail *string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	one.state, one.detail = into, detail
}

func (p *Plans) publish(plan *plan) {
	p.mu.Lock()
	said := plan.object()
	p.mu.Unlock()
	p.Publish("restart_plan", pyjson.Obj("plan", said))
}

// container is a service's, as the control service has it now.
func (p *Plans) container(ctx context.Context, service string) (*pyjson.Object, error) {
	all, err := p.Control.Services(ctx, 0)
	for _, one := range all {
		if one.Get("service") == service {
			return one, err
		}
	}
	return nil, err
}

// restart does one step, and says whether the plan goes on after it. An error ends the plan as a failure of that step.
func (p *Plans) restart(ctx context.Context, plan *plan, one *step) (goesOn bool, err error) {
	if !plan.forced {
		situation, err := p.Situation(ctx)
		if err != nil {
			return false, err
		}
		if why := situation.HoldsRestart(one.service); why != "" {
			p.turns(one, held, new("Held back: "+why))
			return false, nil
		}
	}
	was, err := p.container(ctx, one.service)
	if err != nil {
		return false, err
	}
	if was.Get("state") == "absent" {
		p.turns(one, skipped, new("Its container is not created: its compose profile is off"))
		return true, nil
	}
	before, err := p.Work.before(one.service)
	if err != nil {
		return false, err
	}
	p.turns(one, restarting, nil)
	p.publish(plan)
	asked, err := p.Control.Restart(ctx, one.service)
	if err != nil {
		return false, err
	}
	if one.service == console {
		p.turns(one, restarting, new("The admin restarts: sign in again in a few seconds"))
		return false, nil
	}
	started, err := p.runsAgain(ctx, one.service, was.Get("started_at"), asked.Get("requested_at"))
	if err != nil {
		return false, err
	}
	if started.IsZero() {
		p.turns(one, failed, new(fmt.Sprintf("Not running again %.0f s after the restart", runsWithin.Seconds())))
		return false, nil
	}
	p.mu.Lock()
	one.started = started
	p.mu.Unlock()
	p.turns(one, starting, nil)
	p.publish(plan)
	works, said, err := p.works(ctx, one.service, started, before)
	if err != nil {
		return false, err
	}
	if !works {
		p.turns(one, failed, new(fmt.Sprintf("Running again, but not at work after %.0f s: %s", worksWithin.Seconds(), said)))
		return false, nil
	}
	p.turns(one, ready, &said)
	p.publish(plan)
	return true, nil
}

// runsAgain waits for the container to have a new start, and gives it; the zero moment when it has none in time.
func (p *Plans) runsAgain(ctx context.Context, service string, before, requested any) (time.Time, error) {
	for until := time.Now().Add(runsWithin); time.Now().Before(until); {
		if err := pause(ctx); err != nil {
			return time.Time{}, err
		}
		now, err := p.container(ctx, service)
		if err != nil {
			continue
		}
		// What became of this restart, and not of one asked before.
		if last := now.In("last_restart"); last.Get("ok") == false && pyjson.Equal(last.Get("requested_at"), requested) {
			return time.Time{}, errors.New("Docker did not restart it: " + pytext.Str(last.Get("detail")))
		}
		if pyjson.Truthy(now.Get("running")) && !pyjson.Equal(now.Get("started_at"), before) && !pyjson.Truthy(now.Get("restarting")) {
			started, _ := deploy.Moment(now.Text("started_at"))
			return started, nil
		}
	}
	return time.Time{}, nil
}

// works waits for a service that runs again to be seen at work, and gives what says so, or what was missing at the last look.
func (p *Plans) works(ctx context.Context, service string, started time.Time, before line) (is bool, said string, err error) {
	said = "Not checked"
	for until := time.Now().Add(worksWithin); time.Now().Before(until); {
		var unread error
		if is, said, unread = p.Work.seen(ctx, service, started, before); unread != nil {
			is, said = false, wordsOf(unread)
		}
		if is {
			return true, said, nil
		}
		if err := pause(ctx); err != nil {
			return false, said, err
		}
	}
	return false, said, nil
}

func pause(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(lookEvery):
		return nil
	}
}
