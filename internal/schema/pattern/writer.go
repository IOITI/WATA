package pattern

import (
	"strconv"
	"strings"
)

// writer writes an expression as Go's regexp reads it.
type writer struct {
	out    strings.Builder
	ascii  bool   // it is Python's on a text of ASCII alone
	cannot string // why Go cannot look for it
}

// alternatives writes some, last being whether nothing of the expression comes after them.
func (w *writer) alternatives(of []sequence, last bool) {
	for i, s := range of {
		if i > 0 {
			w.out.WriteByte('|')
		}
		for j, n := range s {
			w.node(n, last && j == len(s)-1)
		}
	}
}

func (w *writer) node(n node, last bool) {
	if n.why != "" {
		w.cannot = n.why
	}
	w.ascii = w.ascii || n.ascii
	switch n.op {
	case one:
		w.out.WriteString(n.set.String())
	case alternation:
		w.group(n, last)
	case repeat:
		w.group(n, last && n.max <= 1)
		w.out.WriteString(count(n.min, n.max))
	case textStart:
		w.out.WriteString(`\A`)
	case lineStart:
		w.out.WriteString(`(?m:^)`)
	case end:
		// Python's $ also stands before the newline a text ends with. Go cannot look at one without taking it, which
		// changes nothing where the expression ends.
		if !last {
			w.cannot = "a $ before the end of the pattern"
		}
		w.out.WriteString(`\n?\z`)
	case lineEnd:
		w.out.WriteString(`(?m:$)`)
	case textEnd:
		w.out.WriteString(`\z`)
	case boundary:
		w.out.WriteString(`\b`)
	case noBoundary:
		w.out.WriteString(`\B`)
	}
}

func (w *writer) group(n node, last bool) {
	w.out.WriteString("(?:")
	w.alternatives(n.of, last)
	w.out.WriteByte(')')
}

func count(least, most int) string {
	if most == endless {
		return "{" + strconv.Itoa(least) + ",}"
	}
	return "{" + strconv.Itoa(least) + "," + strconv.Itoa(most) + "}"
}
