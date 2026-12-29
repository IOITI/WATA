package tools

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/schema"
)

// The arguments of the endpoint's tools as Claude Code calls them, never offered to the agent: an answer it gives to one
// that the model gives all the same is left out before the endpoint sees it.
var droppedArguments = map[string][]string{
	"data_signals": {"format"}, "data_trades": {"format"}, "backtest_trades": {"format"}, "backtest_days": {"format"},
	"backtest_signals": {"format"}, "backtest_wait": {"seconds"}, "backtest_start": {"task_id"},
	"backtest_derive": {"task_id"}, "exp_new": {"task_id"},
}

var unicodeJSON = pyjson.Style{Unicode: true, Default: asText}

// asText is str() of what JSON has no form of: a moment or a day.
func asText(value any) (any, error) {
	switch value := value.(type) {
	case time.Time:
		return pytime.Text(value), nil
	case pytime.Date:
		return value.String(), nil
	}
	return pytext.Str(value), nil
}

// dumps is json.dumps(value, ensure_ascii=False, default=str).
func dumps(value any) (string, error) {
	written, err := pyjson.Marshal(value, unicodeJSON)
	return string(written), err
}

func said(text string) *loop.Answer    { return &loop.Answer{Text: text} }
func refused(text string) *loop.Answer { return &loop.Answer{Text: text, IsError: true} }

// answered is a sentence written as JSON.
func answered(value *pyjson.Object, style pyjson.Style) (*loop.Answer, error) {
	written, err := pyjson.Marshal(value, style)
	if err != nil {
		return nil, err
	}
	return said(string(written)), nil
}

// Call runs one call of the model's. A refusal is an answer that says so; an error is a failure nobody foresaw.
func (s *Session) Call(ctx context.Context, name string, arguments any, request int, progress func(string),
	stopping func() bool) (*loop.Answer, error) {
	t := s.tools
	place := slices.IndexFunc(t.definitions, func(one *pyjson.Object) bool { return one.Text("name") == name })
	if place < 0 {
		return refused("No tool " + pytext.Repr(name) + ": use the tools you were given"), nil
	}
	if s.readOnly && !t.ReviewsMay(name) {
		return refused(name + " changes something, and this review only reads: read what is there, and end with " +
			"set_verdict"), nil
	}
	given, is := arguments.(*pyjson.Object)
	if !is {
		written, err := pyjson.Marshal(arguments, pyjson.Style{})
		if err != nil {
			return nil, err
		}
		wrapped, err := pyjson.Marshal(pyjson.Obj("INVALID_JSON", string(written)), pyjson.Style{})
		return refused(string(wrapped)), err
	}
	if why, err := misfit(given, t.definitions[place].In("input_schema")); err != nil {
		return nil, err
	} else if why != "" {
		return refused(pytext.Head("INVALID_JSON: "+why, 2000)), nil
	}
	switch name {
	case taskDone:
		return s.done(given)
	case askOperator:
		return s.ask(given)
	case showChart:
		return s.chart(given)
	case setVerdict:
		return s.verdict(ctx, given, request)
	case describeScript:
		return s.describe(given)
	case memorySave, memoryForget:
		return s.remember(name, given, request)
	case proposeScript, proposeRule, proposeSettings, proposeNewScript, proposeNewRule, proposePortfolio, proposeAction:
		return s.propose(ctx, name, given, request)
	case opsHealth, opsLogs, opsTrading, opsChanges, opsEngine, opsRelease:
		return s.ops(ctx, name, given)
	case luxalgoTools, luxalgoCall, luxalgoSave, luxalgoView, luxalgoKnown:
		return s.picturesHeld(name, given, func(given *pyjson.Object) (*loop.Answer, error) {
			return s.luxalgo(ctx, name, given)
		})
	}
	if dropped := droppedArguments[name]; len(dropped) > 0 {
		given = given.Clone()
		for _, argument := range dropped {
			given.Delete(argument)
		}
	}
	if name == "backtest_wait" {
		return s.wait(ctx, given, progress, stopping)
	}
	return s.picturesHeld(name, given, func(given *pyjson.Object) (*loop.Answer, error) {
		if slices.Contains(studies, name) {
			s.tools.study.Lock()
			defer s.tools.study.Unlock()
		}
		return s.endpoint(ctx, name, given)
	})
}

