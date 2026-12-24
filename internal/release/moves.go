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

// move is one container moved from an image to another, or from a language to the other, and what became of it.
type move struct {
	container, role string
	before, after   string // images; before is "" when nothing says which
	from, to        string // languages, both "" for one that keeps its own
	// The same of what the console makes its backtests and studies in.
	backtestsFrom, backtestsTo string

	state   state
	detail  string
	started time.Time
}

func (m *move) object() *pyjson.Object {
	said := pyjson.Obj("container", m.container, "role", m.role, "before", orNull(m.before), "after", m.after,
		"state", string(m.state), "detail", orNull(m.detail), "started_at", nil)
	if !m.started.IsZero() {
		said.Set("started_at", pytime.ISO(m.started))
	}
	if m.to != "" {
		said.Set("runtime_before", m.from).Set("runtime_after", m.to)
	}
	if m.backtestsTo != "" {
		said.Set("backtests_before", m.backtestsFrom).Set("backtests_after", m.backtestsTo)
	}
	return said
}

func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func objects(moves []*move) []*pyjson.Object {
	all := make([]*pyjson.Object, len(moves))
	for i, m := range moves {
		all[i] = m.object()
	}
	return all
}

// String is what moves, for a person.
func (m *move) String() string {
	switch {
	case m.to != "" && m.before != m.after:
		return fmt.Sprintf("%s → %s (%s → %s)", m.from, m.to, pytext.Str(orNull(m.before)), m.after)
	case m.to != "":
		return fmt.Sprintf("%s → %s on %s", m.from, m.to, m.after)
	case m.backtestsTo != "":
		return fmt.Sprintf("its backtests %s → %s, on %s", m.backtestsFrom, m.backtestsTo, m.after)
	}
	return orDash(m.before) + " → " + m.after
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
	kind    string // apply, rollback, full or runtime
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
// stops the rest too, and stays, unless its language changed: it then goes back to the one it was at work in, and so does
// one cut short.
func (h *host) move(ctx context.Context, moves []*move, e errand) (*pyjson.Object, error) {
	record := pyjson.Obj("id", newID(), "kind", e.kind, "by", e.by, "force", e.force, "version", e.version,
		"request", orNull(e.request), "started_at", utcNow(), "steps", objects(moves), "done", false)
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
		if err := h.dump(ctx); err != nil {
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
			if m.to != "" && (m.state == recreating || m.state == starting) {
				// Cut short with a language on trial, by Ctrl+C or by a disk that is full: it is not left so.
				m.detail = "cut short before it was seen at work"
				if err := h.putBack(ctx, m, e.version); err != nil {
					return err
				}
				h.say(m.container + ": " + m.detail)
			}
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

// heldNow says whether a container cannot be moved as asked, or not now, and says why in its move.
func (h *host) heldNow(ctx context.Context, m *move, force bool) (bool, error) {
	missing, err := h.withoutGo(ctx, m)
	if err != nil {
		return false, err
	}
	if missing != "" {
		m.state, m.detail = heldBack, missing
		h.say(m.container + ": " + missing)
		return true, nil
	}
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

// withoutGo is why a container cannot be moved so: it is to run Go, and the image holds no Go version of it. "" when it can.
func (h *host) withoutGo(ctx context.Context, m *move) (string, error) {
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return "", err
	}
	language := m.to
	if language == "" {
		language = pinned.language(m.container)
	}
	if language == deploy.Python {
		return "", nil
	}
	image, err := h.docker.image(ctx, m.after)
	if err != nil {
		return "", err
	}
	if image != nil {
		manifest, err := h.manifest(ctx, image.Text("Id"))
		if err != nil || fingerprint(manifest, m.container, deploy.Go) != nil {
			return "", err
		}
	}
	missing := m.after + " holds no Go version of it"
	if m.to == "" {
		missing += ": watadeploy runtime " + m.container + " " + deploy.Python + " first"
	}
	return missing, nil
}

// pin says what a container runs from its next start on: an image, and the languages that are given, its service's and its
// backtests'.
func (h *host) pin(container, image, language, ofBacktests string) error {
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return err
	}
	pinned.Set(imageVariable(container), image)
	pinned.speak(container, language)
	pinned.speak(backtestsName, ofBacktests)
	return pinned.write(h.at.pins())
}

// recreate makes one container again, alone, on what its pins name, even where compose would see nothing to change. A trial
// is a change of language, which the pins name only once it is seen at work: it is made on what the move says.
func (h *host) recreate(ctx context.Context, version, container string, trial *move) error {
	c := command{words: []string{"up", "-d", "--no-deps", "--force-recreate", "--pull", "never", container}, within: 5 * time.Minute}
	if trial != nil {
		c.given = []string{imageVariable(container) + "=" + trial.after, languageVariable(container) + "=" + trial.to}
	}
	if _, err := h.docker.compose(ctx, version, nil, c); err != nil || trial == nil {
		return err
	}
	made, err := h.docker.container(ctx, container)
	if err != nil || made == nil {
		return err
	}
	if image, language := made.In("Config").Get("Image"), languageOf(made); image != trial.after || language != trial.to {
		return refusef("made again in %s on %s instead", language, pytext.Str(image))
	}
	return nil
}

// moveOne makes one container again as its move says, and says whether it is at work. It is put back when it must be.
//
// A change of language is pinned last, once it is at work: a command that ends before that without a word (killed, the
// server restarted) leaves the pins on what worked, which the next plan sees and the next apply puts right.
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
	h.say(m.container + ": " + m.String())
	trial := m
	if m.to == "" {
		trial = nil
		if err := h.pin(m.container, m.after, "", m.backtestsTo); err != nil {
			return false, err
		}
	}
	started, detail, err := h.again(ctx, version, m.container, trial, previous)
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
		if m.to == "" {
			return false, nil
		}
		if err := tell(); err != nil {
			return false, err
		}
		return false, h.putBack(ctx, m, version)
	}
	if m.to != "" {
		if err := h.pin(m.container, m.after, m.to, ""); err != nil {
			return false, err
		}
	}
	m.state, m.detail = ready, detail
	h.say(m.container + ": at work (" + detail + ")")
	return true, tell()
}

