package endpoint

// What every call of a tool goes through: its size held, its time held or handed to a job, its refusal said, and a line of
// the call log.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/endpoint/protocol"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/research/experiments"
)

const (
	// What a tool answers into Claude's context, at most, and what an export (CSV) does: Claude Code saves that to a file.
	ContextChars = 32_000
	exportChars  = 2_000_000
	// Claude Code ends an HTTP call after 60 s: every tool answers before.
	toolTime = 50 * time.Second
)

// Tool is one tool as it is run.
type Tool struct {
	Name string
	// Export answers CSV, and may be far longer; Chars, when set, is its own limit.
	Export bool
	Chars  int
	// Jobs: its work may outlast a call, which then hands back a job.
	Jobs bool
	// Run gives what the tool answers: data to write as JSON, a text, or Pictured. The arguments are those the schema
	// names, converted, the defaults in place.
	Run func(ctx context.Context, arguments *pyjson.Object) (any, error)
}

// Pictured is an answer with a picture beside it.
type Pictured struct {
	Answer any // data, or its text once held to its size
	PNG    []byte
}

// Runner carries out the calls.
type Runner struct {
	Calls *Calls
	Jobs  *Jobs
	Log   *slog.Logger // says what went wrong that nobody expected (src.admin.mcp_server.budget)
}

// answered is an answer once held to its size.
type answered struct {
	text string
	png  []byte
}

func (a answered) blocks() protocol.Answer {
	content := []protocol.Block{{Text: a.text}}
	if a.png != nil {
		content = append(content, protocol.Block{PNG: a.png})
	}
	return protocol.Answer{Content: content}
}

// held runs a tool and holds its answer to its size. A panic is an error of the tool, not of the server.
func held(ctx context.Context, tool Tool, arguments *pyjson.Object) (result answered, err error) {
	defer func() {
		if fault := recover(); fault != nil {
			err = fmt.Errorf("panic: %v\n%s", fault, debug.Stack())
		}
	}()
	given, err := tool.Run(ctx, arguments)
	if err != nil {
		return answered{}, err
	}
	var png []byte
	if pictured, is := given.(Pictured); is {
		given, png = pictured.Answer, pictured.PNG
	}
	if done, is := given.(answered); is { // a job's, held already
		given, png = done.text, done.png
	}
	text, is := given.(string)
	if !is {
		written, err := pyjson.Marshal(given, pyjson.Style{Compact: true, Unicode: true})
		if err != nil {
			return answered{}, err
		}
		text = string(written)
	}
	limit := ContextChars
	if tool.Export {
		limit = exportChars
		if tool.Chars > 0 {
			limit = tool.Chars
		}
	}
	if length := pytext.Len(text); length > limit {
		return answered{}, refuse.NotPossiblef("The answer would be %s characters, over the %s this tool gives: "+
			"ask for fewer rows (limit, offset), a shorter period or less detail", Grouped(length), Grouped(limit))
	}
	return answered{text, png}, nil
}

