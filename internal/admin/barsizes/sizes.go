package barsizes

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/dayindicator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/replay"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

const fileVersion = 1

// Sizes makes a run again on bars of other sizes, and compares them. Runs, Prices and Journal are needed.
type Sizes struct {
	Runs    *backtests.Runs
	Prices  replay.Prices // the bars recorded of the assets
	Journal *experiments.Journal
	// Folder is that of WATA's prices, and Label what an asset of Capital.com's is kept under in it: where its quotes are.
	Folder string
	Label  func(epic string) string
	// Kinds are the types of the trading days of a period, nil when nothing types them.
	Kinds func(ctx context.Context, first, last pytime.Date) (*pyjson.Object, error)
}

// family is a run and its other sizes, as they stand: the ranges first, each kind from the smallest.
type family struct {
	base    *pyjson.Object // the run they are made from, nil when it is gone
	members []*pyjson.Object
	bars    []pine.Bars
}

// lengthOf puts the bars of a kind in order.
func lengthOf(size pine.Bars) int64 {
	if size.Kind == pine.RangeBars {
		return int64(size.Ticks)
	}
	seconds, _ := pine.TimeframeSeconds(size.Timeframe)
	return seconds
}

func inOrder(one, other pine.Bars) int {
	return cmp.Or(cmp.Compare(one.Kind, other.Kind), cmp.Compare(lengthOf(one), lengthOf(other)))
}

func (s *Sizes) family(id string) (*family, error) {
	base, ids, err := s.Runs.Family(id)
	if err != nil {
		return nil, err
	}
	found := &family{}
	for _, one := range ids {
		run, err := s.Runs.Listed(one)
		if errors.Is(err, backtests.ErrUnknown) {
			continue // removed meanwhile
		}
		if err != nil {
			return nil, err
		}
		request, err := s.Runs.RequestOf(one)
		if err != nil {
			return nil, err
		}
		size, err := backtests.BarsOf(request)
		if err != nil {
			return nil, refuse.NotPossiblef("Only a run of a Pine script has other bar sizes: the signals of the others were raised on the bars they had")
		}
		at, _ := slices.BinarySearchFunc(found.bars, size, inOrder)
		found.members, found.bars = slices.Insert(found.members, at, run), slices.Insert(found.bars, at, size)
		if one == base {
			found.base = run
		}
	}
	return found, nil
}

func stateOf(run *pyjson.Object) any { return run.In("status").Get("state") }

// taken says whether a size is in the family already: one that failed or was stopped may be asked again.
func (f *family) taken(size pine.Bars) bool {
	i := slices.Index(f.bars, size)
	if i < 0 {
		return false
	}
	switch stateOf(f.members[i]) {
	case string(backtests.Done), string(backtests.Queued), string(backtests.Running):
		return true
	}
	return false
}

// places is how many sizes the family holds.
func (f *family) places() (held int) {
	for _, size := range f.bars {
		if f.taken(size) {
			held++
		}
	}
	return held
}

// Read are the sizes that somebody named, "R30" or "45S", each once.
func Read(names []string) ([]pine.Bars, error) {
	found := []pine.Bars{}
	for _, name := range names {
		object, err := dayindicator.BarsOfLabel(strings.TrimSpace(name))
		if err != nil {
			return nil, refuse.Invalidf("%s is no bar size: R and its ticks for a range (R30), or a length of time as Pine names it (45S, 1, 5)", name)
		}
		size, err := pine.CheckBars(object)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(found, size) {
			found = append(found, size)
		}
	}
	return found, nil
}

// base is the run that other sizes are made from, whichever of the family is named, with what its bars are made of.
func (s *Sizes) base(id string) (*family, *pyjson.Object, asked, error) {
	of, err := s.family(id)
	if err != nil {
		return nil, nil, asked{}, err
	}
	base := of.base.Text("id")
	if of.base == nil {
		return nil, nil, asked{}, refuse.NotPossiblef("The run these sizes were made from is gone: there is nothing to make another from")
	}
	if err := s.Runs.Sized(base); err != nil {
		return nil, nil, asked{}, err
	}
	request, err := s.Runs.RequestOf(base)
	if err != nil {
		return nil, nil, asked{}, err
	}
	made, err := s.Runs.SettingsOf(base)
	if err != nil {
		return nil, nil, asked{}, err
	}
	trading, err := settings.Read(made)
	if err != nil {
		return nil, nil, asked{}, err
	}
	restart, err := pine.RestartMinute(trading.RestartTime)
	if err != nil {
		return nil, nil, asked{}, err
	}
	zone, err := pytime.Zone(trading.Timezone)
	if err != nil {
		return nil, nil, asked{}, err
	}
	first, last, err := periodOf(request)
	if err != nil {
		return nil, nil, asked{}, err
	}
	rule := pine.ReadRule(request.In("source").In("rule"))
	return of, request, asked{
		asset: rule.Asset, side: rule.Side, history: int64(trading.HistoryDays.Float()) * daySeconds,
		days: replay.EngineDays(replay.Span{Start: first.At(0, 0, 0, zone).Unix(), End: last.Add(1).At(0, 0, 0, zone).Unix()}, restart),
	}, nil
}

