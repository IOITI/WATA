package backtests

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/reconciliation"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// remakesFile keeps the runs to be made again on newer code, beside the runs.
const remakesFile = "remakes.json"

// Where a run to be made again stands: to be asked for, asked for (it waits or is made), made, failed, or stopped by the
// operator.
const (
	toAsk   = "waiting"
	askedOf = "asked"
	remade  = "made"
	failed  = "failed"
	stopped = "stopped"
)

// remakes are the runs that were asked to be made again together.
type remakes struct {
	askedAt any
	all     []*remake
}

// remake is a run to be made again: by the run made, once it was asked for.
type remake struct{ run, state, made, why string }

func (r *Runs) remakesPath() string { return filepath.Join(r.Folder, remakesFile) }

func (r *Runs) readRemakes() *remakes {
	file := object(r.remakesPath())
	batch := &remakes{askedAt: file.Get("asked_at")}
	for _, one := range file.Objects("entries") {
		batch.all = append(batch.all, &remake{one.Text("run"), one.Text("state"), one.Text("new"), one.Text("error")})
	}
	return batch
}

func (r *Runs) writeRemakes(batch *remakes) error {
	if err := os.MkdirAll(r.Folder, 0o755); err != nil { //nolint:gosec // read by the services beside
		return err
	}
	entries := make([]*pyjson.Object, len(batch.all))
	for i, one := range batch.all {
		entries[i] = pyjson.Obj("run", one.run, "state", one.state, "new", pyjson.TextOrNull(one.made), "error", pyjson.TextOrNull(one.why))
	}
	return write(r.remakesPath(), pyjson.Obj("asked_at", batch.askedAt, "entries", entries))
}

func (b *remakes) in(state string) (found []*remake) {
	for _, one := range b.all {
		if one.state == state {
			found = append(found, one)
		}
	}
	return found
}

// of is the first that is of this run, nil when none is.
func (b *remakes) of(is func(*remake) bool) *remake {
	if i := slices.IndexFunc(b.all, is); i >= 0 {
		return b.all[i]
	}
	return nil
}

// whyNotRemade says why a run is not to be made again on today's code; "" when it is.
func (r *Runs) whyNotRemade(run folder, onPaper map[string]bool) string {
	if onPaper[run.id()] {
		return "A day on paper, or a report, is made again by paper trading"
	}
	if run.state() != Done {
		return "Only a finished backtest is made again"
	}
	request := run.request()
	if nightly := request.In(nightlyKey); nightly != nil && r.Configurations.NightlyOn(nightly.Text("configuration")) {
		return "Its configuration makes it again each evening, on the server's code"
	}
	if request.In(forwardKey) != nil {
		return "A forward check makes it again each evening, on the server's code"
	}
	if request.In(calibratedKey) != nil {
		return "The live check makes it again each evening, on the server's code"
	}
	if by := run.object(remadeFile).Text("by"); by != "" {
		return "Made again already, as " + by
	}
	if run.madeWith().Get("code") == r.Code {
		return "Made with today's code already"
	}
	return ""
}

// Stale are the finished runs made with other code than today's and not made again yet, the newest first, but for those
// that are made again by themselves.
func (r *Runs) Stale() []string {
	onPaper := r.onPaper()
	var found []string
	for _, run := range r.newest() {
		if r.whyNotRemade(run, onPaper) == "" {
			found = append(found, run.id())
		}
	}
	return found
}

// RemakePreview is what making every stale run again would ask: how many, how many of them an agent's, and the seconds
// they took to make.
func (r *Runs) RemakePreview() *pyjson.Object {
	chosen, seconds, agents := r.Stale(), 0.0, 0
	for _, id := range chosen {
		run, err := r.folder(id)
		if err != nil {
			continue
		}
		status := run.status()
		seconds += between(status.Text("started_at"), status.Text("finished_at"))
		if run.request().Text("made_by") != "" {
			agents++
		}
	}
	return pyjson.Obj("runs", len(chosen), "claude", agents, "seconds", int64(math.RoundToEven(seconds)))
}

// between is how many seconds passed between two moments written, 0 when one is not known.
func between(started, finished string) float64 {
	from, _, errFrom := pytime.Parse(started)
	to, _, errTo := pytime.Parse(finished)
	if errFrom != nil || errTo != nil {
		return 0
	}
	return max(0, to.Sub(from).Seconds())
}

