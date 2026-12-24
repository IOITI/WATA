package release

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
)

// The codes that watadeploy ends with.
const (
	done    = 0
	refused = 1 // or impossible: a rollback or a change of language that was held back is not done
	misused = 2
	stopped = 3 // by hand, or on a container that did not come back or was not seen at work
)

// Command is watadeploy, given the words written after its name. It gives the code to end with, and is stopped by Ctrl+C.
func Command(ctx context.Context, words []string, out, wrong io.Writer) int {
	ctx, stop := interruptible(ctx)
	defer stop()
	at, clock := here()
	h := &host{at: at, docker: dockerOf(at), clock: clock, say: func(line string) {
		_, _ = fmt.Fprintln(out, line) // a terminal that went away stops nothing that is under way
	}}
	return h.command(ctx, words, out, wrong)
}

// interruptible ends with Ctrl+C, but where whoever started this program had it ignored: a script does so for what it runs in
// its background, and Go would hear it all the same.
func interruptible(ctx context.Context) (context.Context, context.CancelFunc) {
	if signal.Ignored(os.Interrupt) {
		return context.WithCancel(ctx)
	}
	return signal.NotifyContext(ctx, os.Interrupt)
}

func (h *host) command(ctx context.Context, words []string, out, wrong io.Writer) int {
	a, err := read(words)
	if about := helpAsked(""); errors.As(err, &about) {
		_, _ = io.WriteString(out, helpOf(string(about)))
		return done
	}
	if err != nil {
		_, _ = fmt.Fprintln(wrong, err)
		return misused
	}
	code, err := h.run(ctx, a)
	switch {
	case errors.Is(err, context.Canceled):
		_, _ = fmt.Fprintln(wrong, "watadeploy: stopped by hand (watadeploy status says what runs)")
		return stopped
	case err != nil:
		_, _ = fmt.Fprintln(wrong, "watadeploy:", err)
		return refused
	}
	return code
}

func (h *host) run(ctx context.Context, a *asked) (int, error) {
	switch a.command {
	case "status", "plan":
		return done, h.sayPlan(ctx, a)
	case "apply":
		record, err := h.apply(ctx, wanted{a.services, a.force, a.platform}, errand{by: a.by, dump: !a.noDump})
		if err != nil {
			return refused, err
		}
		h.sayRecord(record)
		if a.json {
			h.say(string(pyjson.MustMarshal(record, pyjson.Style{Indent: 1, SortKeys: true})))
		}
		return codeOf(record), nil
	case "rollback":
		return h.ended(h.rollback(ctx, a.containers, errand{by: a.by, force: a.force}))
	case "runtime":
		if len(a.containers) == 0 {
			return done, h.sayLanguages(ctx)
		}
		container := a.containers[0]
		if a.language == "" {
			return refused, refusef("Which language for %s: %s or %s?", container, deploy.Python, deploy.Go)
		}
		return h.ended(h.switchTo(ctx, a.language, container, errand{by: a.by, force: a.force, dump: !a.noDump}))
	case "full":
		return h.ended(h.full(ctx, errand{by: a.by, force: a.force}))
	case "check-config":
		return h.sayConfig(ctx)
	case "check-image":
		passed, err := h.checkImage(ctx, a.version)
		if err != nil || !passed {
			return refused, err
		}
	case "serve-requests":
		served, err := h.serveRequests(ctx)
		if err != nil {
			return refused, err
		}
		h.say(strconv.Itoa(served) + " request(s) served")
	case "bootstrap":
		pinned, err := h.bootstrap(ctx)
		if err != nil {
			return refused, err
		}
		for _, name := range slices.Sorted(pinned.Keys()) {
			h.say(name + "=" + pinned.Text(name))
		}
	case "prune":
		return done, h.sayCleanup(ctx, a.keep)
	}
	return done, nil
}

// ended says what became of each container that was moved, and gives the code to end with.
func (h *host) ended(record *pyjson.Object, err error) (int, error) {
	if err != nil {
		return refused, err
	}
	h.sayRecord(record)
	return codeOf(record), nil
}

