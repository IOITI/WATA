package initiative

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/admin/portfolios"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/experiments"
)

const (
	// reviewsADay is how many reviews are asked in a day (UTC) at most: each spends up to its limit of the month's budget.
	reviewsADay = 3
	maxTitle    = 80
)

// Skeptic asks a review of each kept conclusion of the experiment journal, one a look, and writes in the journal the
// verdict each review set.
type Skeptic struct {
	Jobs
	Log     *slog.Logger // under src.admin.agent_skeptic
	Journal *experiments.Journal
	// Prompt is what a review is asked, given the experiment.
	Prompt func(experiment *pyjson.Object) string
	file   jobFile
}

// NewSkeptic is the skeptic of an agent's folder.
func NewSkeptic(jobs Jobs, journal *experiments.Journal, prompt func(*pyjson.Object) string, log *slog.Logger) *Skeptic {
	return &Skeptic{Jobs: jobs, Log: log, Journal: journal, Prompt: prompt,
		file: jobFile{path: filepath.Join(jobs.Folder, "skeptic.json"), key: "experiments", kept: 400}}
}

// Keep looks every quarter of an hour, until ctx is done.
func (s *Skeptic) Keep(ctx context.Context) {
	keep(ctx, s.Agent, 15*time.Minute, s.Log, "skeptic's reviews", func(ctx context.Context) error {
		_, err := s.CatchUp(ctx)
		return err
	})
}

// kindOf is what a candidate is: a run, or a portfolio.
func kindOf(candidate string) string {
	if portfolios.IsID(candidate) {
		return "portfolio"
	}
	return "run"
}

// CatchUp writes the reviews over in the journal, then asks one kept conclusion's review, the market closed: the
// conversation asked, "" when none was.
func (s *Skeptic) CatchUp(ctx context.Context) (string, error) {
	if _, err := s.Settle(ctx); err != nil {
		return "", err
	}
	if !s.Settings.Skeptic.On {
		return "", nil
	}
	now := s.Now()
	config, err := s.config()
	if err != nil {
		return "", err
	}
	if hours.MarketOpen(config, now) {
		return "", nil
	}
	asked := s.file.read()
	today, count := stamp(now)[:10], 0
	for _, value := range asked.All() {
		entry, _ := value.(*pyjson.Object)
		if at, _ := entry.Get("at").(string); pyjson.Truthy(entry.Get("conversation")) && strings.HasPrefix(at, today) {
			count++
		}
	}
	if count >= reviewsADay {
		return "", nil
	}
	found, err := s.Journal.Experiments()
	if err != nil {
		return "", err
	}
	concluded := func(e *experiments.Experiment) string {
		text, _ := e.ConcludedAt.(string)
		return text
	}
	slices.SortStableFunc(found, func(a, b *experiments.Experiment) int { return strings.Compare(concluded(a), concluded(b)) })
	for _, experiment := range found {
		if experiment.Verdict != "kept" || !pyjson.Truthy(experiment.Candidate) || asked.Has(experiment.ID) ||
			experiment.Review.Len() > 0 {
			continue
		}
		candidate := pytext.Str(experiment.Candidate)
		title := experiment.Title
		if title == "" {
			title = experiment.ID
		}
		conversation, err := s.Agent.Create(ctx, Ask{
			Subject: pyjson.Obj("kind", kindOf(candidate), "id", experiment.Candidate), Prompt: s.Prompt(experiment.Object()), By: "skeptic",
			Model: pyjson.TextOrNull(s.Settings.Skeptic.Model), Effort: pyjson.TextOrNull(s.Settings.Skeptic.Effort),
			Job: pyjson.Obj("kind", "skeptic", "experiment", experiment.ID, "read_only", true, "backtests", 0,
				"max_usd", s.Settings.Skeptic.Dollars, "title", pytext.Head("Skeptic's review of "+title, maxTitle)),
		})
		var said, named string
		switch {
		case refuse.Is(err, refuse.NotPossible):
			// Paused, without a key, the month spent: asked again at the next look.
			s.Log.Info(fmt.Sprintf("The skeptic's review of experiment %s waits: %v", experiment.ID, err))
			return "", nil
		case refuse.Is(err, refuse.Invalid):
			said, named = err.Error(), "InvalidRequest("+pytext.Repr(err.Error())+")"
		case refuse.Is(err, refuse.NotFound):
			said, named = "No "+map[string]string{"run": "backtest", "portfolio": "portfolio"}[kindOf(candidate)]+" "+candidate, "UnknownRun("+pytext.Repr(candidate)+")"
		case err != nil:
			return "", err
		default:
			// One a look: each is a conversation of its own.
			return conversation, s.file.put(experiment.ID, pyjson.Obj("at", stamp(now), "conversation", conversation,
				"candidate", experiment.Candidate, "said", nil))
		}
		// Its candidate is gone: never asked again.
		s.Log.Info(fmt.Sprintf("The skeptic's review of experiment %s was not asked: %s", experiment.ID, named))
		if err := s.file.put(experiment.ID, pyjson.Obj("at", stamp(now), "conversation", nil,
			"candidate", experiment.Candidate, "refused", said)); err != nil {
			return "", err
		}
	}
	return "", nil
}

// Settle writes in the journal each review whose conversation is over: the verdict it set on its candidate (none, when
// it set none), and again once a later request of it sets one. It says how many were written.
func (s *Skeptic) Settle(ctx context.Context) (int, error) {
	written := 0
	for id, value := range s.file.read().All() {
		entry, _ := value.(*pyjson.Object)
		conversation := entry.Text("conversation")
		if conversation == "" || pyjson.Truthy(entry.In("said").Get("tone")) {
			continue
		}
		meta, err := s.Agent.Conversation(ctx, conversation)
		if err != nil && !refuse.Is(err, refuse.NotFound) {
			return written, err
		}
		if err == nil && underWay(meta) {
			continue
		}
		verdicts, err := jsonfile.Object(filepath.Join(s.Folder, "verdicts.json"))
		if err != nil {
			verdicts = nil
		}
		candidate := pytext.Str(entry.Get("candidate"))
		verdict := verdicts.In(kindOf(candidate) + ":" + candidate)
		if verdict.Get("conversation") != any(conversation) {
			verdict = nil
		}
		if entry.Get("said") != nil && verdict == nil {
			continue // written already without a verdict, and none since
		}
		tone, line := verdict.Get("tone"), verdict.Get("line")
		if _, err := s.Journal.RecordReview(id, conversation, textOrNil(tone), textOrNil(line)); err != nil {
			var refused *experiments.Refusal
			if !errors.As(err, &refused) {
				return written, err
			}
			s.Log.Warn(fmt.Sprintf("The skeptic's review of experiment %s could not be written: %v", id, err))
			continue
		}
		entry.Set("said", pyjson.Obj("tone", tone, "at", stamp(s.Now())))
		if err := s.file.put(id, entry); err != nil {
			return written, err
		}
		written++
	}
	return written, nil
}

func textOrNil(value any) *string {
	if text, is := value.(string); is {
		return &text
	}
	return nil
}

func underWay(meta *pyjson.Object) bool {
	status := meta.Get("status")
	return status == "queued" || status == "running" || status == "waiting"
}