func periodOf(request *pyjson.Object) (first, last pytime.Date, err error) {
	first, errFirst := pytime.ParseDate(request.Text("from"))
	last, errLast := pytime.ParseDate(request.Text("to"))
	return first, last, errors.Join(errFirst, errLast)
}

func (s *Sizes) quotes(asset pine.Asset) string {
	if asset.Provider != "capital" || s.Folder == "" || s.Label == nil {
		return ""
	}
	label := s.Label(asset.Key)
	if label == "" {
		return ""
	}
	return capital.QuotesFolder(s.Folder, label)
}

// secondsOf is how long a run took to make, nil when it does not say.
func secondsOf(run *pyjson.Object) *float64 {
	started, _, err := pytime.Parse(run.In("status").Text("started_at"))
	finished, _, other := pytime.Parse(run.In("status").Text("finished_at"))
	if err != nil || other != nil || finished.Before(started) {
		return nil
	}
	return new(finished.Sub(started).Seconds())
}

// Offer is what a run may be made again on: the sizes beside its own, or those named, each with its bars counted on the run's
// last sessions, about how long its run would take, and why none can be made on it.
func (s *Sizes) Offer(ctx context.Context, id string, names []string) (*pyjson.Object, error) {
	of, request, from, err := s.base(id)
	if err != nil {
		return nil, err
	}
	own, err := backtests.BarsOf(request)
	if err != nil {
		return nil, err
	}
	sizes := []pine.Bars{own}
	named, err := Read(names)
	if err != nil {
		return nil, err
	}
	if len(named) == 0 {
		named = Offered(own)
	}
	for _, size := range named {
		if size != own {
			sizes = append(sizes, size)
		}
	}
	counts, err := from.counts(ctx, s.Prices, s.quotes(from.asset), sizes)
	if err != nil {
		return nil, err
	}
	took := secondsOf(of.base)
	rows := make([]*pyjson.Object, len(sizes))
	for i, size := range sizes {
		var seconds any
		if took != nil && counts[0].ADay > 0 && counts[i].Refused == "" {
			seconds = pynum.Round(*took*counts[i].ADay/counts[0].ADay, 0)
		}
		rows[i] = pyjson.Obj("label", size.Label(), "bars", size.Object(), "own", i == 0, "taken", of.taken(size),
			"counted", counts[i].Object(), "seconds", seconds)
	}
	var why any
	if err := s.lockBox(request); err != nil {
		why = err.Error()
	}
	return pyjson.Obj("base", of.base.Get("id"), "name", of.base.Get("name"), "asset", from.asset.String(), "sizes", rows,
		"held", of.places(), "most", backtests.MostSizes, "experiment", s.joins(of), "refused", why), nil
}

// lockBox refuses to choose a size on the days that are kept for the last word on a candidate.
func (s *Sizes) lockBox(request *pyjson.Object) error {
	first, last, err := periodOf(request)
	if err != nil {
		return err
	}
	if s.Journal.InLockBox(first, last) {
		return refuse.NotPossiblef("This run holds days of the lock box (from %s): a size is never chosen on them. Run it on the days before",
			s.Journal.LockBox().From.String())
	}
	return nil
}

// joins is the open experiment that the sizes of a run are tries of: that of the run they are made from, else that of the
// first of them that has one. Null when there is none: a concluded one takes no more tries.
func (s *Sizes) joins(of *family) any {
	members := of.members
	if of.base != nil {
		members = append([]*pyjson.Object{of.base}, members...)
	}
	for _, run := range members {
		id := run.Text("experiment")
		if id == "" {
			continue
		}
		if found, err := s.Journal.Get(id); err == nil && found.Verdict == "" {
			return pyjson.Obj("id", found.ID, "title", found.Title, "family", found.Family)
		}
	}
	return nil
}

// Ask makes a run again on bars of these sizes, all of them or none.
func (s *Sizes) Ask(ctx context.Context, id string, names []string, by backtests.By) ([]*pyjson.Object, error) {
	of, request, from, err := s.base(id)
	if err != nil {
		return nil, err
	}
	if err := s.lockBox(request); err != nil {
		return nil, err
	}
	sizes, err := Read(names)
	if err != nil {
		return nil, err
	}
	if len(sizes) == 0 {
		return nil, refuse.Invalidf("Name the sizes to try: R30 for a range of 30 ticks, 45S or 5 for a length of time")
	}
	for _, size := range sizes {
		if of.taken(size) {
			return nil, refuse.NotPossiblef("%s is there already", size.Label())
		}
	}
	if held := of.places(); held+len(sizes) > backtests.MostSizes {
		return nil, refuse.NotPossiblef("%d sizes at most, the run's own included: %d are there", backtests.MostSizes, held)
	}
	own, err := backtests.BarsOf(request)
	if err != nil {
		return nil, err
	}
	all := append([]pine.Bars{own}, sizes...)
	counts, err := from.counts(ctx, s.Prices, s.quotes(from.asset), all)
	if err != nil {
		return nil, err
	}
	for i, count := range counts[1:] {
		if count.Refused != "" {
			return nil, refuse.NotPossiblef("%s: %s", sizes[i].Label(), count.Refused)
		}
	}
	base := of.base.Text("id")
	made, err := s.Runs.OtherSizes(base, sizes, by)
	if err != nil {
		return made, err
	}
	return made, s.keep(base, all, counts)
}

