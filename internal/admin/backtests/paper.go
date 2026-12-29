package backtests

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// The days on paper: each day of a signal rule, and of the signals WATA received, made a run of its own once it is over,
// and a report of all of them since they began, made again after each. They are kept apart from the list of runs.
const (
	paperFolder    = "paper"
	indexFile      = "index.json"      // by owner, by day: its run
	reportsFile    = "reports.json"    // by owner: the runs of its reports, the newest first
	referencesFile = "references.json" // by owner: the run its days are judged against
)

// LivePaper owns the days on paper of the signals WATA received, under the live settings. The others are owned by a signal
// rule, by its id.
const LivePaper = "live"

// noEntry is in the place of a day's run on which no entry signal came: there is nothing to trade, and it is not asked for
// again.
const noEntry = ""

func (r *Runs) paperPath(name string) string { return filepath.Join(r.Folder, paperFolder, name) }

func (r *Runs) writePaper(name string, content any) error {
	if err := os.MkdirAll(filepath.Join(r.Folder, paperFolder), 0o755); err != nil { //nolint:gosec // read by the services beside
		return err
	}
	return write(r.paperPath(name), content)
}

// paperOf is one of the files of the days on paper, by owner: empty while there is none.
func (r *Runs) paperOf(name string) *pyjson.Object { return object(r.paperPath(name)).Clone() }

// PaperIndex are the runs of the days on paper, by owner then by day: "" for a day without an entry signal.
func (r *Runs) PaperIndex() *pyjson.Object { return r.paperOf(indexFile) }

func (r *Runs) paperReports() *pyjson.Object { return r.paperOf(reportsFile) }

// References are the runs that the days of each owner are judged against, by owner.
func (r *Runs) References() *pyjson.Object { return r.paperOf(referencesFile) }

// entryOf is what a file has of an owner, to be changed: made when it has nothing.
func entryOf(file *pyjson.Object, owner string) *pyjson.Object {
	entry := file.In(owner)
	if entry == nil {
		entry = &pyjson.Object{}
	}
	entry = entry.Clone()
	file.Set(owner, entry)
	return entry
}

// onPaper are the runs of the days on paper, and of their reports.
func (r *Runs) onPaper() map[string]bool {
	ids := map[string]bool{}
	index := r.PaperIndex()
	for owner := range index.Keys() {
		for _, id := range index.In(owner).All() {
			if id, is := id.(string); is && id != noEntry {
				ids[id] = true
			}
		}
	}
	reports := r.paperReports()
	for owner := range reports.Keys() {
		for _, id := range runsOf(reports.In(owner)) {
			ids[id] = true
		}
	}
	return ids
}

// runsOf are the runs of an owner's reports.
func runsOf(entry *pyjson.Object) []string {
	var ids []string
	for _, id := range entry.List("runs") {
		if id, is := id.(string); is {
			ids = append(ids, id)
		}
	}
	return ids
}

// indexPaper keeps the run of a day on paper, or of a report. changing is held.
func (r *Runs) indexPaper(paper *pyjson.Object, id string) error {
	owner := paper.Text("rule")
	if paper.Get("report") == true {
		reports := r.paperReports()
		entry := entryOf(reports, owner)
		runs := slices.DeleteFunc(runsOf(entry), func(other string) bool { return other == id })
		entry.Set("runs", append([]string{id}, runs...))
		return r.writePaper(reportsFile, reports)
	}
	index := r.PaperIndex()
	entryOf(index, owner).Set(paper.Text("day"), id)
	return r.writePaper(indexFile, index)
}

// MarkNoEntry says that no entry signal came to WATA on a day: a day on paper with nothing to trade.
func (r *Runs) MarkNoEntry(day pytime.Date) error {
	r.changing.Lock()
	defer r.changing.Unlock()
	return r.indexPaper(pyjson.Obj("rule", LivePaper, "day", day.String()), noEntry)
}

