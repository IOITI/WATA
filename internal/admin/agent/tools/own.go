package tools

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/charts"
	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/proposals"
	"github.com/IOITI/wata/internal/admin/agent/verdicts"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// ascii is json.dumps as it writes by default.
var ascii = pyjson.Style{}

// done notes the conclusion of a research task, and the hypotheses it leaves.
func (s *Session) done(arguments *pyjson.Object) (*loop.Answer, error) {
	if !s.task {
		return refused("This conversation is not a research task: answer the operator"), nil
	}
	today := pytime.DateOf(s.tools.config.Now().UTC().Add(24 * time.Hour))
	hypotheses := []any{}
	for number, one := range arguments.List("next_hypotheses") {
		given, _ := one.(*pyjson.Object)
		checked, err := s.tools.config.Hypothesis(given, today)
		if refuse.Is(err, refuse.Invalid) {
			return refused("Next hypothesis " + pytext.Str(number+1) + ": " + err.Error() +
				". Nothing was noted: call task_done again."), nil
		} else if err != nil {
			return nil, err
		}
		hypotheses = append(hypotheses, checked)
	}
	runs := []any{}
	for _, run := range arguments.List("runs_kept") {
		if !slices.ContainsFunc(runs, func(kept any) bool { return pyjson.Equal(kept, run) }) {
			runs = append(runs, run)
		}
	}
	var next any
	if text := pytext.Strip(arguments.Text("next_steps")); text != "" {
		next = text
	}
	answer, err := answered(pyjson.Obj("noted", true, "next",
		"Answer now with your conclusion: the task ends with this request."), ascii)
	if err == nil {
		answer.TaskDone = pyjson.Obj("conclusion", pytext.Strip(arguments.Text("conclusion")), "runs_kept", runs,
			"next_steps", next, "next_hypotheses", hypotheses)
	}
	return answer, err
}

// ask puts a research task's question to the operator.
func (s *Session) ask(arguments *pyjson.Object) (*loop.Answer, error) {
	if !s.task {
		return refused("This conversation is not a research task: ask the operator in your answer"), nil
	}
	choices := []any{}
	for _, one := range arguments.List("choices") {
		if choice := pytext.Strip(pytext.Str(one)); choice != "" {
			choices = append(choices, choice)
		}
	}
	answer, err := answered(pyjson.Obj("asked", true, "next",
		"End your answer now: the task waits for the operator's answer, and your next request starts with it."), ascii)
	if err == nil {
		answer.Question = pyjson.Obj("question", pytext.Strip(arguments.Text("question")),
			"why", pytext.Strip(arguments.Text("why")), "choices", choices)
	}
	return answer, err
}

// chart takes a chart to draw under the answer.
func (s *Session) chart(arguments *pyjson.Object) (*loop.Answer, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.charts >= charts.MaxCharts {
		return refused("This request drew " + pytext.Str(charts.MaxCharts) + " charts already: say the rest in words"), nil
	}
	chart, err := charts.Checked(arguments)
	var no *charts.Refused
	if errors.As(err, &no) {
		return refused(no.Error()), nil
	} else if err != nil {
		return nil, err
	}
	s.charts++
	answer, err := answered(pyjson.Obj("shown", chart.Get("title"), "next",
		"It is drawn under your answer: say what it shows."), unicodeJSON)
	if err == nil {
		answer.Chart = chart
	}
	return answer, err
}