// misfit says why the arguments do not fit a tool's schema, "" when they do.
func misfit(arguments, contents *pyjson.Object) (string, error) {
	read, err := schema.Read(contents)
	if err == nil {
		err = read.Check(arguments)
	}
	var wrong *schema.Error
	if errors.As(err, &wrong) {
		return wrong.Message, nil
	}
	return "", err
}

// picturesHeld runs a call whose tool may draw a picture: past the request's MaxPictures it is asked for its table alone.
func (s *Session) picturesHeld(name string, arguments *pyjson.Object,
	run func(*pyjson.Object) (*loop.Answer, error)) (*loop.Answer, error) {
	s.lock.Lock()
	full := s.pictures >= MaxPictures
	s.lock.Unlock()
	held := full && (name == "chart_view" || name == luxalgoView) &&
		(!arguments.Has("picture") || pyjson.Truthy(arguments.Get("picture")))
	if held {
		arguments = arguments.Clone().Set("picture", false)
	}
	answer, err := run(arguments)
	if err != nil {
		return nil, err
	}
	switch {
	case held:
		answer.Picture = nil
		if !answer.IsError {
			answer.Text += fmt.Sprintf("\n(No picture: this request had its %d. Read the table, or ask in a new request.)",
				MaxPictures)
		}
	case answer.Picture != nil:
		s.lock.Lock()
		s.pictures++
		s.lock.Unlock()
	}
	return answer, nil
}

// parsed is the JSON a text holds, nil when it holds none.
func parsed(text string) any {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		return nil
	}
	return value
}

// endpoint calls one of the research tools, and waits for the job it may hand back.
func (s *Session) endpoint(ctx context.Context, name string, arguments *pyjson.Object) (*loop.Answer, error) {
	result, err := s.tools.config.Research.Call(ctx, s.caller, name, arguments)
	if err != nil {
		return nil, err
	}
	text, picture := result.Text, result.Picture
	if result.IsError {
		if text == "" {
			text = name + " failed"
		}
		return refused(text), nil
	}
	answer := parsed(text)
	if running, job := isRunning(answer); running && pyjson.Truthy(job) {
		done, err := s.job(ctx, name, pytext.Str(job))
		if err != nil {
			return nil, err
		}
		if done.IsError {
			return refused(done.Text), nil
		}
		text, picture = done.Text, done.Picture
		answer = parsed(text)
	}
	object, _ := answer.(*pyjson.Object)
	text, tooLong, err := fitted(name, text, object)
	switch {
	case err != nil:
		return nil, err
	case tooLong:
		return refused(text), nil
	}
	made := made(name, text, object)
	if picture != nil {
		made.Picture = picture
		if object != nil {
			made.PictureTitle = object.In("picture").Get("title")
		}
	}
	return made, nil
}

// isRunning says whether an answer is that of a study still running, and its job.
func isRunning(answer any) (bool, any) {
	object, _ := answer.(*pyjson.Object)
	if object == nil {
		return false, nil
	}
	state, _ := object.Get("state").(string)
	return state == "running", object.Get("job")
}

// job waits for a study that outlasted its call to its end, a stop included (pine_save writes).
func (s *Session) job(ctx context.Context, name, job string) (Result, error) {
	for {
		answer, running, err := s.tools.config.Research.Wait(ctx, s.caller, name, job, jobStepSeconds)
		if err != nil || !running {
			return answer, err
		}
	}
}

// fitted cuts an answer to what the model reads at once. When it cannot, tooLong says so and the text is why.
func fitted(name, text string, answer *pyjson.Object) (string, bool, error) {
	limit, long := longAnswers[name]
	if !long {
		limit = AnswerChars
	}
	if name == "pine_get" && answer != nil {
		if versions := answer.List("versions"); len(versions) > shownVersions {
			written, err := pyjson.Marshal(answer.Clone().Set("versions", versions[len(versions)-shownVersions:]),
				pyjson.Style{Unicode: true, Compact: true})
			if err != nil {
				return "", false, err
			}
			text = string(written)
		}
	}
	if length := pytext.Len(text); length > limit {
		return fmt.Sprintf("The answer would be %s characters, over the %s you read at once: ask for fewer rows (limit, "+
			"offset), a shorter period or less detail", grouped(length), grouped(limit)), true, nil
	}
	return text, false, nil
}

