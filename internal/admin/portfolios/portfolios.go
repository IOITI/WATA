package portfolios

import (
	"context"
	"errors"
	"hash/fnv"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/assumed"
	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/portfolio"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/trials"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

// Service keeps the portfolios and reads them. Folder, Runs, Journal, Strategies and Now are needed.
type Service struct {
	Folder  string
	Runs    *backtests.Runs
	Journal *experiments.Journal
	// Strategies are the configurations as the day map reads them: each with the runs it is read from, the newest first and
	// each for the days that none before it covers. Those made without the day's caps are none of them.
	Strategies func(ctx context.Context) ([]*pyjson.Object, error)
	// Kinds are the types of the trading days of a period, nil when nothing types them.
	Kinds func(ctx context.Context, first, last pytime.Date) (*pyjson.Object, error)
	// Cause is what a cause of a strategy's bad days is noted on, as its page has it.
	Cause func(ctx context.Context, about, cause string) (*pyjson.Object, error)
	Now   func() time.Time

	changing sync.Mutex

	reading sync.Mutex
	days    map[string]map[string]*portfolio.Day // of a run that is done, which never changes
}

// mostRead is how many runs' days are held at once: past it, all are read again.
const mostRead = 1000

// daysOf are what a run made of each session it tested; none for one that is gone.
func (s *Service) daysOf(run string) (map[string]*portfolio.Day, error) {
	s.reading.Lock()
	defer s.reading.Unlock()
	if found, there := s.days[run]; there {
		return found, nil
	}
	rows, err := s.Runs.Days(run)
	if err == nil {
		var trades []*pyjson.Object
		if trades, err = s.Runs.Trades(run); err == nil {
			if s.days == nil || len(s.days) >= mostRead {
				s.days = map[string]map[string]*portfolio.Day{}
			}
			s.days[run] = portfolio.Days(rows, trades)
			return s.days[run], nil
		}
	}
	if errors.Is(err, backtests.ErrUnknown) || refuse.Is(err, refuse.NotFound) || refuse.Is(err, refuse.NotPossible) {
		return nil, nil
	}
	return nil, err
}

// member reads a configuration from its runs: a day from the newest that tested it.
func (s *Service) member(strategy *pyjson.Object, share float64) (*portfolio.Member, error) {
	found := &portfolio.Member{ID: strategy.Text("id"), Name: pytext.Str(strategy.Get("name")), Share: share, Days: map[string]*portfolio.Day{}}
	for _, run := range strategy.Objects("runs") {
		days, err := s.daysOf(run.Text("run"))
		if err != nil {
			return nil, err
		}
		for day, made := range days {
			if found.Days[day] == nil {
				found.Days[day] = made
			}
		}
	}
	return found, nil
}

// checked is what somebody asked for once it is held to what a portfolio is, its shares and its capital said.
func checked(asked Asked) (Asked, error) {
	members, err := checkedMembers(asked.Members)
	if err != nil {
		return asked, err
	}
	capital, err := checkedCapital(asked.Capital)
	if err != nil {
		return asked, err
	}
	asked.Members, asked.Capital = members, &capital
	return asked, limitsOf(asked.Loss, asked.Target)
}

// gathered is a portfolio as it can be computed, with the configurations it is made of.
type gathered struct {
	*portfolio.Portfolio
	of []*pyjson.Object
}

func (s *Service) gather(ctx context.Context, asked Asked) (*gathered, error) {
	strategies, err := s.Strategies(ctx)
	if err != nil {
		return nil, err
	}
	found := &gathered{Portfolio: &portfolio.Portfolio{Capital: *asked.Capital, Limits: portfolio.Limits{Loss: asked.Loss, Target: asked.Target},
		Locked: s.locked(), Seed: seedOf(asked.Members)}}
	motivated := []string{asked.Experiment}
	for _, share := range asked.Members {
		at := slices.IndexFunc(strategies, func(one *pyjson.Object) bool { return one.Text("id") == share.Configuration })
		if at < 0 {
			return nil, refuse.NotFoundf("No configuration %s with a finished run of one combination", share.Configuration)
		}
		member, err := s.member(strategies[at], share.Percent)
		if err != nil {
			return nil, err
		}
		found.Members, found.of = append(found.Members, member), append(found.of, strategies[at])
		motivated = append(motivated, strategies[at].Text("experiment"))
	}
	found.Motivating = s.motivating(motivated)
	if found.Models, err = s.models(found.of); err != nil {
		return nil, err
	}
	if days, _ := found.Shared(); len(days) > 0 {
		if found.Kinds, err = s.kinds(ctx, days); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func (s *Service) kinds(ctx context.Context, days []string) (*pyjson.Object, error) {
	if s.Kinds == nil || len(days) == 0 {
		return nil, nil
	}
	first, err := pytime.ParseDate(days[0])
	last, other := pytime.ParseDate(days[len(days)-1])
	if err := errors.Join(err, other); err != nil {
		return nil, err
	}
	return s.Kinds(ctx, first, last)
}

func (s *Service) locked() func(day string) bool {
	box := s.Journal.LockBox()
	if box == nil {
		return nil
	}
	return func(day string) bool { return day >= box.From.String() && (box.To == nil || day <= box.To.String()) }
}

// models are what the members rest on that nobody recorded, each once.
func (s *Service) models(of []*pyjson.Object) ([]assumed.Model, error) {
	var found []assumed.Model
	if slices.ContainsFunc(of, func(one *pyjson.Object) bool { return one.Get("modelled") == true }) {
		found = append(found, assumed.MadeUpTurbos)
	}
	for _, one := range of {
		run, err := s.Runs.Listed(one.Text("run"))
		if errors.Is(err, backtests.ErrUnknown) {
			continue // removed meanwhile
		}
		if err != nil {
			return nil, err
		}
		if slices.Contains(run.List("own_rules"), any(string(backtests.Limit))) {
			return append(found, assumed.LimitFill), nil
		}
	}
	return found, nil
}

// motivating are the days that gave these experiments their idea.
func (s *Service) motivating(ids []string) []string {
	days := []string{}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if found, err := s.Journal.Get(id); err == nil {
			for _, day := range found.MotivatedBy {
				days = append(days, pytext.Str(day))
			}
		}
	}
	slices.Sort(days)
	return slices.Compact(days)
}

// seedOf draws a portfolio's sessions the same way each time it is read.
func seedOf(members []Share) int64 {
	sum := fnv.New64a()
	for _, one := range members {
		_, _ = sum.Write([]byte(one.Configuration))
	}
	return int64(sum.Sum64() >> 1) //nolint:gosec // half of it: it stays positive
}

// Try reads what somebody asks for, and keeps nothing.
func (s *Service) Try(ctx context.Context, asked Asked) (*pyjson.Object, error) {
	asked, err := checked(asked)
	if err != nil {
		return nil, err
	}
	found, err := s.gather(ctx, asked)
	if err != nil {
		return nil, err
	}
	whole := found.Object()
	standings := make([]string, len(found.of))
	for i, line := range whole.Objects("members") {
		of := found.of[i]
		judged, err := s.Runs.Judged(of.Text("run"))
		if err != nil && !errors.Is(err, backtests.ErrUnknown) {
			return nil, err
		}
		if judged != nil {
			standings[i] = judged.Verdict.Tone
		}
		line.Set("run", of.Get("run")).Set("from", of.Get("from")).Set("to", of.Get("to")).Set("runs", len(of.Objects("runs"))).
			Set("stale", of.Get("stale")).Set("modelled", of.Get("modelled")).Set("nightly", of.Get("nightly")).
			Set("standing", pyjson.TextOrNull(standings[i]))
	}
	return whole.Set("judged", found.Checks(standings).Object()), nil
}

func askedOf(entry *pyjson.Object) Asked {
	capital, _ := pyjson.Real(entry.Get("capital"))
	screened, _ := pyjson.Whole(entry.Get("screened"))
	asked := Asked{Name: entry.Text("name"), Capital: &capital, Loss: orNil(entry.Get("loss_percent")), Target: orNil(entry.Get("target_percent")),
		Experiment: entry.Text("experiment"), Screened: screened}
	for _, one := range entry.Objects("members") {
		share, _ := pyjson.Real(one.Get("share"))
		asked.Members = append(asked.Members, Share{one.Text("configuration"), share})
	}
	return asked
}

func orNil(value any) *float64 {
	if x, is := pyjson.Real(value); is {
		return &x
	}
	return nil
}

// One is a portfolio that is kept, read whole.
func (s *Service) One(ctx context.Context, id string) (*pyjson.Object, error) {
	kept, err := s.read()
	if err != nil {
		return nil, err
	}
	at, err := placeOf(kept, id)
	if err != nil {
		return nil, err
	}
	entry := kept[at]
	whole, err := s.Try(ctx, askedOf(entry))
	if refuse.Is(err, refuse.NotFound) {
		return nil, refuse.NotPossiblef("%s: this portfolio can no longer be read", err) // it is there, a member of its is not
	}
	if err != nil {
		return nil, err
	}
	return whole.Set("kept", s.said(entry)).Set("revision", revisionOf(kept)), nil
}

// Name is a portfolio's.
func (s *Service) Name(id string) (string, error) {
	entry, err := s.entry(id)
	if err != nil {
		return "", err
	}
	return entry.Text("name"), nil
}

// said is a portfolio as it is kept, with its experiment named.
func (s *Service) said(entry *pyjson.Object) *pyjson.Object {
	of := entry.Clone()
	var experiment any
	if id := entry.Text("experiment"); id != "" {
		if found, err := s.Journal.Get(id); err == nil {
			experiment = pyjson.Obj("id", found.ID, "title", found.Title, "family", found.Family, "verdict", pyjson.TextOrNull(found.Verdict),
				"candidate", found.Candidate == any(entry.Text("id")))
		}
	}
	return of.Set("experiment", experiment)
}

// All are the portfolios that are kept, the newest first, each in a line, with the revision a change is made from.
func (s *Service) All(ctx context.Context) (*pyjson.Object, error) {
	kept, err := s.read()
	if err != nil {
		return nil, err
	}
	lines := []*pyjson.Object{}
	for _, entry := range slices.Backward(kept) {
		line := s.said(entry).Set("headline", nil).Set("why_not", nil)
		found, err := s.gather(ctx, askedOf(entry))
		switch {
		case err == nil:
			names := make([]any, len(found.Members))
			for i, member := range found.Members {
				names[i] = member.Name
			}
			line.Set("headline", found.Headline()).Set("names", names)
		case refuse.Is(err, refuse.NotFound):
			line.Set("why_not", err.Error()) // a configuration of its is gone
		default:
			return nil, err
		}
		lines = append(lines, line)
	}
	return pyjson.Obj("revision", revisionOf(kept), "portfolios", lines, "most", mostKept), nil
}

// Save keeps a portfolio: a try of the open experiment that is named, as many as the candidates it was chosen among.
func (s *Service) Save(ctx context.Context, asked Asked, by By) (*pyjson.Object, error) {
	asked, err := checked(asked)
	if err != nil {
		return nil, err
	}
	if asked.Screened < 0 || asked.Screened > 10_000 {
		return nil, refuse.Invalidf("A portfolio is chosen among 0 to 10000 candidates")
	}
	if asked.Experiment != "" {
		if asked.Experiment, err = trials.Of(s.Journal, asked.Experiment); err != nil {
			return nil, err
		}
	}
	found, err := s.gather(ctx, asked)
	if err != nil {
		return nil, err
	}
	if days, _ := found.Shared(); len(days) == 0 {
		return nil, refuse.NotPossiblef("There is no session that all of them tested: nothing can be said of them together")
	}
	made, err := s.add(asked, by)
	if err != nil {
		return nil, err
	}
	note := "a portfolio made by hand"
	if asked.Screened > 0 {
		note = "a portfolio chosen among the candidates that were screened"
	}
	if err := trials.Count(s.Journal, asked.Experiment, pyjson.Obj("id", made.Get("id"), "kind", "portfolio"), max(1, asked.Screened), note); err != nil {
		return nil, err
	}
	return s.said(made), nil
}

// Judged is how far a portfolio can be believed.
func (s *Service) Judged(ctx context.Context, id string) (*verdict.Judgement, *pyjson.Object, error) {
	whole, err := s.One(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	judged := &verdict.Judgement{}
	for _, check := range whole.In("judged").Objects("checks") {
		judged.Checks = append(judged.Checks, verdict.Check{ID: check.Text("id"), Label: check.Text("label"), State: check.Text("state"), Detail: check.Text("detail")})
	}
	judged.Verdict = verdict.Of(judged.Checks)
	return judged, whole, nil
}
