package release

import (
	"context"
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

// switchTo has a container's service run in the other language: a switch of the port to Go, and the way back from it. It is
// recreated alone, under the guards of an apply. One that does not stay up, or is not seen at work, goes back to the language
// it had.
//
// It runs the newest release's version in that language, which a plan says nothing of while the container runs the other. A
// change of the newest release that waits for what it runs is applied first, on its own: two things changed at once could not
// be told apart. The way back to Python never waits for that: it is made on the image that the container runs.
//
// "backtests" in the place of a container is what the console makes its backtests and studies in.
func (h *host) switchTo(ctx context.Context, language, container string, e errand) (*pyjson.Object, error) {
	if container == backtestsName {
		return h.switchBacktests(ctx, language, e)
	}
	if !slices.Contains(watas(), container) {
		return nil, refusef("Not a container of WATA's: %s", container)
	}
	if language != deploy.Python && language != deploy.Go {
		return nil, refusef("Not a language of WATA's: %s (%s or %s)", language, deploy.Python, deploy.Go)
	}
	end, err := h.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer end()
	found, err := h.look(ctx)
	if err != nil {
		return nil, err
	}
	c := found.container(container)
	// The way back is there for one that stopped too: that may be why it is asked for.
	if c == nil || c.Image == "" || language == deploy.Go && !c.Running {
		return nil, refusef("%s does not run here", container)
	}
	if language == c.Runtime && language == c.Pinned {
		h.say(container + " runs " + language + " already")
		return pyjson.Obj("steps", []any{}), nil
	}
	after := imageFor(container, found.newest)
	waits, err := h.waits(ctx, found.newest, *c)
	if err != nil {
		return nil, err
	}
	if waits {
		if language == deploy.Go {
			return nil, refusef("%s changes %s, which waits for it: apply that first (watadeploy apply --services %s)",
				found.newest, container, container)
		}
		after = c.Image
	}
	m := &move{container: container, role: c.Role, state: waiting, before: c.Image, after: after, from: deploy.Go, to: language}
	if language == deploy.Go {
		m.from = deploy.Python
	}
	// Refused here, where the move would hold it back and write that down as one.
	missing, err := h.withoutGo(ctx, m)
	if err != nil {
		return nil, err
	}
	if missing != "" {
		return nil, refusal(missing)
	}
	if !e.force {
		if why := holding(container, c.Role, found.situation, found.holds); why != "" {
			return nil, refusef("%s is held back: %s", container, why)
		}
		accepted, said, err := h.docker.accepts(ctx, after, language)
		if err != nil {
			return nil, err
		}
		if !accepted {
			return nil, refusef("%s would not start on config.json in %s: %s", after, deploy.LanguageName(language), said)
		}
	}
	e.kind, e.version = "runtime", found.newest
	record, err := h.move(ctx, []*move{m}, e)
	if err != nil {
		return nil, err
	}
	return record, h.refresh(ctx)
}

// The console makes its backtests and studies in a language of their own, which it reads as it starts, and a third one is
// there for them: the Python's, each made again by the Go to be compared.
const (
	backtestsName = "backtests"
	both          = "both"
)

// switchBacktests has the console made again, alone and on the image it runs, to make its backtests in another language.
func (h *host) switchBacktests(ctx context.Context, language string, e errand) (*pyjson.Object, error) {
	if !slices.Contains([]string{deploy.Python, deploy.Go, both}, language) {
		return nil, refusef("Not a language of the backtests: %s (%s, %s or %s)", language, deploy.Python, deploy.Go, both)
	}
	end, err := h.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer end()
	found, err := h.look(ctx)
	if err != nil {
		return nil, err
	}
	c := found.container(console)
	if c == nil || c.Image == "" || !c.Running {
		return nil, refusef("%s, which makes the backtests, does not run here", console)
	}
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return nil, err
	}
	before := pinned.language(backtestsName)
	if language == before {
		h.say("The backtests are made in " + language + " already")
		return pyjson.Obj("steps", []any{}), nil
	}
	if language != deploy.Python {
		able, err := h.makesBacktestsInGo(ctx, c.Image)
		if err != nil {
			return nil, err
		}
		if !able {
			return nil, refusef("%s holds no Go program to make backtests with", c.Image)
		}
	}
	if !e.force {
		if why := holding(console, c.Role, found.situation, found.holds); why != "" {
			return nil, refusef("%s is held back: %s", console, why)
		}
	}
	e.kind, e.version = "runtime", found.newest
	record, err := h.move(ctx, []*move{{
		container: console, role: c.Role, state: waiting, before: c.Image, after: c.Image, backtestsFrom: before, backtestsTo: language,
	}}, e)
	if err != nil {
		return nil, err
	}
	return record, h.refresh(ctx)
}

