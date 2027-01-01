package release

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// state is what has become of a move.
type state string

const (
	waiting    state = "waiting"
	recreating state = "recreating"
	starting   state = "starting"
	ready      state = "ready"
	notReady   state = "not_ready"
	failed     state = "failed"
	rolledBack state = "rolled_back"
	heldBack   state = "held"
	skipped    state = "skipped"
)

// move is one container moved from an image to another, and what became of it.
type move struct {
	container, role string
	before, after   string // images; before is "" when nothing says which

	state   state
	detail  string
	started time.Time
}

func (m *move) object() *pyjson.Object {
	said := pyjson.Obj("container", m.container, "role", m.role, "before", pyjson.TextOrNull(m.before), "after", m.after,
		"state", string(m.state), "detail", pyjson.TextOrNull(m.detail), "started_at", nil)
	if !m.started.IsZero() {
		said.Set("started_at", pytime.ISO(m.started))
	}
	return said
}

func objects(moves []*move) []*pyjson.Object {
	all := make([]*pyjson.Object, len(moves))
	for i, m := range moves {
		all[i] = m.object()
	}
	return all
}

// inOrder sorts moves as they are made: the backups first, then what the others call, the console last.
func inOrder(moves []*move) {
	rank := func(m *move) int {
		if m.role == backupsRole {
			return -1
		}
		if at := slices.Index(deploy.Order, m.role); at >= 0 {
			return at
		}
		return len(deploy.Order)
	}
	slices.SortStableFunc(moves, func(a, b *move) int { return rank(a) - rank(b) })
}

// errand is why containers are moved, and how.
type errand struct {
	kind    string // apply, rollback or full
	by      string
	request string // the console's, "" for none
	version string // the release whose compose files make them
	force   bool
	dump    bool // the database first
}

func newID() string {
	id := make([]byte, 8)
	_, _ = rand.Read(id) // which never fails
	return hex.EncodeToString(id)
}

func utcNow() string { return pytime.ISOSeconds(time.Now().UTC()) }

// move makes each container again as its move says, one after the other, and gives the record of it. What holds a container
// back is read again before each, unless it is forced.
//
// One that does not stay up goes back to its image of before, and the rest waits. One that runs without being seen at work
// stops the rest too, and stays.
func (h *host) move(ctx context.Context, moves []*move, e errand) (*pyjson.Object, error) {
	if err := h.allFitSeveral(moves); err != nil {
		return nil, err
	}
	record := pyjson.Obj("id", newID(), "kind", e.kind, "by", e.by, "force", e.force, "version", e.version,
		"request", pyjson.TextOrNull(e.request), "started_at", utcNow(), "steps", objects(moves), "done", false)
	tell := func() error {
		record.Set("steps", objects(moves))
		return h.tell(ctx, news{applying: record})
	}
	if err := tell(); err != nil {
		return nil, err
	}
	return h.close(ctx, record, moves, h.moveEach(ctx, moves, e, tell))
}

// close ends the record of what was done to some containers, whatever became of it, and writes it down.
func (h *host) close(ctx context.Context, record *pyjson.Object, moves []*move, ended error) (*pyjson.Object, error) {
	if ended != nil {
		record.Set("error", whyEnded(ended))
	}
	record.Set("done", true).Set("finished_at", utcNow()).Set("steps", over(objects(moves)))
	if err := h.remember(record); err != nil {
		return nil, err
	}
	if err := h.tell(ctx, news{over: true, last: record}); err != nil {
		return nil, err
	}
	return record, ended
}

// over are the steps of a record that is over: one that was being moved then was not seen at work.
func over(steps []*pyjson.Object) []*pyjson.Object {
	for i, step := range steps {
		switch state(step.Text("state")) {
		case recreating, starting:
			steps[i] = step.Clone().Set("state", string(notReady)).Set("detail", "being moved when the command ended")
		case waiting:
			steps[i] = step.Clone().Set("state", string(skipped)).Set("detail", notApplied)
		case ready, notReady, failed, rolledBack, heldBack, skipped:
		}
	}
	return steps
}

const notApplied = "not applied: the apply stopped before it"

// whyEnded says what ended an apply before it was done.
func whyEnded(err error) string {
	switch {
	case isRefusal(err):
		return err.Error()
	case errors.Is(err, context.Canceled):
		return "cut short: stopped by hand"
	}
	return "cut short: " + kindOf(err)
}

func isRefusal(err error) bool {
	var refused refusal
	return errors.As(err, &refused)
}

// kindOf is the class Python has for an error that is no refusal, which the history and the console name it by.
func kindOf(err error) string {
	kind, _ := pytext.OSErrorKind(err)
	crash, syntax := (*deploy.Crash)(nil), (*pyjson.SyntaxError)(nil)
	switch {
	case kind != "":
		return kind
	case errors.As(err, &crash):
		return crash.Kind
	case errors.As(err, &syntax):
		return "JSONDecodeError"
	case errors.Is(err, pyjson.ErrTooDeep):
		return "RecursionError"
	}
	return "ValueError"
}