// judged looks for the thing a verdict is about: why says it cannot be judged, "" when it is there.
func (s *Session) judged(ctx context.Context, about string) (why string, err error) {
	config := s.tools.config
	kind, thing, _ := strings.Cut(about, ":")
	switch kind {
	case "run":
		if config.Runs == nil {
			return "Backtests are switched off: there is no run to judge", nil
		}
		_, err := config.Runs.Get(thing)
		if refuse.Is(err, refuse.NotFound) {
			return "Nothing to judge: " + thing, nil
		}
		return "", err
	case "rule":
		if config.Rules == nil {
			return "There is no signal rule here", nil
		}
		_, err := config.Rules.Rule(thing)
		if errors.Is(err, pine.ErrNotFound) {
			return "Nothing to judge: " + err.Error(), nil
		}
		return "", err
	case "day":
		if _, err := pytime.Strptime(thing, "%Y-%m-%d"); err != nil {
			return "A day is day:YYYY-MM-DD", nil //nolint:nilerr // the refusal is the answer
		}
	case "portfolio":
		if config.PortfolioName == nil {
			return "Backtests are switched off: there is no portfolio to judge", nil
		}
		_, err := config.PortfolioName(thing)
		if refuse.Is(err, refuse.NotFound) {
			return "Nothing to judge: " + err.Error(), nil
		}
		return "", err
	case "luxalgo":
		if config.LuxAlgo == nil || config.LuxAlgo.Indicator == nil {
			return "LuxAlgo's tools are switched off here: there is no indicator to judge", nil
		}
		found, err := config.LuxAlgo.Indicator(ctx, thing)
		if err != nil {
			return "LuxAlgo could not be asked whether it has " + thing + ": " + err.Error(), nil //nolint:nilerr // told to the agent
		}
		if found == nil {
			return "LuxAlgo's Library has no indicator " + thing, nil
		}
	default:
		found, err := config.Position(ctx, thing)
		if err == nil && found == nil {
			return "WATA has no position " + thing, nil
		}
		return "", err
	}
	return "", nil
}

// verdict sets the verdict on a thing that exists: a run, a portfolio, a rule, a day, an indicator, a position WATA knows.
func (s *Session) verdict(ctx context.Context, arguments *pyjson.Object, request int) (*loop.Answer, error) {
	about := arguments.Text("about")
	why, err := s.judged(ctx, about)
	if err != nil {
		return nil, err
	} else if why != "" {
		return refused(why), nil
	}
	config := s.tools.config
	kept, err := config.Verdicts.Save(verdicts.Verdict{About: about, Tone: arguments.Text("tone"),
		Line: arguments.Text("line"), Conversation: s.conversation, Request: request,
		At: config.Now().UTC().Format("2006-01-02T15:04:05Z")})
	if err != nil {
		return nil, err
	}
	answer, err := answered(pyjson.Obj("set", about, "next", "Its page shows it now: say it in your answer too."), ascii)
	if err == nil {
		answer.Verdict = pyjson.Obj("about", kept.Get("about"), "tone", kept.Get("tone"), "line", kept.Get("line"))
	}
	return answer, err
}

// intOf is a whole number an argument gives: the schema takes 2.0 for one.
func intOf(value any) int64 {
	if number, is := pyjson.Number(value); is {
		return int64(number)
	}
	return 0
}

// describe writes a script's family and How it works, as this conversation's: every version kept, put back by the
// operator.
func (s *Session) describe(arguments *pyjson.Object) (*loop.Answer, error) {
	family, how := arguments.Get("family"), arguments.Get("how_it_works")
	if family == nil && how == nil {
		return refused("Give its family, its How it works, or both"), nil
	}
	config := s.tools.config
	for _, one := range []any{family, how} {
		if text, _ := one.(string); text != "" && config.Redact(text) != text {
			return refused("It reads as if it held a secret (a key, a token, an address): leave that out"), nil
		}
	}
	id := arguments.Text("script_id")
	write := func() (*pyjson.Object, error) {
		script, err := config.Scripts.Script(id)
		if err != nil {
			return nil, err
		}
		written := pyjson.Obj("described", id, "name", script.Name)
		if family != nil {
			details, err := config.Details.SetFamily(id, family, s.caller)
			if err != nil {
				return nil, err
			}
			written.Set("family", details.Get("family"))
		}
		if how != nil {
			saved, err := config.Details.SaveHow(id, arguments.Text("how_it_works"), intOf(arguments.Get("revision")), s.caller)
			if err != nil {
				return nil, err
			}
			written.Set("how_it_works_revision", saved.Get("revision"))
		}
		return written, nil
	}
	written, err := write()
	switch {
	case errors.Is(err, pine.ErrNotFound), refuse.Is(err, refuse.NotFound):
		return refused("No script " + id + ": pine_list lists them"), nil
	case errors.Is(err, pine.ErrConflict), refuse.Is(err, refuse.NotPossible):
		return refused(err.Error() + " with pine_get, then write from its revision"), nil
	case errors.Is(err, pine.ErrInvalid), refuse.Is(err, refuse.Invalid):
		return refused(err.Error()), nil
	case err != nil:
		return nil, err
	}
	written.Set("next", "Its page shows it now: ["+written.Text("name")+"](/ta/indicators/"+id+"?tab=how). Say what you "+
		"wrote in your answer.")
	return answered(written, ascii)
}

