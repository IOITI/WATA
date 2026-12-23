// Package message writes what WATA says on Telegram: what became of a signal, step by step, and the report of the day.
//
// It writes from what it is given, and sends nothing: package telegram does. The operator reads these texts on a phone,
// and the admin's Report page shows the same figures.
package message

import (
	"strings"

	"github.com/IOITI/wata/internal/pytext"
)

// dedent takes away the blanks every line of a text begins with, and leaves nothing on a line of blanks alone: Python's
// textwrap.dedent, as it is since 3.14.
func dedent(text string) string {
	lines := strings.Split(text, "\n")
	blank := func(line string) bool { return pytext.Strip(line) == "" }
	margin, any := "", false
	for _, line := range lines {
		if blank(line) {
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		if !any {
			margin, any = indent, true
		}
		for !strings.HasPrefix(indent, margin) {
			margin = margin[:len(margin)-1]
		}
	}
	for i, line := range lines {
		if blank(line) {
			lines[i] = ""
		} else {
			lines[i] = line[len(margin):]
		}
	}
	return strings.Join(lines, "\n")
}
