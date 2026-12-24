package releases

import (
	"cmp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// wentWrong are the states of a step of an apply that went wrong, and stateSaid is how each state is said, as on the page.
var (
	wentWrong = []string{"failed", "rolled_back", "not_ready"}
	stateSaid = map[string]string{
		"ready": "at work", "not_ready": "not seen at work", "failed": "did not stay up", "rolled_back": "put back",
		"held": "held back", "skipped": "not applied", "waiting": "waiting",
	}
	languages = map[string]string{"python": "Python", "go": "Go", "both": "Python and Go"}
)

// asker is who had something done.
func asker(record *pyjson.Object) string {
	if by := record.Get("by"); pyjson.Truthy(by) {
		return pytext.Str(by)
	}
	return "watadeploy"
}

// outcome is the message for an apply, a rollback, a full restart or a change of language that ended.
func outcome(record *pyjson.Object) string {
	steps := record.Objects("steps")
	reached := func(states ...string) bool {
		return slices.ContainsFunc(steps, func(step *pyjson.Object) bool { return slices.Contains(states, step.Text("state")) })
	}
	atWork, wrong := reached("ready"), pyjson.Truthy(record.Get("error")) || reached(wentWrong...)
	done := map[string]string{"apply": "applied", "rollback": "rolled back", "full": "restarted whole"}
	version, kind := pytext.Str(record.Get("version")), cmp.Or(done[record.Text("kind")], "applied")
	var head string
	switch {
	case record.Get("kind") == "runtime" && len(steps) > 0:
		head = moved(steps[0], atWork && !wrong)
	case wrong:
		head = "⚠️ WATA: " + version + " " + kind + " only in part"
	case atWork || len(steps) == 0:
		head = "🚀 WATA: " + version + " " + kind
	default:
		head = "⚠️ WATA: " + version + " not " + kind
	}
	lines := []string{head + ", by " + asker(record)}
	for _, step := range steps {
		state := cmp.Or(stateSaid[step.Text("state")], pytext.Str(step.Get("state")))
		said := pytext.Str(step.Get("container")) + ": " + state
		if detail := step.Get("detail"); pyjson.Truthy(detail) && step.Get("state") != "ready" {
			said += " (" + pytext.Str(detail) + ")"
		}
		lines = append(lines, said)
	}
	if wrong := record.Get("error"); pyjson.Truthy(wrong) {
		lines = append(lines, pytext.Str(wrong))
	}
	return strings.Join(lines, "\n")
}

// moved says that a container runs in the other language, or the console's backtests in another, or that it does not: a
// change of language is of one alone.
func moved(step *pyjson.Object, is bool) string {
	what, name := "runtime", pytext.Str(step.Get("container"))
	if pyjson.Truthy(step.Get("backtests_after")) {
		what, name = "backtests", "the backtests"
	}
	from, to := cmp.Or(languages[step.Text(what+"_before")], "?"), cmp.Or(languages[step.Text(what+"_after")], "?")
	image := step.Text("after")
	on := " from " + from + " to " + to + ", on " + image[strings.LastIndex(image, ":")+1:]
	if is {
		return "🚀 WATA: " + name + " moved" + on
	}
	return "⚠️ WATA: " + name + " not moved" + on
}

// cleanup is the message for a cleanup that ended.
func cleanup(record *pyjson.Object) string {
	if wrong := record.Get("error"); pyjson.Truthy(wrong) {
		return "⚠️ WATA: the cleanup asked by " + asker(record) + " was not made: " + pytext.Str(wrong)
	}
	removed := "none"
	if versions := texts(record.List("removed")); len(versions) > 0 {
		removed = strings.Join(versions, ", ")
	}
	lines := []string{
		"🧹 WATA: cleanup by " + asker(record),
		"Releases removed: " + removed,
		"Docker's build cache: " + megabytes(record.Get("build_cache_bytes")) + " given back",
		"Images no tag names: " + megabytes(record.Get("images_bytes")) + " given back",
	}
	for _, wrong := range texts(record.List("errors")) {
		lines = append(lines, "Not done: "+wrong)
	}
	return strings.Join(lines, "\n")
}

func texts(values []any) []string {
	said := make([]string, len(values))
	for i, value := range values {
		said[i] = pytext.Str(value)
	}
	return said
}

func megabytes(bytes any) string {
	if n, is := pyjson.Real(bytes); is {
		return pynum.Grouped(n/1e6, 1) + " MB"
	}
	return "an unknown amount"
}