// ReportSince is the day an owner's report starts at when nothing else says it: the first day on paper of the signals WATA
// received. NothingTo is the last day up to which it had no entry signal to make a report of: it is not asked for again
// until then. Each is "" when it is not known.
func (r *Runs) ReportSince(owner string) (since, nothingTo string) {
	entry := r.paperReports().In(owner)
	return entry.Text("since"), entry.Text("nothing_to")
}

// KeepReportSince keeps the day an owner's report starts at.
func (r *Runs) KeepReportSince(owner string, day pytime.Date) error {
	return r.keepOfReport(owner, "since", day)
}

// MarkNothingToReport says that an owner has no entry signal to make a report of, up to a day.
func (r *Runs) MarkNothingToReport(owner string, day pytime.Date) error {
	return r.keepOfReport(owner, "nothing_to", day)
}

func (r *Runs) keepOfReport(owner, key string, day pytime.Date) error {
	r.changing.Lock()
	defer r.changing.Unlock()
	reports := r.paperReports()
	entryOf(reports, owner).Set(key, day.String())
	return r.writePaper(reportsFile, reports)
}

// report is a run made as one.
type report struct {
	run     folder
	request *pyjson.Object
	standing
}

func (p *report) state() State { return State(p.status.Text("state")) }

// reportsOf are an owner's reports whose run is still there, the newest first.
func (r *Runs) reportsOf(owner string) (found []*report) {
	for _, id := range runsOf(r.paperReports().In(owner)) {
		run, err := r.folder(id)
		if err != nil {
			continue
		}
		found = append(found, &report{run, run.request(), r.standing(run)})
	}
	return found
}

// Report is the newest report that was asked for an owner, whatever became of it.
type Report struct {
	Run, From, To string
	State         State
}

// NewestReport gives it, false when there is none.
func (r *Runs) NewestReport(owner string) (Report, bool) {
	all := r.reportsOf(owner)
	if len(all) == 0 {
		return Report{}, false
	}
	newest := all[0]
	return Report{newest.run.id(), newest.request.Text("from"), newest.request.Text("to"), newest.state()}, true
}

// shownReports are an owner's report to show, the newest finished one, and a newer one that waits, is made or did not
// finish, with its place in the line or what stopped it.
func (r *Runs) shownReports(owner string) (shown, next any) {
	for _, one := range r.reportsOf(owner) {
		if one.state() == Done {
			source := one.request.In("source")
			versions := source.Get("versions")
			if !pyjson.Truthy(versions) {
				versions = []any{}
			}
			return pyjson.Obj(
				"run_id", one.run.id(), "from", one.request.Get("from"), "to", one.request.Get("to"),
				"made_at", one.status.Get("finished_at"), "signals", source.Get("signals"), "versions", versions,
				"headline", headline(one.run.object(summaryFile), nil),
			), next
		}
		if next == nil {
			next = pyjson.Obj(
				"run_id", one.run.id(), "from", one.request.Get("from"), "to", one.request.Get("to"),
				"state", one.status.Get("state"), "error", one.status.Get("error"), "position", placeOrNull(one.place),
			)
		}
	}
	return nil, next
}

// SettleReports keeps of each owner's reports the newest finished one and the newest of all, a report that waits, is made
// or did not finish being said beside it until the next is asked for. The others are removed: it says how many.
func (r *Runs) SettleReports() (removed int, err error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	reports, changed := r.paperReports(), false
	for owner := range reports.Clone().Keys() {
		entry := entryOf(reports, owner)
		listed := runsOf(entry)
		kept, finished := []string{}, false
		for _, id := range listed {
			run, err := r.folder(id)
			if err != nil {
				continue
			}
			newest, done := len(kept) == 0, run.state() == Done && !finished
			finished = finished || done
			if newest || done || r.IsActive(id) || r.Delete(id) != nil {
				kept = append(kept, id)
			} else {
				removed++
			}
		}
		if !slices.Equal(kept, listed) {
			entry.Set("runs", kept)
			changed = true
		}
	}
	if changed {
		err = r.writePaper(reportsFile, reports)
	}
	return removed, err
}