// grouped is a number with a comma between its thousands, as Python's {:,} writes it.
func grouped(number int) string {
	text := fmt.Sprint(number)
	var parts []string
	for len(text) > 3 {
		parts = append(parts, text[len(text)-3:])
		text = text[:len(text)-3]
	}
	parts = append(parts, text)
	slices.Reverse(parts)
	return strings.Join(parts, ",")
}

// made is an answer of the endpoint's with what the request made by it.
func made(name, text string, answer *pyjson.Object) *loop.Answer {
	found := said(text)
	if answer == nil {
		return found
	}
	truthy := func(key string) bool { return pyjson.Truthy(answer.Get(key)) }
	kept := func(keys ...string) *pyjson.Object {
		object := &pyjson.Object{}
		for _, key := range keys {
			object.Set(key, answer.Get(key))
		}
		return object
	}
	switch {
	case (name == "backtest_start" || name == "backtest_derive") && truthy("id"):
		found.Runs = append(found.Runs, pytext.Str(answer.Get("id")))
	case name == "backtest_derive":
		for _, run := range answer.Objects("runs") { // one for each bar size
			found.Runs = append(found.Runs, run.Text("id"))
		}
	case name == "pine_save" && truthy("saved"):
		found.Script = kept("id", "name", "version")
	case name == "exp_new" && truthy("id"):
		found.Experiment = pytext.Str(answer.Get("id"))
	case name == "rule_shadow_save" && truthy("saved"):
		found.Rule = kept("id", "name", "mode")
	}
	return found
}

// wait is backtest_wait, looked at every waitStepSeconds until the runs end, waitSeconds at most, or a stop.
func (s *Session) wait(ctx context.Context, arguments *pyjson.Object, progress func(string), stopping func() bool,
) (*loop.Answer, error) {
	deadline := s.tools.config.Now().Add(waitSeconds * time.Second)
	for {
		answer, err := s.endpoint(ctx, "backtest_wait", arguments.Clone().Set("seconds", waitStepSeconds))
		if err != nil {
			return nil, err
		}
		var states *pyjson.Object
		if !answer.IsError {
			states, _ = parsed(answer.Text).(*pyjson.Object)
		}
		if states == nil || !pyjson.Truthy(states.Get("unfinished")) || !s.tools.config.Now().Before(deadline) ||
			stopping != nil && stopping() {
			return answer, nil
		}
		if progress != nil {
			progress(waiting(states))
		}
	}
}

// waiting is what a wait is at, for the pages: each run's state, its place in line and its progress.
func waiting(states *pyjson.Object) string {
	var parts []string
	for _, run := range states.Objects("runs") {
		id := pytext.Str(run.Get("id"))
		state := "?"
		if pyjson.Truthy(run.Get("state")) {
			state = pytext.Str(run.Get("state"))
		}
		progress := run.In("progress")
		switch {
		case state == "queued" && pyjson.Truthy(run.Get("position")):
			place, _ := pyjson.Whole(run.Get("position"))
			parts = append(parts, id+": "+ordinal(place)+" in line")
		case state == "running" && progress != nil && pyjson.Truthy(progress.Get("total")):
			phase := "running"
			if pyjson.Truthy(progress.Get("phase")) {
				phase = pytext.Str(progress.Get("phase"))
			}
			done := any(0)
			if progress.Has("done") {
				done = progress.Get("done")
			}
			parts = append(parts, id+": "+phase+", "+pytext.Str(done)+" of "+pytext.Str(progress.Get("total")))
		default:
			parts = append(parts, id+": "+state)
		}
	}
	return strings.Join(parts, "; ")
}

func ordinal(number int64) string {
	suffix := "th"
	if last := number % 100; last < 10 || last > 20 {
		switch number % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return fmt.Sprint(number) + suffix
}
