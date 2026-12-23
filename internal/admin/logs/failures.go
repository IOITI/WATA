package logs

import (
	"cmp"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pytext"
)

const (
	mostFailures = 10 // written a minute: more is a loop of them, not news
	aWhile       = time.Minute
	stackLines   = 12 // the first ones say where it failed, the rest is the framework's
)

// Failure is what the console says went wrong in one of its pages.
type Failure struct {
	Source         string  `json:"source" oneof:"boundary route"`
	Path           string  `json:"path" min_length:"1" max_length:"500" pattern:"^/"`
	Name           string  `json:"name" default:"Error" max_length:"200"`
	Message        string  `json:"message" default:"" max_length:"2000"`
	Stack          *string `json:"stack" max_length:"8000"`
	ComponentStack *string `json:"component_stack" max_length:"8000"`
}

// said is the failure as the log has it: where and what, then the stack and the components it came through, each line of
// them indented so that none reads as an entry of its own.
func (f *Failure) said() string {
	caught := "the shell"
	if f.Source == "route" {
		caught = "its route"
	}
	text := fmt.Sprintf("The interface failed at %s (caught by %s): %s: %s", oneLine(f.Path), caught, cmp.Or(oneLine(f.Name), "Error"), cmp.Or(oneLine(f.Message), "no message"))
	for _, part := range []struct {
		name  string
		lines *string
	}{{"Stack", f.Stack}, {"Components", f.ComponentStack}} {
		if part.lines != nil && pytext.Strip(*part.lines) != "" {
			text += "\n  " + part.name + ":\n" + indented(*part.lines)
		}
	}
	return text
}

func oneLine(text string) string { return strings.Join(pytext.Fields(text), " ") }

func indented(text string) string {
	var lines []string
	for _, line := range pytext.SplitLines(text) {
		if line = oneLine(line); line != "" {
			lines = append(lines, "    "+line)
		}
	}
	if more := len(lines) - stackLines; more > 0 {
		lines = append(lines[:stackLines], fmt.Sprintf("    … %d more", more))
	}
	return strings.Join(lines, "\n")
}

// Failures writes the pages' failures in the admin's log, a few a minute at most.
type Failures struct {
	Log *slog.Logger

	mu               sync.Mutex
	since            time.Time
	written, leftOut int
}

// Record writes a failure, or leaves it out.
func (f *Failures) Record(failure *Failure) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if now := time.Now(); f.since.IsZero() || now.Sub(f.since) >= aWhile {
		if f.leftOut > 0 {
			f.Log.Warn(fmt.Sprintf("%d more errors of the interface were left out in the minute before", f.leftOut))
		}
		f.since, f.written, f.leftOut = now, 0, 0
	}
	if f.written >= mostFailures {
		if f.leftOut == 0 {
			f.Log.Warn(fmt.Sprintf("More than %d errors of the interface in a minute: the next ones are left out", mostFailures))
		}
		f.leftOut++
		return
	}
	f.written++
	f.Log.Warn(failure.said())
}