// Grouped is a number with a comma between its thousands, as Python's {:,} writes it.
func Grouped(n int) string {
	text := strconv.Itoa(n)
	var b strings.Builder
	for i, digit := range text {
		if i > 0 && (len(text)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(digit)
	}
	return b.String()
}

// said is how a tool's error is logged and what Claude is told of it. atWork names a job of the caller still at work, in
// a refusal of something not possible now.
func (r *Runner) said(name string, err error, atWork *job) (outcome, detail, told string) {
	if refused, is := errors.AsType[*refuse.Error](err); is && refused.Kind != refuse.Unavailable {
		detail = refused.Said
		// A job_wait that is refused says the refusal of the job, never of another job.
		if atWork != nil && refused.Kind == refuse.NotPossible {
			detail += " (your job " + atWork.id + " of " + atWork.tool + " is at work: job_wait it)"
		}
		return "refused", detail, detail
	}
	// What the scripts and the rules refuse is said in their words.
	if errors.Is(err, pine.ErrNotFound) || errors.Is(err, pine.ErrInvalid) || errors.Is(err, pine.ErrConflict) {
		return "refused", err.Error(), err.Error()
	}
	// What the experiment journal refuses is said in its words.
	if refused, is := errors.AsType[*experiments.Refusal](err); is {
		return "refused", refused.Sentence, refused.Sentence
	}
	if postgres.Failed(err) {
		return "failed", "database unavailable", "The database is unavailable: try again in a while"
	}
	class := "RuntimeError"
	if named, is := errors.AsType[interface {
		error
		Kind() string
	}](err); is {
		class = named.Kind()
	}
	r.Log.Error("MCP tool "+name+" failed", "error", err)
	return "failed", class, "Unexpected error (" + class + ") in " + name + ": the admin's log has the details"
}

// Call carries out one call of a tool whose arguments were validated.
func (r *Runner) Call(ctx context.Context, tool Tool, arguments *pyjson.Object) protocol.Answer {
	started := time.Now()
	caller, known := CallerOf(ctx)
	who := ""
	var named any
	if known {
		who, named = caller.Name, caller.Name
	}
	record := func(outcome, detail string, took time.Duration) {
		r.Calls.Record(Call{Caller: named, Tool: tool.Name, Arguments: arguments, Outcome: outcome, Took: took, Detail: detail})
	}
	refused := func(err error) protocol.Answer {
		var atWork *job
		if tool.Jobs {
			atWork = r.Jobs.atWork(who)
		}
		outcome, detail, told := r.said(tool.Name, err, atWork)
		record(outcome, detail, time.Since(started))
		return protocol.Refusal("Error executing tool " + tool.Name + ": " + told)
	}
	if !tool.Jobs {
		within, cancel := context.WithTimeout(ctx, toolTime)
		defer cancel()
		type outcome struct {
			result answered
			err    error
		}
		done := make(chan outcome, 1)
		go func() {
			result, err := held(within, tool, arguments)
			done <- outcome{result, err}
		}()
		select {
		case got := <-done:
			if got.err == nil {
				record("ok", "", time.Since(started))
				return got.result.blocks()
			}
			if within.Err() == nil {
				return refused(got.err)
			}
		case <-within.Done():
		}
		if ctx.Err() != nil {
			record("cancelled", "", time.Since(started))
			return protocol.Refusal("Error executing tool " + tool.Name)
		}
		return refused(refuse.NotPossiblef("No answer within %d s: ask for less (a shorter period, fewer rows)", int(toolTime.Seconds())))
	}
	working := context.WithoutCancel(ctx)
	made := r.Jobs.start(tool.Name, who, func() (any, error) { return held(working, tool, arguments) })
	soon := time.NewTimer(r.Jobs.soon())
	defer soon.Stop()
	select {
	case <-made.done:
		r.Jobs.forget(made)
		if made.err != nil {
			return refused(made.err)
		}
		record("ok", "", time.Since(started))
		return made.result.(answered).blocks()
	case <-soon.C:
	case <-ctx.Done():
		record("cancelled", "", time.Since(started))
		return protocol.Refusal("Error executing tool " + tool.Name)
	}
	// Not done yet: it goes on, its end is logged, and job_wait gives its answer.
	go func() {
		<-made.done
		outcome, detail := "ok", "job "+made.id
		if made.err != nil {
			var problem string
			outcome, problem, _ = r.said(tool.Name, made.err, nil)
			detail += ": " + problem
		}
		record(outcome, detail, made.ended.Sub(made.started))
	}()
	record("job", "job "+made.id, time.Since(started))
	return answered{text: string(pyjson.MustMarshal(made.line(), pyjson.Style{Compact: true, Unicode: true}))}.blocks()
}

// JobWait gives the answer of a job once it is done, waiting seconds at most (45 at most), and what is said of it while it
// works.
func (r *Runner) JobWait(ctx context.Context, id string, seconds float64) (any, error) {
	caller, _ := CallerOf(ctx)
	found, err := r.Jobs.find(id, caller.Name)
	if err != nil {
		return nil, err
	}
	wait := time.NewTimer(time.Duration(max(0, min(seconds, r.Jobs.soon().Seconds())) * float64(time.Second)))
	defer wait.Stop()
	if !found.over() {
		select {
		case <-found.done:
		case <-wait.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if !found.over() {
		return found.line(), nil
	}
	return found.result, found.err
}

// Wait is JobWait for a caller in this process, which calls no tool for it: the answer as the call of the tool would have
// given it, a refusal said as the tool's (without the tool's name before it), and running while the work goes on.
func (r *Runner) Wait(ctx context.Context, tool, id string, seconds float64) (answer protocol.Answer, running bool, err error) {
	given, err := r.JobWait(ctx, id, seconds)
	switch {
	case ctx.Err() != nil:
		return protocol.Answer{}, false, ctx.Err()
	case err != nil:
		_, _, told := r.said(tool, err, nil)
		return protocol.Refusal(told), false, nil
	}
	if done, is := given.(answered); is {
		return done.blocks(), false, nil
	}
	return protocol.Answer{}, true, nil
}
