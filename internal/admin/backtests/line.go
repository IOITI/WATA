package backtests

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/regimes"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// longestRun is how long a run may take: days of a year of recorded turbos, with the random entries, at the lowest
// priority on a small machine.
const longestRun = 3 * time.Hour

// pruneEvery is how often the runner's answers kept are pruned at most.
const pruneEvery = 10 * time.Minute

// line is the runs that wait, in the order they were asked for, and those being made. A run is in it from the moment it
// is asked for until how it ended is written.
type line struct {
	mu      sync.Mutex
	waiting []place
	making  []*making
	woken   chan struct{} // told that there is something to make
	pruned  time.Time

	measuring bool  // the turbos are being measured, or are about to be
	measure   Child // by this, once it is started
}

// place is a run's in the line. owner is who asked for it through an agent, "" for any other. family is the run that this
// one is another bar size of, "" for none: the sizes asked together take one place among those an agent may have waiting.
type place struct{ id, owner, family string }

// making is a run being made. program is nil until it is started.
type making struct {
	run       folder
	program   Child
	cancelled bool
}

func newLine() line { return line{woken: make(chan struct{}, 1)} }

func (l *line) wake() {
	select {
	case l.woken <- struct{}{}:
	default:
	}
}

// inTurn are the runs that wait in the order they will start: those an agent asked for give way to the others. The lock
// is held.
func (l *line) inTurn() []string {
	turn := make([]string, 0, len(l.waiting))
	for _, agents := range []bool{false, true} {
		for _, one := range l.waiting {
			if (one.owner != "") == agents {
				turn = append(turn, one.id)
			}
		}
	}
	return turn
}

// leave takes a run out of those that wait: false when it is not one of them. The lock is held.
func (l *line) leave(id string) bool {
	before := len(l.waiting)
	l.waiting = slices.DeleteFunc(l.waiting, func(one place) bool { return one.id == id })
	return len(l.waiting) < before
}

// beingMade is the run of that id, nil when it is not being made. The lock is held.
func (l *line) beingMade(id string) *making {
	for _, one := range l.making {
		if one.run.id() == id {
			return one
		}
	}
	return nil
}

// done takes a run out of those being made. The lock is held.
func (l *line) done(one *making) {
	l.making = slices.DeleteFunc(l.making, func(other *making) bool { return other == one })
}

// waits says whether a run waits. The lock is held.
func (l *line) waits(id string) bool {
	return slices.ContainsFunc(l.waiting, func(one place) bool { return one.id == id })
}

// checkRoom refuses one run more while too many wait already.
func (r *Runs) checkRoom() error { return r.checkRoomFor(1) }

func (r *Runs) checkRoomFor(runs int) error {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	if len(r.line.waiting)+len(r.line.making)+runs > r.Queued {
		return &refuse.Error{
			Kind: refuse.NotPossible, Cause: ErrLineFull,
			Said: fmt.Sprintf("%d backtests are waiting already: let some finish", r.Queued),
		}
	}
	return nil
}

// UnderWay is how many programs run now, for the runs and to measure the turbos: a restart of the admin stops them.
func (r *Runs) UnderWay() int {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	under := 0
	for _, one := range r.line.making {
		if one.program != nil {
			under++
		}
	}
	if r.line.measure != nil {
		under++
	}
	return under
}

// Line is the runs being made, and those that wait in the order they will start.
func (r *Runs) Line() (running, waiting []string) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	for _, one := range r.line.making {
		running = append(running, one.run.id())
	}
	return running, r.line.inTurn()
}

// Idle says whether no run at all waits or is made: what a forward check's run waits for.
func (r *Runs) Idle() bool {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	return len(r.line.waiting)+len(r.line.making) == 0
}

// IsActive says whether a run waits its turn, or is made now.
func (r *Runs) IsActive(id string) bool {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	return r.line.waits(id) || r.line.beingMade(id) != nil
}

// OperatorWaiting is how many runs wait that no agent asked for: the operator's, the days on paper and their reports, the
// runs made again.
func (r *Runs) OperatorWaiting() int { return r.WaitingOf("") }

// WaitingOf is how many runs wait that this agent asked for, those of one family of bar sizes as one.
func (r *Runs) WaitingOf(agent string) (waiting int) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	families := map[string]bool{}
	for _, one := range r.line.waiting {
		if one.owner != agent || families[one.family] {
			continue
		}
		waiting++
		if one.family != "" {
			families[one.family] = true
		}
	}
	return waiting
}

// Cancel stops a run that waits or is made: what it is then.
func (r *Runs) Cancel(id string) (*pyjson.Object, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	if withdrawn, err := r.withdraw(run); withdrawn {
		if old := run.request().Text("remade_from"); old != "" {
			// It is not made again, and what waits for it is told: in Python it stays asked for good.
			r.settleRemake(run.id(), old, Cancelled, "")
		}
		if err != nil {
			return nil, err
		}
		return r.Get(id)
	}
	stood, err := r.stop(run)
	if err != nil {
		return nil, err
	}
	return r.whole(run, stood), nil
}