// CheckRemakes refuses the runs that are not to be made again, and gives the others, each once.
func (r *Runs) CheckRemakes(ids []string) ([]string, error) {
	onPaper := r.onPaper()
	var chosen []string
	for _, id := range ids {
		run, err := r.folder(id)
		if err != nil {
			return nil, err
		}
		if why := r.whyNotRemade(run, onPaper); why != "" {
			return nil, refuse.NotPossiblef("%s", why)
		}
		if !slices.Contains(chosen, id) {
			chosen = append(chosen, id)
		}
	}
	return chosen, nil
}

// Remake asks for runs to be made again on today's code: the same request with the same settings, sources and signals.
// They are given to the line one at a time, and only while nothing else waits: never in the way of a run asked for. One
// already to be made again is not added twice.
func (r *Runs) Remake(chosen []string) (*pyjson.Object, error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	batch := r.readRemakes()
	under := append(batch.in(toAsk), batch.in(askedOf)...)
	chosen = slices.DeleteFunc(slices.Clone(chosen), func(id string) bool {
		return slices.ContainsFunc(under, func(one *remake) bool { return one.run == id })
	})
	if len(chosen) == 0 {
		if len(under) > 0 {
			return batch.object(), nil
		}
		return nil, refuse.NotPossiblef("No backtest made with older code is left to make again")
	}
	if len(under) == 0 {
		batch = &remakes{askedAt: r.stamp()} // those before are over: these are new ones
	}
	for _, id := range chosen {
		batch.all = append(batch.all, &remake{run: id, state: toAsk})
	}
	if err := r.writeRemakes(batch); err != nil {
		return nil, err
	}
	r.line.wake()
	return batch.object(), nil
}

// Remaking is where the runs being made again stand; nil when none was asked for, or the last were dismissed.
func (r *Runs) Remaking() *pyjson.Object { return r.readRemakes().object() }

func (b *remakes) object() *pyjson.Object {
	if len(b.all) == 0 {
		return nil
	}
	under, failures := []string{}, []*pyjson.Object{}
	for _, one := range b.in(askedOf) {
		under = append(under, one.made)
	}
	for _, one := range b.in(failed) {
		failures = append(failures, pyjson.Obj("run", one.run, "error", pyjson.TextOrNull(one.why)))
	}
	return pyjson.Obj(
		"asked_at", b.askedAt, "total", len(b.all), "waiting", len(b.in(toAsk)), "under_way", under,
		"made", len(b.in(remade)), "failed", failures, "stopped", len(b.in(stopped)),
	)
}

// StopRemaking makes no more runs again: those still to be asked for are dropped, and one that waits in the line is
// stopped. One being made goes on: it can be stopped from its page. Once none is under way, they are all forgotten.
func (r *Runs) StopRemaking() (*pyjson.Object, error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	batch := r.readRemakes()
	for _, one := range batch.all {
		switch one.state {
		case toAsk:
			one.state = stopped
		case askedOf:
			run, err := r.folder(one.made)
			if err != nil {
				continue
			}
			withdrawn, err := r.withdraw(run)
			if err != nil {
				return nil, err
			}
			if withdrawn {
				one.state = stopped
			}
		}
	}
	if len(batch.in(askedOf)) > 0 {
		return batch.object(), r.writeRemakes(batch)
	}
	if err := os.Remove(r.remakesPath()); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return nil, nil
}

// NewestOf is the run that made a run again, or the one that made that one again, and so on: itself when none did.
func (r *Runs) NewestOf(id string) string {
	for seen := map[string]bool{id: true}; ; {
		by := object(filepath.Join(r.runsRoot(), id, remadeFile)).Text("by")
		if seen[by] || !runID.MatchString(by) {
			return id
		}
		seen[by] = true
		id = by
	}
}

// feedRemake puts the next run to be made again in the line, where nothing else waits. One that cannot be, removed
// meanwhile, or whose own run was not made again, is said to have failed. It says whether one joined the line.
func (r *Runs) feedRemake() bool {
	r.changing.Lock()
	defer r.changing.Unlock()
	batch := r.readRemakes()
	changed, joined := false, false
	for _, one := range batch.in(toAsk) {
		made, waits, err := r.makeAgain(one.run, batch)
		if waits {
			continue
		}
		changed = true
		if err == nil {
			one.state, one.made, joined = askedOf, made, true
			break
		}
		one.state, one.why = failed, err.Error()
	}
	if changed {
		if err := r.writeRemakes(batch); err != nil {
			r.Log.Error(fmt.Sprintf("Could not give a backtest to be made again to the line: %v", err))
		}
	}
	return joined
}

