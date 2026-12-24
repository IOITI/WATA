package paper

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/downloads"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// report is one to make: whose days, a rule's or, without one, those of the signals WATA received, and which.
type report struct {
	rule        *pine.Rule
	first, last pytime.Date
}

func (r *report) owner() string {
	if r.rule == nil {
		return backtests.LivePaper
	}
	return r.rule.ID
}

// reports lets the older reports go, asks for those that are due, and lets go the days that are too old.
func (t *Trading) reports(ctx context.Context, today pytime.Date, zone *time.Location) (asked int, err error) {
	if _, err := t.Runs.SettleReports(); err != nil {
		return 0, err
	}
	due, err := t.reportsDue(today, zone)
	if err != nil {
		return 0, err
	}
	for _, one := range due {
		made, err := t.askReport(ctx, one, zone)
		if t.waits("Paper reports wait", err) {
			break
		}
		if refuse.Is(err, refuse.Invalid) {
			named := "the signals received"
			if one.rule != nil {
				named = pytext.Repr(one.rule.Name)
			}
			t.Log.Warn("The paper report of " + named + " cannot be made: " + err.Error())
			continue
		}
		if err != nil {
			return asked, err
		}
		if made {
			asked++
		}
	}
	rules, err := t.traded()
	if err != nil {
		return asked, err
	}
	live := map[string]bool{}
	for _, rule := range rules {
		live[rule.ID] = rule.Mode == pine.Live
	}
	_, err = t.Runs.PrunePaper(keptDays, today, live)
	return asked, err
}

// reportsDue are the reports to make again: those whose newest does not go to the last finished day yet, and is neither
// waiting nor being made. One that failed for that day is not asked for again before the next.
func (t *Trading) reportsDue(today pytime.Date, zone *time.Location) ([]*report, error) {
	last := downloads.WeekdayBefore(today)
	var all, due []*report
	if since := t.receivedSince(); since != "" {
		day, err := pytime.ParseDate(since)
		if err != nil {
			return nil, err
		}
		all = append(all, &report{first: t.firstDay(&day, last), last: last})
	}
	rules, err := t.traded()
	if err != nil {
		return nil, err
	}
	for _, rule := range rules {
		// The strategy's since it was made, whenever it went live, from the backtests' own account.
		made, err := dayOf(rule.CreatedAt, zone)
		if err != nil {
			return nil, err
		}
		all = append(all, &report{rule: rule, first: t.firstDay(made, last), last: last})
	}
	for _, one := range all {
		if one.first.After(last) || t.underWay(one.owner()) {
			continue
		}
		if _, nothingTo := t.Runs.ReportSince(one.owner()); nothingTo == last.String() {
			continue
		}
		if newest, is := t.Runs.NewestReport(one.owner()); !is || newest.To != last.String() {
			due = append(due, one)
		}
	}
	return due, nil
}

// firstDay is where a report starts: the day its owner began, held to the longest period of a run.
func (t *Trading) firstDay(began *pytime.Date, last pytime.Date) pytime.Date {
	earliest := last.Add(1 - t.Runs.Longest)
	if began == nil || began.Before(earliest) {
		return earliest
	}
	return *began
}

// receivedSince is the first day on paper of the signals WATA received, "" before there is one. It is kept once a report was
// asked for: the days themselves are forgotten after a while.
func (t *Trading) receivedSince() string {
	since, _ := t.Runs.ReportSince(backtests.LivePaper)
	if since != "" {
		return since
	}
	for day := range t.Runs.PaperIndex().In(backtests.LivePaper).Keys() {
		if since == "" || day < since {
			since = day
		}
	}
	return since
}

func (t *Trading) underWay(owner string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.madeNow(owner)
}

// madeNow says whether an owner's report is being asked for, waits or is made.
func (t *Trading) madeNow(owner string) bool {
	newest, _ := t.Runs.NewestReport(owner)
	return t.asking[owner] || newest.State == backtests.Queued || newest.State == backtests.Running
}

// begin says whether an owner's report may be asked for now, and has every other ask wait for ended.
func (t *Trading) begin(owner string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.madeNow(owner) {
		return false
	}
	if t.asking == nil {
		t.asking = map[string]bool{}
	}
	t.asking[owner] = true
	return true
}

func (t *Trading) ended(owner string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.asking, owner)
}

// askReport asks for a report: false when one is under way, and when WATA received no entry signal to make it of.
func (t *Trading) askReport(ctx context.Context, one *report, zone *time.Location) (bool, error) {
	if !t.begin(one.owner()) {
		return false, nil
	}
	defer t.ended(one.owner())
	if one.rule == nil {
		return t.askReceived(ctx, one)
	}
	// Of more signals than a run replays, the report has the newest, from the first whole day of theirs: it stays current.
	first, rows, err := t.Requests.NewestRaised(ctx, one.rule.ID, one.rule.Name, one.first, one.last, zone)
	if err != nil {
		return false, err
	}
	_, err = t.Runs.Create(bodyOf(one.rule, first, one.last, true, nil), backtests.Given{Signals: rows})
	return err == nil, err
}

func (t *Trading) askReceived(ctx context.Context, one *report) (bool, error) {
	body, err := t.replay(ctx, one.first, one.last, true)
	if err != nil || body == nil {
		return false, err
	}
	if since, _ := t.Runs.ReportSince(backtests.LivePaper); since == "" {
		began, err := pytime.ParseDate(t.receivedSince())
		if err != nil {
			return false, err
		}
		if err := t.Runs.KeepReportSince(backtests.LivePaper, began); err != nil {
			return false, err
		}
	}
	_, err = t.Requests.Ask(ctx, body, backtests.By{})
	if refuse.Is(err, refuse.NotPossible) && err.Error() == backtests.NoEntrySignal {
		// Not asked for again before the next finished day.
		return false, t.Runs.MarkNothingToReport(backtests.LivePaper, one.last)
	}
	return err == nil, err
}

// AskReport has a report made now rather than after the next finished day, at any hour: a rule's in shadow or live, or that
// of the signals WATA received (backtests.LivePaper) once they have a day on paper. It takes its place in the line as any
// run the operator asks for.
func (t *Trading) AskReport(ctx context.Context, owner string) error {
	today, zone, err := t.today()
	if err != nil {
		return err
	}
	one := &report{last: downloads.WeekdayBefore(today)}
	var began *pytime.Date
	if owner == backtests.LivePaper {
		since := t.receivedSince()
		if since == "" {
			return refuse.NotPossiblef("The signals WATA received have no day on paper yet")
		}
		day, err := pytime.ParseDate(since)
		if err != nil {
			return err
		}
		began = &day
	} else {
		rule, err := t.Rules.Rule(owner)
		if err != nil {
			return refusedRule(err)
		}
		if !onPaper(&rule) {
			return refuse.NotPossiblef("%s is off: its days are not traded on paper", pytext.Repr(rule.Name))
		}
		if began, err = dayOf(rule.CreatedAt, zone); err != nil {
			return err
		}
		one.rule = &rule
	}
	if one.first = t.firstDay(began, one.last); one.first.After(one.last) {
		return refuse.NotPossiblef("No finished weekday yet: the first report comes after the first one")
	}
	if t.underWay(owner) {
		return refuse.NotPossiblef("Its report is being made already")
	}
	made, err := t.askReport(ctx, one, zone)
	if err == nil && !made {
		return refuse.NotPossiblef("No signal of entry since %s: nothing to make a report of", one.first)
	}
	return err
}
