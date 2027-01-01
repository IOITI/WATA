package release

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
)

// apply recreates what the newest release changed and may go now. What waits waits for the next one.
func (h *host) apply(ctx context.Context, w wanted, e errand) (*pyjson.Object, error) {
	end, err := h.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer end()
	found, steps, err := h.plan(ctx, w)
	if err != nil {
		return nil, err
	}
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return nil, err
	}
	var moves []*move
	for _, step := range steps {
		if step.When == deploy.Now {
			moves = append(moves, &move{
				container: step.Container, role: step.Role, state: waiting,
				before: pinned.image(step.Container), after: imageFor(step.Container, found.newest),
			})
		}
		h.say(step.String())
	}
	if len(moves) == 0 {
		return pyjson.Obj("steps", []any{}, "plan", deploy.Summary(steps)), h.tell(ctx, news{facts: found, steps: steps})
	}
	e.kind, e.version, e.force = "apply", found.newest, w.force
	record, err := h.move(ctx, moves, e)
	if err != nil {
		return nil, err
	}
	return record, h.refresh(ctx)
}

// rollback puts the containers of the last apply, or of the last full restart, back on the images they ran before it.
func (h *host) rollback(ctx context.Context, containers []string, e errand) (*pyjson.Object, error) {
	end, err := h.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer end()
	past, err := h.past(200)
	if err != nil {
		return nil, err
	}
	var last *pyjson.Object
	for _, record := range past {
		if kind := record.Text("kind"); kind == "apply" || kind == "full" {
			last = record
		}
	}
	if last == nil {
		return nil, refusal("No apply to undo")
	}
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return nil, err
	}
	var moves []*move
	var moved []string
	for _, step := range last.Objects("steps") {
		container := step.Text("container")
		// failed: a full restart leaves it down on its new image, which nothing puts back before this.
		if !slices.Contains([]state{ready, notReady, failed}, state(step.Text("state"))) || step.Text("before") == "" ||
			containers != nil && !slices.Contains(containers, container) {
			continue
		}
		moved = append(moved, container)
		m := &move{container: container, role: step.Text("role"), state: waiting, before: step.Text("after"), after: step.Text("before")}
		if pinned.Has(imageVariable(container)) {
			m.before = pinned.image(container)
		}
		if m.before != m.after { // undone already: not restarted for nothing
			moves = append(moves, m)
		}
	}
	missing := slices.DeleteFunc(slices.Clone(containers), func(name string) bool { return slices.Contains(moved, name) })
	slices.Sort(missing)
	switch {
	case len(missing) > 0:
		return nil, refusef("Not moved by the last apply: %s", strings.Join(slices.Compact(missing), ", "))
	case len(moved) == 0:
		return nil, refusal("The last apply moved no container: there is nothing to undo")
	case len(moves) == 0:
		return nil, refusal("The last apply is undone already: each container is on its image of before")
	}
	inOrder(moves)
	e.kind, e.dump = "rollback", false
	if e.version, err = h.at.newest(); err != nil {
		return nil, err
	}
	return h.move(ctx, moves, e)
}

// full stops every container and starts it again, WATA's on the newest release. It is for a change of the infrastructure
// (Traefik, PostgreSQL, RabbitMQ), at a closed market.
func (h *host) full(ctx context.Context, e errand) (*pyjson.Object, error) {
	end, err := h.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer end()
	found, err := h.look(ctx)
	if err != nil {
		return nil, err
	}
	if !e.force {
		reasons := []string{found.situation.HoldsDeploy("trader")}
		for _, c := range found.containers {
			if slices.Contains(deploy.Order, c.Role) {
				reasons = append(reasons, found.situation.HoldsDeploy(c.Role))
			}
		}
		reasons = slices.DeleteFunc(reasons, func(why string) bool { return why == "" })
		slices.Sort(reasons)
		if len(reasons) > 0 {
			return nil, refusef("Held back: %s", strings.Join(slices.Compact(reasons), "; "))
		}
	}
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return nil, err
	}
	var moves []*move
	for _, c := range found.containers {
		if c.Kind == deploy.Infrastructure {
			continue
		}
		m := &move{container: c.Name, role: c.Role, state: waiting, before: pinned.image(c.Name), after: imageFor(c.Name, found.newest)}
		moves = append(moves, m)
		pinned.Set(imageVariable(c.Name), m.after)
	}
	pinned.Set(toolsVariable, ours+":"+found.newest)
	inOrder(moves)
	if err := h.allFitSeveral(moves); err != nil {
		return nil, err
	}
	record := pyjson.Obj("id", newID(), "kind", "full", "by", e.by, "force", e.force, "version", found.newest,
		"started_at", utcNow(), "steps", objects(moves), "done", false)
	if err := h.tell(ctx, news{applying: record}); err != nil {
		return nil, err
	}
	if record, err = h.close(ctx, record, moves, h.restartAll(ctx, record, moves, pinned, e.dump)); err != nil {
		return nil, err
	}
	return record, h.refresh(ctx)
}

func (h *host) restartAll(ctx context.Context, record *pyjson.Object, moves []*move, pinned pins, dump bool) (ended error) {
	version := record.Text("version")
	tell := func() error {
		record.Set("steps", objects(moves))
		return h.tell(ctx, news{applying: record})
	}
	if dump {
		if err := h.dump(ctx, "full"); err != nil {
			return err
		}
	}
	stopped := h.stoppedByHand()
	wrong := h.tellsAgent(ctx, "rests")
	if wrong != nil && stopped { // it stays so
		return wrong
	}
	// Whatever becomes of it, cut short by hand among others, and be it as the agent was told: left as it is told, no other
	// server would ever take over.
	defer func() {
		limited, end := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer end()
		ended = errors.Join(ended, h.tellsAgent(limited, "resumes"))
	}()
	if wrong != nil {
		return wrong
	}
	if err := pinned.write(h.at.pins()); err != nil {
		return err
	}
	for _, m := range moves {
		m.state = starting
	}
	if err := tell(); err != nil {
		return err
	}
	h.say("Stopping every container")
	if _, err := h.docker.compose(ctx, version, nil, command{words: []string{"down"}, within: 10 * time.Minute}); err != nil {
		return err
	}
	h.say("Starting every container, WATA's on " + version)
	up := command{words: []string{"up", "-d", "--pull", "never"}, within: 15 * time.Minute}
	if _, err := h.docker.compose(ctx, version, nil, up); err != nil {
		return err
	}
	for _, m := range moves {
		started, detail, err := h.untilRunning(ctx, m.container, "")
		if err != nil {
			return err
		}
		if started.IsZero() {
			m.state, m.detail = failed, detail
			continue
		}
		m.started = started
		atWork, detail, err := h.untilReady(ctx, m, started, "")
		if err != nil {
			return err
		}
		if m.state, m.detail = notReady, detail; atWork {
			m.state = ready
		}
		h.say(fmt.Sprintf("%s: %s (%s)", m.container, m.state, detail))
		if err := tell(); err != nil {
			return err
		}
	}
	return nil
}