// AskAsOperator makes them for the operator: trials of the open experiment that is named, or of the one its sizes are tries of already.
func (s *Sizes) AskAsOperator(ctx context.Context, id string, names []string, experiment string) ([]*pyjson.Object, error) {
	of, err := s.family(id)
	if err != nil {
		return nil, err
	}
	by := backtests.By{Experiment: experiment}
	if experiment != "" {
		found, err := s.Journal.Get(experiment)
		if errors.Is(err, experiments.ErrUnknown) {
			return nil, refuse.NotFoundf("%s", err)
		}
		if err != nil {
			return nil, err
		}
		if found.Verdict != "" {
			return nil, refuse.NotPossiblef("The experiment “%s” is concluded: its sizes would be tries of nothing. Open another", found.Title)
		}
	} else if joins, is := s.joins(of).(*pyjson.Object); is {
		by.Experiment = joins.Text("id")
	}
	made, err := s.Ask(ctx, id, names, by)
	if err != nil {
		return nil, err
	}
	for _, run := range made {
		if by.Experiment == "" {
			break
		}
		if _, err := s.Journal.RecordRun(by.Experiment, run.Text("id"), run.Text("kind"), 1, false, backtests.SizeNote(run)); err != nil {
			return nil, err
		}
	}
	return made, nil
}

func (s *Sizes) counted(base string) *pyjson.Object {
	kept, _ := s.Runs.Kept(base, backtests.SizesFile)
	file, _ := kept.(*pyjson.Object)
	if version, _ := pyjson.Whole(file.Get("version")); version != fileVersion {
		return pyjson.Obj()
	}
	return file.In("sizes").Clone()
}

func (s *Sizes) keep(base string, sizes []pine.Bars, counts []Count) error {
	all := s.counted(base)
	for i, size := range sizes {
		all.Set(size.Label(), counts[i].Object())
	}
	return s.Runs.Keep(base, backtests.SizesFile, pyjson.Obj("version", fileVersion, "sizes", all))
}

// Family is a run and its other sizes, one beside the other: each as it stands, and once two are done, what they made of the
// same days.
func (s *Sizes) Family(ctx context.Context, id string) (*pyjson.Object, error) {
	of, err := s.family(id)
	if err != nil {
		return nil, err
	}
	counted := pyjson.Obj()
	base := of.base.Text("id")
	if of.base != nil {
		counted = s.counted(base)
	}
	members, against := make([]*Member, len(of.members)), 0
	for i, run := range of.members {
		if members[i], err = s.member(run, of.bars[i]); err != nil {
			return nil, err
		}
		members[i].Base, members[i].Count = run.Text("id") == base, counted.In(of.bars[i].Label())
		if members[i].Base || of.base == nil && run.Text("id") == id {
			against = i
		}
	}
	rows := make([]*pyjson.Object, len(members))
	for i, member := range members {
		rows[i] = member.row()
	}
	request, err := s.Runs.RequestOf(id)
	if err != nil {
		return nil, err
	}
	first, last, err := periodOf(request)
	if err != nil {
		return nil, err
	}
	var kinds *pyjson.Object
	if s.Kinds != nil {
		if kinds, err = s.Kinds(ctx, first, last); err != nil {
			return nil, err
		}
	}
	var compared any
	if found := Compared(members, against, kinds); found != nil {
		compared = found
	}
	return pyjson.Obj("base", of.base.Get("id"), "name", members[against].Run.Get("name"), "from", first.String(), "to", last.String(),
		"asset", request.In("chart").Get("asset"), "most", backtests.MostSizes, "held", of.places(),
		"experiment", s.joins(of), "sizes", rows, "compared", compared), nil
}

func (s *Sizes) member(run *pyjson.Object, size pine.Bars) (*Member, error) {
	member := &Member{Run: run, Bars: size}
	if stateOf(run) != string(backtests.Done) {
		return member, nil
	}
	id := run.Text("id")
	var err error
	if member.Days, err = s.Runs.Days(id); err != nil {
		return nil, err
	}
	if member.Trades, err = s.Runs.Trades(id); err != nil {
		return nil, err
	}
	if member.Signals, err = s.Runs.Signals(id); err != nil {
		return nil, err
	}
	if member.Judged, err = s.Runs.Judged(id); err != nil {
		return nil, err
	}
	member.Done = true
	return member, nil
}