// stop has the program of a run being made end, and gives how the run stood then: it says that it is cancelled once that
// has ended.
func (r *Runs) stop(run folder) (standing, error) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	one := r.line.beingMade(run.id())
	if one == nil {
		return standing{}, refuse.NotPossiblef("Only a backtest that is waiting or running can be stopped")
	}
	stood := r.line.standing(run)
	one.cancelled = true
	if one.program != nil {
		one.program.Terminate()
	}
	return stood, nil
}

// withdraw cancels a run that waits: false when it waits no more.
func (r *Runs) withdraw(run folder) (bool, error) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	if !r.line.leave(run.id()) {
		return false, nil
	}
	return true, run.setStatus("state", string(Cancelled), "finished_at", r.stamp())
}

// Recover says of the runs that a previous admin left waiting, or being made, that they were never finished. A folder left
// without its request was never a run: it goes. It is done once: Work begins with it, and so does whoever asks for runs by
// itself, who would otherwise take those for runs under way.
func (r *Runs) Recover() { r.recovered.Do(r.recover) }

func (r *Runs) recover() {
	r.changing.Lock() // no run is asked for meanwhile, whose folder is without its request for a moment
	defer r.changing.Unlock()
	for _, run := range r.folders() {
		if !run.there() {
			_ = os.RemoveAll(string(run))
		}
	}
	for _, run := range r.newest() {
		r.recoverRun(run)
	}
	r.recoverRemakes()
}

func (r *Runs) recoverRun(run folder) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	if state := run.state(); state != Queued && state != Running || r.line.waits(run.id()) {
		return
	}
	if err := run.setStatus("state", string(Interrupted), "error", "The admin stopped before this run was finished"); err != nil {
		r.Log.Error(fmt.Sprintf("Backtest %s: it could not be said to be interrupted: %v", run.id(), err))
	}
}

// makeRuns makes the runs asked for, each in its turn, until ctx is done. A run leaves the line only when it can start:
// its place there stays true meanwhile.
func (r *Runs) makeRuns(ctx context.Context) {
	var going sync.WaitGroup
	defer going.Wait()
	slots := make(chan struct{}, r.Workers)
	for {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		one := r.next(ctx)
		if one == nil {
			return
		}
		going.Go(func() {
			defer func() { <-slots }()
			fault.Guard(r.Log, "What follows backtest "+one.run.id()+" failed", func() { r.make(ctx, one) })
		})
	}
}

// next takes the run to start now out of those that wait: once there are none, a run to be made again. It is nil once ctx
// is done.
func (r *Runs) next(ctx context.Context) *making {
	for ctx.Err() == nil {
		if one := r.take(); one != nil {
			return one
		}
		if r.feedRemake() {
			continue
		}
		select {
		case <-r.line.woken:
		case <-ctx.Done():
		}
	}
	return nil
}

func (r *Runs) take() *making {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	turn := r.line.inTurn()
	if len(turn) == 0 {
		return nil
	}
	r.line.leave(turn[0])
	one := &making{run: folder(r.runsRoot() + string(os.PathSeparator) + turn[0])}
	r.line.making = append(r.line.making, one)
	return one
}

// ending is how a run ended. why is "" when nothing is said of it.
type ending struct {
	state   State
	why     string
	failure *pyjson.Object
}

// make makes a run, and tells of it once it has ended.
func (r *Runs) make(ctx context.Context, one *making) {
	id, request := one.run.id(), one.run.request()
	if request == nil {
		r.leaveUnread(one)
		return
	}
	var ended ending
	err := fault.Try(func() (err error) { ended, err = r.execute(ctx, one, request); return err })
	if ctx.Err() != nil {
		r.leaveCut(one)
		return
	}
	if err == nil {
		err = fault.Try(func() (err error) { ended, err = r.end(one, ended); return err })
	}
	if err != nil {
		r.Log.Error(fmt.Sprintf("Backtest %s failed outside the command itself: %s", id, fault.Told(err)))
		ended = ending{state: Failed, why: err.Error()}
		_, _ = r.end(one, ended) // what could not be written before may not be now
		return
	}
	if from := request.Text("remade_from"); from != "" {
		r.settleRemake(id, from, ended.state, ended.why)
	}
	for _, hook := range r.hooks {
		if err := fault.Try(func() error { return hook(id, ended.state, request) }); err != nil {
			r.Log.Warn(fmt.Sprintf("Could not settle what backtest %s ended: %s", id, fault.Told(err)))
		}
	}
	name, _ := request.Get("name").(string)
	r.announce("backtest_finished", pyjson.Obj("run_id", id, "state", string(ended.state), "name", name))
	r.PruneNowAndThen()
}

