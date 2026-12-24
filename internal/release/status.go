package release

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
)

// hold takes a lock that every process of the server sees: the playbook's, the command's, the one of the console's requests.
// It is refused when another has it, unless it may be waited for.
func hold(path string, wait bool) (free func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // read by the console beside
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644) //nolint:gosec // the same
	if err != nil {
		return nil, err
	}
	how := unix.LOCK_EX
	if !wait {
		how |= unix.LOCK_NB
	}
	for {
		err = unix.Flock(int(file.Fd()), how)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err != nil {
		_ = file.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, refusal("Another apply is under way: one at a time")
		}
		return nil, &os.PathError{Op: "flock", Path: path, Err: err}
	}
	return func() { _ = file.Close() }, nil // which gives it back
}

// begin takes the deploy's lock until it is ended: one apply at a time. One that the status still says is under way was cut
// short, or the lock would not be had.
//
// A connection to the server that drops (SIGHUP) ends nothing any more: a container would be left between two starts, with
// nobody to put it back. Docker's commands run from here inherit that. It stays so until the program ends, which is soon
// after: Go never gives back a signal that it ignored.
func (h *host) begin(ctx context.Context) (end func(), err error) {
	end, err = hold(h.at.lock(), false)
	if err != nil {
		return nil, err
	}
	signal.Ignore(syscall.SIGHUP)
	if cut := h.readStatus().In("applying"); cut.Len() > 0 {
		last, err := h.settled(cut)
		if err == nil {
			err = h.tell(ctx, news{over: true, last: last})
		}
		if err != nil {
			end()
			return nil, err
		}
	}
	return end, nil
}

// underWay says whether an apply runs now, in this process or in another.
func (h *host) underWay() (bool, error) {
	free, err := hold(h.at.lock(), false)
	if err != nil {
		if isRefusal(err) {
			return true, nil
		}
		return false, err
	}
	free()
	return false, nil
}

// settled ends an apply whose command ended without a word (killed, the server restarted): as long as it is said to run the
// console refuses every request, and a rollback would undo the apply before it.
func (h *host) settled(record *pyjson.Object) (*pyjson.Object, error) {
	past, err := h.past(20)
	if err != nil {
		return nil, err
	}
	for _, written := range past {
		if pyjson.Equal(written.Get("id"), record.Get("id")) {
			return written, nil // it ended between the last two things it writes
		}
	}
	ended := record.Clone().Set("steps", over(record.Objects("steps"))).Set("done", true).Set("finished_at", utcNow()).
		Set("error", "cut short: the command ended before it was done")
	return ended, h.remember(ended)
}

// remember adds a record to the history.
func (h *host) remember(record *pyjson.Object) error {
	return jsonfile.Append(h.at.history(), record, pyjson.Style{SortKeys: true})
}

// past are the records of the history's last lines, in order.
func (h *host) past(lines int) ([]*pyjson.Object, error) {
	written, err := linesOf(h.at.history())
	if err != nil && !isOSError(err) { // there is none before the first apply
		return nil, err
	}
	var records []*pyjson.Object
	for _, line := range written[max(0, len(written)-lines):] {
		value, _ := pyjson.UnmarshalString(line)
		if record, is := value.(*pyjson.Object); is {
			records = append(records, record)
		}
	}
	return records, nil
}

// news is what changes in the status: what it does not say stays as it was.
type news struct {
	facts    *facts // a plan, with its steps
	steps    []*deploy.Step
	unknown  string         // why there is none
	applying *pyjson.Object // the apply under way
	over     bool           // it has ended
	last     *pyjson.Object // the one that ended last
	request  *pyjson.Object
	config   *pyjson.Object
	cleanup  *pyjson.Object
}

func (h *host) readStatus() *pyjson.Object {
	status, err := jsonfile.Object(h.at.status())
	if err != nil {
		return &pyjson.Object{}
	}
	return status
}

// tell writes in the status what changed.
func (h *host) tell(ctx context.Context, n news) error {
	_, err := h.rewrite(ctx, n)
	return err
}

// refresh plans again, and writes what waits. When no plan can be made the last one stays, and why is said beside it.
func (h *host) refresh(ctx context.Context) error {
	found, steps, err := h.plan(ctx, wanted{})
	switch {
	case isRefusal(err):
		return h.tell(ctx, news{unknown: err.Error()})
	case err != nil:
		return err
	}
	return h.tell(ctx, news{facts: found, steps: steps})
}

// rewrite writes the status with what changed, and gives it. One at a time reads and writes it: the check of the
// configuration and an apply may both have something to say.
func (h *host) rewrite(ctx context.Context, n news) (*pyjson.Object, error) {
	free, err := hold(h.at.status()+".lock", true)
	if err != nil {
		return nil, err
	}
	defer free()
	status := h.readStatus()
	if cut := status.In("applying"); cut.Len() > 0 && n.applying == nil && !n.over {
		going, err := h.underWay()
		if err != nil {
			return nil, err
		}
		if !going {
			last, err := h.settled(cut)
			if err != nil {
				return nil, err
			}
			status.Set("last", last).Set("applying", nil)
		}
	}
	if n.unknown != "" {
		status.Set("error", n.unknown)
	}
	if n.facts != nil {
		if err := h.planned(ctx, status, n.facts, n.steps); err != nil {
			return nil, err
		}
	}
	if n.applying != nil || n.over {
		status.Set("applying", n.applying)
	}
	if n.last != nil {
		status.Set("last", n.last)
	}
	if n.request != nil {
		requests := []*pyjson.Object{n.request}
		for _, kept := range status.Objects("requests") {
			if len(requests) < 20 && !pyjson.Equal(kept.Get("id"), n.request.Get("id")) {
				requests = append(requests, kept)
			}
		}
		status.Set("requests", requests)
	}
	if n.config != nil {
		status.Set("config", n.config)
	}
	if n.cleanup != nil {
		status.Set("cleanup", n.cleanup)
		// What is left, so that the page offers no folder that is gone.
		if err := h.releases(ctx, status); err != nil {
			return nil, err
		}
	}
	// Said only once it is not Python, as the file was before there was a choice.
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return nil, err
	}
	if pinned.tools() == deploy.Go {
		status.Set("tools", deploy.Go)
	} else {
		status.Delete("tools")
	}
	status.Set("at", utcNow())
	return status, write(h.at.status(), pyjson.MustMarshal(status, pyjson.Style{Indent: 1, SortKeys: true}))
}

// planned writes a plan in the status.
func (h *host) planned(ctx context.Context, status *pyjson.Object, found *facts, steps []*deploy.Step) error {
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return err
	}
	status.Set("newest", found.newest)
	if err := h.releases(ctx, status); err != nil {
		return err
	}
	containers := make([]*pyjson.Object, len(steps))
	for i, step := range steps {
		containers[i] = step.Object().Set("image", pinned.Get(imageVariable(step.Container))).
			Set("runtime", found.container(step.Container).Runtime).Set("said", step.String())
	}
	status.Set("containers", containers).Set("plan", deploy.Summary(steps)).Set("planned_at", utcNow())
	status.Delete("error")
	return nil
}