// makesBacktestsInGo says whether an image holds the program for it.
func (h *host) makesBacktestsInGo(ctx context.Context, name string) (bool, error) {
	image, err := h.docker.image(ctx, name)
	if err != nil || image == nil {
		return false, err
	}
	manifest, err := h.manifest(ctx, image.Text("Id"))
	return slices.Contains(manifest.In("containers").In(console).List("files"), any("cmd/wata-backtest/main.go")), err
}

// waits says whether the newest release changes what a container runs, in the language it runs.
func (h *host) waits(ctx context.Context, newest string, c deploy.Container) (bool, error) {
	image, err := h.docker.image(ctx, ours+":"+newest)
	if err != nil {
		return false, err
	}
	manifest, err := h.manifest(ctx, image.Text("Id"))
	if err != nil {
		return false, err
	}
	c.Target, c.Pinned, c.Running = fingerprint(manifest, c.Name, c.Runtime), c.Runtime, true
	change, _ := c.Change()
	return change == deploy.Changed, nil
}

// running is the language that a container runs in, and its pin's. They differ only when a switch was cut short.
type running struct{ container, language, pinned string }

// languages are those of WATA's containers, the pin's for one that has no container.
func (h *host) languages(ctx context.Context) ([]running, error) {
	containers, err := h.docker.containers(ctx)
	if err != nil {
		return nil, err
	}
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return nil, err
	}
	var found []running
	for _, name := range watas() {
		one := running{name, pinned.language(name), pinned.language(name)}
		if made := containers.In(name); made != nil {
			one.language = languageOf(made)
		}
		found = append(found, one)
	}
	return found, nil
}

// rollback puts the containers of the last apply back on the images they ran before it, in the language they run now: a
// switch since then is undone by its own command, and never hides the release.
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
		if done := state(step.Text("state")); done != ready && done != notReady || step.Text("before") == "" ||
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
	var missing []string
	for _, c := range found.containers {
		if c.Kind == deploy.Infrastructure {
			continue
		}
		m := &move{container: c.Name, role: c.Role, state: waiting, before: pinned.image(c.Name), after: imageFor(c.Name, found.newest)}
		moves = append(moves, m)
		pinned.Set(imageVariable(c.Name), m.after)
	}
	pinned.Set(toolsVariable, ours+":"+found.newest)
	for _, m := range moves {
		why, err := h.withoutGo(ctx, m)
		if err != nil {
			return nil, err
		}
		if why != "" {
			missing = append(missing, m.container+": "+why)
		}
	}
	if len(missing) > 0 {
		return nil, refusal(strings.Join(missing, "; "))
	}
	inOrder(moves)
	record := pyjson.Obj("id", newID(), "kind", "full", "by", e.by, "force", e.force, "version", found.newest,
		"started_at", utcNow(), "steps", objects(moves), "done", false)
	if err := h.tell(ctx, news{applying: record}); err != nil {
		return nil, err
	}
	if record, err = h.close(ctx, record, moves, h.restartAll(ctx, record, moves, pinned)); err != nil {
		return nil, err
	}
	return record, h.refresh(ctx)
}

func (h *host) restartAll(ctx context.Context, record *pyjson.Object, moves []*move, pinned pins) error {
	version := record.Text("version")
	tell := func() error {
		record.Set("steps", objects(moves))
		return h.tell(ctx, news{applying: record})
	}
	if err := h.dump(ctx); err != nil {
		return err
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