// end writes how a run ended, and takes it out of the line: both at once, for whoever reads them.
func (r *Runs) end(one *making, ended ending) (ending, error) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	if one.cancelled {
		ended = ending{state: Cancelled}
	}
	changes := []any{"state", string(ended.state), "error", pyjson.TextOrNull(ended.why), "finished_at", r.stamp()}
	if ended.failure != nil {
		changes = append(changes, "failure", ended.failure)
	}
	err := one.run.setStatus(changes...)
	r.line.done(one)
	return ended, err
}

// leaveUnread takes out of the line a run whose request holds nothing to be read, or was removed meanwhile.
func (r *Runs) leaveUnread(one *making) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	defer r.line.done(one)
	if !one.run.there() {
		return
	}
	if err := one.run.setStatus("state", string(Failed), "error", "What was asked cannot be read"); err != nil {
		r.Log.Error(fmt.Sprintf("Backtest %s failed outside the command itself: %v", one.run.id(), err))
	}
}

// leaveCut takes out of the line a run that the admin's stop cut. What was written of it stays: it reads as interrupted
// from then on, and is said to be at the next start.
func (r *Runs) leaveCut(one *making) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	r.line.done(one)
}

// execute runs a run's program until it ends.
func (r *Runs) execute(ctx context.Context, one *making, request *pyjson.Object) (ending, error) {
	if err := r.starts(one); err != nil {
		return ending{}, err
	}
	r.handKinds(ctx, one.run, request)
	before, counted := r.Kernel.Kills()
	program, err := r.Start(runProgram, r.arguments(one.run, request.Text("turbos")), one.run.file(outputFile))
	if err != nil {
		return ending{state: Failed, why: "The backtest could not be started: " + err.Error()}, nil
	}
	r.started(one, program)
	limit := time.NewTimer(longestRun)
	defer limit.Stop()
	select {
	case <-program.Ended():
	case <-ctx.Done():
		program.Terminate()
		return ending{}, ctx.Err()
	case <-limit.C:
		program.Kill()
		<-program.Ended()
		return ending{state: Failed, why: fmt.Sprintf("Stopped after %d minutes", int(longestRun.Minutes()))}, nil
	}
	exit := program.Exit()
	if exit == 0 && jsonfile.There(one.run.file(summaryFile)) {
		return ending{state: Done}, nil
	}
	// It ended badly by itself: what is known of where it was, and of the memory then.
	then := seen{counted: counted}
	then.memory, then.inContainer = r.Kernel.ContainerMemory()
	if after, is := r.Kernel.Kills(); is {
		then.kills = after - before
	} else {
		then.counted = false
	}
	failure := failureOf(exit, one.run.object(progressFile), then)
	last := strings.Join(tail(one.run.file(outputFile), 5), "\n")
	why := last
	switch {
	case last == "":
		why = failureSentence(failure)
	case exit < 0: // stopped: what it said last does not say why
		why = failureSentence(failure) + "\n" + last
	}
	return ending{state: Failed, why: why, failure: failure}, nil
}

func (r *Runs) starts(one *making) error {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	return one.run.setStatus("state", string(Running), "started_at", r.stamp())
}

// started keeps the program of a run, and stops it when it was asked to meanwhile.
func (r *Runs) started(one *making, program Child) {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	one.program = program
	if one.cancelled {
		program.Terminate()
	}
}

// handKinds writes the session types of a run's days beside its request. It is never in the run's way.
func (r *Runs) handKinds(ctx context.Context, run folder, request *pyjson.Object) {
	if r.kinds == nil {
		return
	}
	first, errFirst := pytime.ParseDate(request.Text("from"))
	last, errLast := pytime.ParseDate(request.Text("to"))
	err := errors.Join(errFirst, errLast)
	if err == nil {
		var kinds *pyjson.Object
		if kinds, err = r.kinds(ctx, first, last); err == nil && kinds != nil {
			err = write(run.file(regimes.KindsFile), kinds)
		}
	}
	if err != nil && ctx.Err() == nil {
		r.Log.Warn(fmt.Sprintf("Backtest %s: its days' session types could not be handed to it, made without (%v)", run.id(), err))
	}
}

// PruneNowAndThen prunes the answers kept, unless it was done lately.
func (r *Runs) PruneNowAndThen() {
	if r.AnswersKept == nil {
		return
	}
	r.line.mu.Lock()
	now := r.Now()
	due := now.Sub(r.line.pruned) >= pruneEvery
	if due {
		r.line.pruned = now
	}
	r.line.mu.Unlock()
	if !due {
		return
	}
	if _, err := r.PruneAnswers(); err != nil {
		r.Log.Warn(fmt.Sprintf("Could not prune the runner's answers kept: %v", err))
	}
}