// SetReference makes a finished run the one that an owner's days on paper are judged against: a rule's, for a run made from
// it, and those of the signals WATA received, for a replay of them. It gives the days on paper.
func (r *Runs) SetReference(id string) (*pyjson.Object, error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	request := run.request()
	if request.Get("kind") != "run" || run.state() != Done {
		return nil, refuse.NotPossiblef("Only a finished run can be a reference")
	}
	if err := untradable(r.identityOf(run).rules, "reference"); err != nil {
		return nil, err
	}
	source := request.In("source")
	owner := source.In("from_rule").Text("id")
	if source.Get("kind") == journalSource && !pyjson.Truthy(request.Get("paper")) {
		owner = LivePaper
	}
	if owner == "" {
		return nil, refuse.NotPossiblef("This run was not made from a signal rule nor of the signals WATA received: start one " +
			"from the rule to make it its reference")
	}
	if err := r.writePaper(referencesFile, r.References().Set(owner, id)); err != nil {
		return nil, err
	}
	return r.Paper(true), nil
}

// ReferenceOf is what a reference is, without its results: its name, its tested days, whether it is done and made with the
// server's code. It is nil for a run that is gone.
func (r *Runs) ReferenceOf(id string) *pyjson.Object {
	run, err := r.folder(id)
	if err != nil {
		return nil
	}
	done := run.state() == Done
	var tested []string
	var madeWith *pyjson.Object
	var stale any
	if done {
		for _, day := range run.list(daysFile) {
			if day.Get("status") == "tested" {
				tested = append(tested, day.Text("day"))
			}
		}
		slices.Sort(tested)
		madeWith = run.madeWith()
		stale = r.isStale(madeWith)
	}
	var first, last any
	if len(tested) > 0 {
		first, last = tested[0], tested[len(tested)-1]
	}
	return pyjson.Obj(
		"run_id", id, "name", run.request().Get("name"), "done", done, "days", len(tested), "first_day", first, "last_day", last,
		"stale", stale, "made_with", madeWith.Get("version"),
	)
}

// isStale says whether a run was made with other code than the server's, null when it says none.
func (r *Runs) isStale(madeWith *pyjson.Object) any {
	code := madeWith.Get("code")
	if code == nil {
		return nil
	}
	return code != r.Code
}

// Paper are the days on paper of each rule, the newest first, with the run that they are judged against, and its report
// since it began; and apart, those of the signals WATA received. withReports false leaves the reports out.
func (r *Runs) Paper(withReports bool) *pyjson.Object {
	references, index := r.References(), r.PaperIndex()
	owners := map[string]bool{}
	for owner := range index.Keys() {
		owners[owner] = true
	}
	if withReports {
		for owner := range r.paperReports().Keys() {
			owners[owner] = true
		}
	}
	rules := &pyjson.Object{}
	var live any
	for _, owner := range slices.Sorted(maps.Keys(owners)) {
		of := pyjson.Obj("days", r.paperDays(index.In(owner)), "reference", r.referenceOrNull(references, owner))
		if withReports {
			shown, next := r.shownReports(owner)
			of.Set("report", shown).Set("next_report", next)
		}
		if owner == LivePaper {
			live = of
		} else {
			rules.Set(owner, of)
		}
	}
	if live == nil && references.Has(LivePaper) {
		of := pyjson.Obj("days", []any{}, "reference", r.referenceOrNull(references, LivePaper))
		if withReports {
			of.Set("report", nil).Set("next_report", nil)
		}
		live = of
	}
	return pyjson.Obj("rules", rules, "live", live)
}

func (r *Runs) referenceOrNull(references *pyjson.Object, owner string) any {
	if !references.Has(owner) {
		return nil
	}
	return r.ReferenceOf(references.Text(owner))
}

// OnTheAccount marks a day whose result is what the account did, its orders being sized to what the day may lose: any other
// counts each trade as the whole stake.
const OnTheAccount = "on_account"