// remember saves or forgets an entry of the agent's memory: refused with a sentence otherwise.
func (s *Session) remember(name string, arguments *pyjson.Object, request int) (*loop.Answer, error) {
	memory := s.tools.config.Memory
	var entry *pyjson.Object
	var action string
	var err error
	if name == memorySave {
		entry, action, err = memory.Save(s.conversation, request, arguments.Text("name"), arguments.Text("kind"),
			arguments.Text("description"), arguments.Text("body"), arguments.Get("revision"))
	} else {
		entry, err = memory.Forget(s.conversation, request, arguments.Text("name"), arguments.Get("revision"),
			arguments.Text("why"))
		action = "forgotten"
	}
	if refuse.Is(err, refuse.Invalid) || refuse.Is(err, refuse.NotPossible) || refuse.Is(err, refuse.NotFound) {
		return refused(err.Error()), nil
	} else if err != nil {
		return nil, err
	}
	if action == "" {
		return answered(pyjson.Obj("unchanged", entry.Get("name"), "revision", entry.Get("revision")), ascii)
	}
	written := pyjson.Obj(action, entry.Get("name"), "next", "Say in your answer what you saved or forgot.")
	if action != "forgotten" {
		written.Set("revision", entry.Get("revision"))
	}
	answer, err := answered(written, unicodeJSON)
	if err == nil {
		answer.Memory = pyjson.Obj("name", entry.Get("name"), "action", action)
	}
	return answer, err
}

// propose records a proposal, which the operator applies or not.
func (s *Session) propose(ctx context.Context, name string, arguments *pyjson.Object, request int) (*loop.Answer, error) {
	made := s.tools.config.Proposals
	propose := map[string]func(string, int, *pyjson.Object) (*pyjson.Object, error){
		proposeScript: made.ForScript, proposeRule: made.ForRule, proposeSettings: made.ForSettings,
		proposeNewScript: made.ForNewScript, proposeNewRule: made.ForNewRule,
	}[name]
	if name == proposeAction {
		// A close is proposed on a position as WATA has it now (read here: the proposals read no database).
		var position *pyjson.Object
		if arguments.Text("action") == proposals.Close && pyjson.Truthy(arguments.Get("position_id")) {
			found, err := s.tools.config.Position(ctx, pytext.Str(arguments.Get("position_id")))
			if err != nil {
				return nil, err
			}
			position = found
		}
		propose = func(conversation string, request int, arguments *pyjson.Object) (*pyjson.Object, error) {
			return made.ForAction(conversation, request, arguments, position)
		}
	}
	if name == proposePortfolio {
		propose = func(conversation string, request int, arguments *pyjson.Object) (*pyjson.Object, error) {
			return made.ForPortfolio(ctx, conversation, request, arguments)
		}
	}
	proposal, err := propose(s.conversation, request, arguments)
	var no *proposals.Refused
	if errors.As(err, &no) {
		return refused(no.Error()), nil
	} else if err != nil {
		return nil, err
	}
	written := pyjson.Obj("proposal", proposal.Get("id"), "kind", proposal.Get("kind"), "next",
		"The operator sees it under your answer and applies it, or not: say what it changes and why.")
	if same := proposal.List("same"); len(same) > 0 {
		names := []string{}
		for _, one := range same {
			names = append(names, pytext.Str(one))
		}
		written.Set("left_out", "Already the live value: "+strings.Join(names, ", "))
	}
	answer, err := answered(written, unicodeJSON)
	if err == nil {
		answer.Proposal = proposal
	}
	return answer, err
}
