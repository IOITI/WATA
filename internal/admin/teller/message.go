package teller

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// What Telegram is given of an answer: its first lines, at most.
const saidChars = 700

// space is what Python's \s is: more than Go's.
const space = `[\x09-\x0d\x1c-\x20\x85\xa0\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]`

var (
	link    = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	marks   = regexp.MustCompile("(\\*\\*|__|`)")
	heading = regexp.MustCompile(`^#{1,6}` + space + `+`)
	// A table's rule under its header, or a rule between parts: nothing to say on Telegram.
	rule = regexp.MustCompile(strings.ReplaceAll(`^S*\|?S*:?-{3,}:?S*(\|S*:?-{3,}:?S*)*\|?S*$`, "S", space))
	gaps = regexp.MustCompile(`\n{3,}`)
)

// plainLines is Markdown in plain lines: a heading as its words, a table's row as its cells, its rule left out.
func plainLines(text string) string {
	lines := []string{}
	for _, line := range pytext.SplitLines(text) {
		if rule.MatchString(line) {
			continue
		}
		row := pytext.Strip(line)
		if pytext.Len(row) > 1 && strings.HasPrefix(row, "|") && strings.HasSuffix(row, "|") {
			cells := strings.Split(row[1:len(row)-1], "|")
			for i, cell := range cells {
				cells[i] = pytext.Strip(cell)
			}
			line = strings.Join(cells, " \u00b7 ")
		}
		lines = append(lines, heading.ReplaceAllString(line, ""))
	}
	return gaps.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
}

// SaidOf is an answer's first lines for Telegram: plain lines, its links as their words, its marks left out, cut at a
// line's end.
func SaidOf(text string) string {
	plain := pytext.Strip(marks.ReplaceAllString(link.ReplaceAllString(plainLines(text), "$1"), ""))
	if pytext.Len(plain) <= saidChars {
		return plain
	}
	cut := pytext.Head(plain, saidChars)
	// Where a line or a sentence last ends, in characters.
	end := -1
	for _, mark := range []string{"\n", ". "} {
		if at := strings.LastIndex(cut, mark); at >= 0 {
			end = max(end, pytext.Len(cut[:at]))
		}
	}
	if end > saidChars/2 {
		cut = pytext.Head(cut, end+1)
	}
	return strings.TrimRightFunc(cut, pytext.IsSpace) + " \u2026"
}

// ended is the sentence with its full stop, unless it ends on its own (a title cut short, a question, a reason's stop).
func ended(sentence string) string {
	for _, stop := range []string{".", "\u2026", "?", "!"} {
		if strings.HasSuffix(sentence, stop) {
			return sentence
		}
	}
	return sentence + "."
}

// or is the value when it says something, what is said instead when it does not.
func or(value any, instead string) string {
	if !pyjson.Truthy(value) {
		return instead
	}
	return pytext.Str(value)
}

func at(objects []*pyjson.Object, index any) *pyjson.Object {
	for _, object := range objects {
		if pyjson.Equal(object.Get("index"), index) {
			return object
		}
	}
	return nil
}

// waitingSaid is the proposals of a request still waiting for the operator, said in a line.
func waitingSaid(conversation *pyjson.Object, request any) string {
	ids := at(conversation.Objects("requests"), request).List("proposals")
	var titles []string
	found := false
	for _, proposal := range conversation.Objects("proposals") {
		if proposal.Get("status") != "proposed" {
			continue
		}
		for _, id := range ids {
			if pyjson.Equal(id, proposal.Get("id")) {
				found = true
				if pyjson.Truthy(proposal.Get("title")) {
					titles = append(titles, pytext.Str(proposal.Get("title")))
				}
				break
			}
		}
	}
	if !found {
		return ""
	}
	return "\n\nWaiting for you: " + ended(strings.Join(titles, "; "))
}

func underWay(status any) bool {
	return status == "queued" || status == "running" || status == "waiting"
}

// message is what Telegram is told of a note once there is something to tell; false while it is still under way, or
// when there is nothing to say.
func message(note, conversation *pyjson.Object) (string, bool, error) {
	kind := note.Text("kind")
	if kind == Line {
		text, is := note.Get("text").(string)
		return text, is, nil
	}
	title := or(conversation.Get("title"), "a conversation")
	where := ended("AI agent \u203a " + title)
	whole := ended("The whole of it: AI agent \u203a " + title)
	labelled := or(note.Get("label"), title)
	if kind == Task || kind == Routine {
		task := conversation.In("task")
		if state := task.Get("state"); state == nil || state == "working" {
			return "", false, nil
		}
		what := "\U0001f52c Research task \u201c" + title + "\u201d"
		if kind == Routine {
			what = "\U0001f501 Routine \u201c" + labelled + "\u201d"
		}
		conclusion := task.In("conclusion").Get("conclusion")
		if task.Get("state") == "done" && pyjson.Truthy(conclusion) {
			return what + " is done:\n\n" + SaidOf(pytext.Str(conclusion)) + "\n\n" + whole, true, nil
		}
		return what + " ended: " + ended(or(task.Get("ended_because"), "it stopped")) + " " + where, true, nil
	}
	request := note.Get("request")
	if !pyjson.Truthy(request) {
		request = int64(0)
	}
	if underWay(conversation.Get("status")) {
		return "", false, nil
	}
	asked := at(conversation.Objects("requests"), request)
	if asked == nil || underWay(asked.Get("status")) {
		return "", false, nil
	}
	text := ""
	if answer := asked.In("answer").Get("text"); pyjson.Truthy(answer) {
		text = pytext.Str(answer)
	}
	if kind == Debrief || kind == Briefing {
		mark, what := "\U0001f4dd", "debrief of"
		if kind == Briefing {
			mark, what = "\u2600\ufe0f", "briefing for"
		}
		day, err := time.Parse(time.DateOnly, note.Text("label"))
		if err != nil {
			return "", false, fmt.Errorf("invalid isoformat string: %s", pytext.ReprOf(note.Get("label")))
		}
		start := mark + " WATA's " + what + " " + day.Format("Mon 02 Jan")
		if text != "" {
			return start + ":\n\n" + SaidOf(text) + "\n\nThe whole of it: AI agent \u203a Activity.", true, nil
		}
		why := or(conversation.Get("error"), "it ended without an answer")
		return start + " could not be written: " + ended(why) + " AI agent \u203a Activity.", true, nil
	}
	reason := asked.Get("detail")
	if !pyjson.Truthy(reason) {
		reason = conversation.Get("error")
	}
	if !pyjson.Truthy(reason) {
		reason = asked.Get("status")
	}
	why := ended(pytext.Str(reason))
	if kind == Dossier || kind == Triage {
		mark, what := "\U0001f9fe", "go-live dossier"
		if kind == Triage {
			mark, what = "\U0001fa7a", "triage"
		}
		start := mark + " WATA's " + what + " of " + labelled
		if text != "" {
			return start + ":\n\n" + SaidOf(text) + waitingSaid(conversation, request) + "\n\n" + whole, true, nil
		}
		return start + " could not be written: " + why + " " + where, true, nil
	}
	if text != "" {
		return "\U0001f4ac WATA's AI agent answered \u201c" + title + "\u201d:\n\n" + SaidOf(text) +
			waitingSaid(conversation, request) + "\n\n" + whole, true, nil
	}
	return "\U0001f4ac WATA's AI agent could not answer \u201c" + title + "\u201d: " + why + " " + where, true, nil
}