// again makes a container again and waits for it to stay up. One that cannot be made has no start, and Docker's word for why.
func (h *host) again(ctx context.Context, version, container string, trial *move, previous string) (time.Time, string, error) {
	switch err := h.recreate(ctx, version, container, trial); {
	case isRefusal(err):
		return time.Time{}, err.Error(), nil
	case err != nil:
		return time.Time{}, "", err
	}
	return h.untilRunning(ctx, container, previous)
}

// putBack puts a container that did not stay up on its new image, or in its new language, back on the one before: what its
// pins still name, for a language. Ctrl+C may be why it is put back, and only another one ends it.
func (h *host) putBack(ctx context.Context, m *move, version string) error {
	if m.before == "" {
		return nil
	}
	ctx, stop := interruptible(context.WithoutCancel(ctx))
	defer stop()
	before := m.before
	if m.to == "" {
		if err := h.pin(m.container, m.before, "", m.backtestsFrom); err != nil {
			return err
		}
	} else {
		pinned, err := readPins(h.at.pins())
		if err != nil {
			return err
		}
		before = pinned.language(m.container) + " on " + before
	}
	h.say(m.container + ": back to " + before)
	started, detail, err := h.again(ctx, version, m.container, nil, "")
	if isRefusal(err) {
		started, detail, err = time.Time{}, err.Error(), nil
	}
	if err != nil {
		return err
	}
	m.state = rolledBack
	m.detail += "; back on " + before
	if started.IsZero() {
		m.detail += ", which " + detail + " either"
	}
	return nil
}

// dump has the database dumped before anything is made again (deploy/pg_backup.sh).
func (h *host) dump(ctx context.Context) error {
	running, err := h.docker.containers(ctx)
	if err != nil {
		return err
	}
	if !running.Has(backups) {
		h.say("No dump: the backups' container is not running")
		return nil
	}
	h.say("Dumping the database first")
	_, err = h.docker.do(ctx, command{words: []string{"exec", backups, "sh", "/pg_backup.sh", "now"}, within: 15 * time.Minute})
	return err
}