func (h *host) moveEach(ctx context.Context, moves []*move, e errand, tell func() error) error {
	if e.dump && len(moves) > 0 {
		if err := h.dump(ctx, e.kind); err != nil {
			return err
		}
	}
	for i, m := range moves {
		held, err := h.heldNow(ctx, m, e.force)
		if err != nil {
			return err
		}
		if held {
			if err := tell(); err != nil {
				return err
			}
			continue
		}
		atWork, err := h.moveOne(ctx, m, e.version, tell)
		if err != nil {
			return err
		}
		if !atWork {
			for _, left := range moves[i+1:] {
				if left.state == waiting {
					left.state, left.detail = skipped, notApplied
				}
			}
			break
		}
	}
	return nil
}

// heldNow says whether a container cannot be moved now, and says why in its move.
func (h *host) heldNow(ctx context.Context, m *move, force bool) (bool, error) {
	if force {
		return false, nil
	}
	now := h.clock.now()
	running, err := h.docker.containers(ctx)
	if err != nil {
		return false, err
	}
	situation, holds, err := h.situation(ctx, now, running)
	if err != nil {
		return false, err
	}
	why := holding(m.container, m.role, situation, holds)
	if why != "" {
		m.state, m.detail = heldBack, "Held back: "+why
		h.say(m.container + ": held back (" + why + ")")
	}
	return why != "", nil
}

// holding is what holds a container back, "" for nothing.
func holding(container, role string, situation *deploy.Situation, holds map[string]string) string {
	if slices.Contains(deploy.Order, role) {
		if why := situation.HoldsDeploy(role); why != "" {
			return why
		}
	}
	return holds[container]
}

// pin says which image a container runs from its next start on.
func (h *host) pin(container, image string) error {
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return err
	}
	pinned.Set(imageVariable(container), image)
	return pinned.write(h.at.pins())
}

// moveOne makes one container again as its move says, and says whether it is at work. It is put back when it must be.
func (h *host) moveOne(ctx context.Context, m *move, version string, tell func() error) (bool, error) {
	found, err := h.docker.container(ctx, m.container)
	if err != nil {
		return false, err
	}
	previous, before := found.In("State").Text("StartedAt"), ""
	if m.role == "scheduler" {
		before = h.schedulerLine()
	}
	m.state = recreating
	if err := tell(); err != nil {
		return false, err
	}
	h.say(m.container + ": " + orDash(m.before) + " → " + m.after)
	if err := h.pin(m.container, m.after); err != nil {
		return false, err
	}
	started, detail, err := h.again(ctx, version, m.container, previous)
	if err != nil {
		return false, err
	}
	if started.IsZero() {
		m.state, m.detail = failed, detail
		if err := tell(); err != nil {
			return false, err
		}
		return false, h.putBack(ctx, m, version)
	}
	m.state, m.started = starting, started
	if err := tell(); err != nil {
		return false, err
	}
	atWork, detail, err := h.untilReady(ctx, m, started, before)
	if err != nil {
		return false, err
	}
	if !atWork {
		m.state = notReady
		m.detail = fmt.Sprintf("running on %s, not seen at work within %.0f s: %s", m.after, readyWithin.Seconds(), detail)
		h.say(m.container + ": " + m.detail)
		return false, nil
	}
	m.state, m.detail = ready, detail
	h.say(m.container + ": at work (" + detail + ")")
	return true, tell()
}

// again makes one container again, alone, on what its pin names, even where compose would see nothing to change, and waits for
// it to stay up. One that cannot be made has no start, and Docker's word for why.
func (h *host) again(ctx context.Context, version, container, previous string) (time.Time, string, error) {
	_, err := h.docker.compose(ctx, version, nil, command{
		words: []string{"up", "-d", "--no-deps", "--force-recreate", "--pull", "never", container}, within: 5 * time.Minute,
	})
	switch {
	case isRefusal(err):
		return time.Time{}, err.Error(), nil
	case err != nil:
		return time.Time{}, "", err
	}
	return h.untilRunning(ctx, container, previous)
}

// putBack puts a container that did not stay up on its new image back on the one before. Ctrl+C may be why it is put back, and
// only another one ends it.
func (h *host) putBack(ctx context.Context, m *move, version string) error {
	if m.before == "" {
		return nil
	}
	ctx, stop := interruptible(context.WithoutCancel(ctx))
	defer stop()
	if err := h.pin(m.container, m.before); err != nil {
		return err
	}
	h.say(m.container + ": back to " + m.before)
	started, detail, err := h.again(ctx, version, m.container, "")
	if err != nil {
		return err
	}
	m.state = rolledBack
	m.detail += "; back on " + m.before
	if started.IsZero() {
		m.detail += ", which " + detail + " either"
	}
	return nil
}

// dump has the database dumped before anything is made again (deploy/pg_backup.sh). Where it cannot be, nothing is made again:
// what a release does to the database, no rollback undoes. kind is the command that asks: with --no-dump, it does without.
func (h *host) dump(ctx context.Context, kind string) error {
	running, err := h.docker.containers(ctx)
	if err != nil {
		return err
	}
	if !running.Has(backups) {
		h.say("No dump: the backups' container is not running")
		return nil
	}
	if waits, err := h.waits(); err != nil || waits {
		h.say("No dump: the server that leads makes them")
		return err
	}
	h.say("Dumping the database first")
	_, err = h.docker.do(ctx, command{words: []string{"exec", backups, "sh", "/pg_backup.sh", "now"}, within: 15 * time.Minute})
	if isRefusal(err) {
		return refusef("Nothing was replaced: the database could not be copied first (on the server, watadeploy %s --no-dump does without): %s",
			kind, err)
	}
	return err
}