// paperDays are an owner's days, the newest first, each with what it made.
func (r *Runs) paperDays(runs *pyjson.Object) []any {
	days := []any{}
	for _, day := range slices.Backward(slices.Sorted(runs.Keys())) {
		id := runs.Text(day)
		if id == noEntry {
			days = append(days, pyjson.Obj(
				"day", day, "run_id", nil, "state", "no_entry", "day_percent", 0.0, "trades", 0, "stale", nil, "made_with", nil))
			continue
		}
		run, err := r.folder(id)
		if err != nil {
			continue
		}
		var record, madeWith *pyjson.Object
		status := run.status()
		if status.Get("state") == string(Done) {
			if all := run.list(daysFile); len(all) > 0 {
				record = all[0]
			}
			madeWith = run.madeWith()
		}
		var result any
		if record.Get("status") == "tested" {
			result = record.Get("day_percent")
		}
		one := pyjson.Obj(
			"day", day, "run_id", id, "state", status.Get("state"), "day_percent", result, "trades", record.Get("trades"),
			// One made with other code than the server's is made again by paper trading.
			"stale", r.isStale(madeWith), "made_with", madeWith.Get("version"),
		)
		if run.settings().Get("size_to_day_loss") == true {
			one.Set(OnTheAccount, true)
		}
		days = append(days, one)
	}
	return days
}

// PaperDay is a day on paper, and its run.
type PaperDay struct{ Owner, Day, Run string }

// StalePaperDays are the days on paper whose run is done and was made with other code than the server's, the newest first.
// Paper trading makes them again, so that its days, its reports and what goes live rest on the same code: a day of 23
// October 2026 made by v0.33.0 said +0.51 %, its report -11.30 %.
func (r *Runs) StalePaperDays() []PaperDay {
	var found []PaperDay
	index := r.PaperIndex()
	for owner := range index.Keys() {
		for day, id := range index.In(owner).All() {
			id, _ := id.(string)
			run, err := r.folder(id)
			if err == nil && run.state() == Done && r.isStale(run.madeWith()) == true {
				found = append(found, PaperDay{owner, day, id})
			}
		}
	}
	slices.SortStableFunc(found, func(a, b PaperDay) int {
		return cmp.Or(cmp.Compare(b.Day, a.Day), cmp.Compare(b.Owner, a.Owner))
	})
	return found
}

// PrunePaper removes the runs of the days on paper that are more than some days old, but those of the owners kept: a rule's
// that is live. The reports that end on such a day go with them. It says how many days and reports went.
func (r *Runs) PrunePaper(days int, today pytime.Date, kept map[string]bool) (gone int, err error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	index := r.PaperIndex()
	for owner := range index.Clone().Keys() {
		if kept[owner] {
			continue
		}
		entry := entryOf(index, owner)
		for day, id := range entry.Clone().All() {
			date, err := pytime.ParseDate(day)
			if err != nil {
				return gone, err
			}
			if today.Sub(date) <= days {
				continue
			}
			entry.Delete(day)
			if id, is := id.(string); is && id != noEntry {
				_ = r.Delete(id) // one that is gone, or that is made again now, is left
			}
			gone++
		}
	}
	if gone > 0 {
		if err := r.writePaper(indexFile, index); err != nil {
			return gone, err
		}
	}
	reports, dropped := r.paperReports(), 0
	for owner := range reports.Clone().Keys() {
		entry := entryOf(reports, owner)
		left := []string{}
		for _, id := range runsOf(entry) {
			if run, err := r.folder(id); err == nil && r.endsBefore(run, today, days) {
				_ = r.Delete(id)
				dropped++
				continue
			}
			left = append(left, id)
		}
		if entry.Has("runs") {
			entry.Set("runs", left)
		}
	}
	if dropped > 0 {
		err = r.writePaper(reportsFile, reports)
	}
	return gone + dropped, err
}

// endsBefore says whether the last day of a run is more than some days before today.
func (r *Runs) endsBefore(run folder, today pytime.Date, days int) bool {
	last, err := pytime.ParseDate(run.request().Text("to"))
	return err == nil && today.Sub(last) > days
}