// makeAgain asks again on today's code what was asked of a run. A stress or a model check of a run that is being made
// again too waits for that one, then judges it: waits says so.
func (r *Runs) makeAgain(old string, batch *remakes) (made string, waits bool, err error) {
	from, err := r.folder(old)
	if err != nil {
		return "", false, err
	}
	if why := r.whyNotRemade(from, r.onPaper()); why != "" {
		return "", false, refuse.NotPossiblef("%s", why)
	}
	request, file := from.request(), from.object(settingsFile)
	if request == nil || file == nil {
		return "", false, errUnread
	}
	run := &draft{from: from, whole: true, settings: file, journal: read(from.file(journalFile)), request: request.Clone()}
	run.request.Delete(nightlyKey) // it is an ordinary run: the next nightly one of its configuration replaces only its own
	run.request.Set("asked_at", r.stamp()).Set("remade_from", old)
	for _, of := range []string{"stress_of", "noise_of", "model_check_of"} {
		base := request.Text(of)
		if base == "" {
			continue
		}
		if entry := batch.of(func(one *remake) bool { return one.run == base }); entry != nil {
			switch entry.state {
			case toAsk, askedOf:
				return "", true, nil
			case failed, stopped:
				return "", false, refuse.NotPossiblef("The run it was made from was not made again")
			}
		}
		newest := r.NewestOf(base)
		run.request.Set(of, newest)
		if of == "model_check_of" {
			// The trades it pairs its own with are those of the run it checks, made again or not.
			if run.trades = read(filepath.Join(r.runsRoot(), newest, tradesFile)); run.trades == nil {
				run.trades = read(from.file(reconciliation.RecordedTradesFile))
			}
		}
	}
	asked, err := r.queue(run)
	return asked.Text("id"), false, err
}

// settleRemake is told that a run made again has ended. Once it is done, the old one says so, and what was judged against
// the old one is against the new one. Otherwise the old one stays as it was, and the failure is said.
func (r *Runs) settleRemake(id, old string, state State, why string) {
	r.changing.Lock()
	defer r.changing.Unlock()
	if err := r.settleRemakeOf(id, old, state, why); err != nil {
		r.Log.Error(fmt.Sprintf("Backtest %s: the run it made again could not be settled: %v", id, err))
	}
}

// settleRemakeOf is settleRemake with changing held.
func (r *Runs) settleRemakeOf(id, old string, state State, why string) error {
	if state == Done {
		if run, err := r.folder(old); err == nil {
			if err := write(run.file(remadeFile), pyjson.Obj("by", id, "at", r.stamp())); err != nil {
				return err
			}
		}
		references, moved := r.References(), false
		for owner, kept := range references.All() {
			if kept == old {
				references.Set(owner, id)
				moved = true
			}
		}
		if moved {
			if err := r.writePaper(referencesFile, references); err != nil {
				return err
			}
		}
	}
	batch := r.readRemakes()
	entry := batch.of(func(one *remake) bool { return one.made == id })
	if entry == nil {
		return nil
	}
	switch state {
	case Done:
		entry.state, entry.why = remade, ""
	case Cancelled:
		entry.state, entry.why = stopped, ""
	default:
		if why == "" {
			why = "It did not finish"
		}
		entry.state, entry.why = failed, pytext.SplitLines(why)[0]
	}
	if err := r.writeRemakes(batch); err != nil {
		return err
	}
	r.line.wake() // a stress of it may wait for it, while nothing else does
	return nil
}

// recoverRemakes takes up the runs that were being made again as the admin stopped: one that was cut is asked for again,
// and its unfinished run goes; one that ended meanwhile is settled. r.changing is held.
func (r *Runs) recoverRemakes() {
	batch, changed := r.readRemakes(), false
	for _, one := range batch.in(askedOf) {
		run, err := r.folder(one.made)
		if err == nil {
			switch run.state() {
			case Queued, Running, Interrupted:
				if !r.waits(one.made) {
					_ = os.RemoveAll(string(run))
				}
			default:
				continue
			}
		}
		one.state, one.made = toAsk, ""
		changed = true
	}
	if changed {
		if err := r.writeRemakes(batch); err != nil {
			r.Log.Error(fmt.Sprintf("The backtests to be made again could not be kept: %v", err))
		}
	}
	for _, one := range batch.in(askedOf) {
		run, err := r.folder(one.made)
		if err != nil {
			continue
		}
		status := run.status()
		switch state := State(status.Text("state")); state {
		case Done, Failed, Cancelled:
			if err := r.settleRemakeOf(one.made, one.run, state, status.Text("error")); err != nil {
				r.Log.Error(fmt.Sprintf("Backtest %s: the run it made again could not be settled: %v", one.made, err))
			}
		}
	}
}

func (r *Runs) waits(id string) bool {
	r.line.mu.Lock()
	defer r.line.mu.Unlock()
	return r.line.waits(id)
}