// moved are the steps of a record that this command made.
func moved(record *pyjson.Object) []*pyjson.Object {
	steps, _ := record.Get("steps").([]*pyjson.Object)
	return steps
}

func (h *host) sayRecord(record *pyjson.Object) {
	for _, step := range moved(record) {
		detail := step.Text("detail")
		if detail != "" {
			detail = ": " + detail
		}
		h.say("  " + step.Text("container") + ": " + step.Text("state") + detail)
	}
}

func codeOf(record *pyjson.Object) int {
	states := map[state]bool{}
	for _, step := range moved(record) {
		states[state(step.Text("state"))] = true
	}
	// What an apply finds held back waits for the next one. The two others are asked for now, and were not made.
	asForNow := record.Get("kind") == "rollback" || record.Get("kind") == "runtime"
	switch {
	case states[failed], states[rolledBack], states[notReady]:
		return stopped
	case asForNow && len(states) > 0 && !states[ready]:
		return refused
	}
	return done
}

// sayPlan says what the newest release changes, each container on its line, and writes it in the status.
func (h *host) sayPlan(ctx context.Context, a *asked) error {
	found, steps, err := h.plan(ctx, wanted{a.services, a.force, a.platform})
	if err != nil {
		return err
	}
	h.say("Newest release installed: " + found.newest)
	languages, err := h.languages(ctx)
	if err != nil {
		return err
	}
	for _, step := range steps {
		line := "  " + step.String()
		for _, one := range languages {
			if one.container == step.Container {
				line += map[string]string{deploy.Go: " [Go]", deploy.Both: " [both]"}[one.language]
				break
			}
		}
		h.say(line)
	}
	status, err := h.rewrite(ctx, news{facts: found, steps: steps})
	if err == nil && a.json {
		h.say(string(pyjson.MustMarshal(pyjson.Obj("plan", deploy.Summary(steps), "containers", status.Get("containers")),
			pyjson.Style{Indent: 1})))
	}
	return err
}

func (h *host) sayLanguages(ctx context.Context) error {
	languages, err := h.languages(ctx)
	for _, one := range languages {
		line := one.container + ": " + one.language
		if one.pinned != one.language {
			line += ", on trial when a switch was cut short: its pin says " + one.pinned + ", which the next apply puts back"
		}
		h.say(line)
	}
	if err != nil {
		return err
	}
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return err
	}
	h.say(backtestsName + ": " + pinned.language(backtestsName))
	h.say(toolsName + ": " + pinned.tools())
	return nil
}

func (h *host) sayConfig(ctx context.Context) (int, error) {
	uses, err := h.checkConfig(ctx)
	if err != nil {
		return refused, err
	}
	code := done
	for _, u := range uses {
		line := u.image
		line += map[string]string{deploy.Go: ", in Go", deploy.Both: ", in both"}[u.language]
		who := strings.Join(u.containers, ", ")
		if who == "" {
			who = "the newest release"
		}
		line += " (" + who + ") "
		if u.accepted {
			line += "accepts it"
		} else {
			line += "REFUSES it: " + u.detail
			code = refused
		}
		h.say(line)
	}
	return code, nil
}

func (h *host) sayCleanup(ctx context.Context, keep int) error {
	record, err := h.cleanup(ctx, keep, "watadeploy prune", "")
	if err != nil {
		return err
	}
	removed, _ := record.Get("removed").([]string)
	if len(removed) == 0 {
		removed = []string{"no release"}
	}
	h.say("Removed: " + strings.Join(removed, ", "))
	what := map[string]string{"images_bytes": "untagged images", "build_cache_bytes": "build cache"}
	for _, part := range slices.Backward(slices.Sorted(maps.Keys(what))) {
		if bytes, is := pyjson.Number(record.Get(part)); is {
			h.say(fmt.Sprintf("Given back, %s: %.1f MB", what[part], bytes/1e6))
		}
	}
	left, _ := record.Get("errors").([]string)
	for _, wrong := range left {
		h.say("Not done: " + wrong)
	}
	return nil
}
