package pytext

import (
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
)

// Pretty is pprint.pformat(value, width=width, sort_dicts=False) of a value read from JSON: as ReprOf writes it when that
// holds in width characters, a member or a piece of text a line otherwise.
func Pretty(value any, width int) string {
	p := printer{width: width}
	p.value(value, 0, 0, 0)
	return p.out.String()
}

// printer is Python's PrettyPrinter. What it lays out starts at indent, leaves room for the allowance characters that
// close what holds it, and is level objects and lists deep.
type printer struct {
	out   strings.Builder
	width int
}

func (p *printer) value(value any, indent, allowance, level int) {
	whole := ReprOf(value)
	if Len(whole) > p.width-indent-allowance {
		switch v := value.(type) {
		case *pyjson.Object:
			p.object(v, indent, allowance, level+1)
			return
		case []any:
			p.list(v, indent, allowance, level+1)
			return
		case string:
			p.text(v, indent, allowance, level+1)
			return
		}
	}
	p.out.WriteString(whole)
}

func (p *printer) object(o *pyjson.Object, indent, allowance, level int) {
	p.out.WriteByte('{')
	left := o.Len()
	for key, member := range o.All() {
		name := Repr(key)
		p.out.WriteString(name + ": ")
		left--
		p.value(member, indent+1+Len(name)+2, p.room(left, allowance), level)
		p.next(left, indent+1)
	}
	p.out.WriteByte('}')
}

func (p *printer) list(list []any, indent, allowance, level int) {
	p.out.WriteByte('[')
	for i, member := range list {
		left := len(list) - 1 - i
		p.value(member, indent+1, p.room(left, allowance), level)
		p.next(left, indent+1)
	}
	p.out.WriteByte(']')
}

// room is what is kept after a member: for a comma, or for all that closes after the last one.
func (p *printer) room(left, allowance int) int {
	if left > 0 {
		return 1
	}
	return allowance + 1
}

// next goes to the line of the next member, when some are left.
func (p *printer) next(left, indent int) {
	if left > 0 {
		p.out.WriteString(",\n" + strings.Repeat(" ", indent))
	}
}

// text cuts a text at its ends of line, then between two words, each piece quoted. Alone, it stands in brackets.
func (p *printer) text(text string, indent, allowance, level int) {
	if text == "" {
		p.out.WriteString(Repr(text))
		return
	}
	if level == 1 {
		indent, allowance = indent+1, allowance+1
	}
	var pieces []string
	lines := linesOf(text, true)
	for i, line := range lines {
		room, last := p.width-indent, i == len(lines)-1
		whole := Repr(line)
		if last && Len(whole) <= room-allowance || !last && Len(whole) <= room {
			pieces = append(pieces, whole)
			continue
		}
		words := wordsOf(line)
		piece := ""
		for j, word := range words {
			if last && j == len(words)-1 {
				room -= allowance
			}
			if Len(Repr(piece+word)) <= room {
				piece += word
				continue
			}
			if piece != "" {
				pieces = append(pieces, Repr(piece))
			}
			piece = word
		}
		if piece != "" {
			pieces = append(pieces, Repr(piece))
		}
	}
	if len(pieces) == 1 {
		p.out.WriteString(pieces[0])
		return
	}
	if level == 1 {
		p.out.WriteByte('(')
	}
	p.out.WriteString(strings.Join(pieces, "\n"+strings.Repeat(" ", indent)))
	if level == 1 {
		p.out.WriteByte(')')
	}
}

// wordsOf is a text's words, each with the blanks after it: re.findall(r"\S*\s*", text), without its empty last one.
func wordsOf(text string) []string {
	var words []string
	start, blank := 0, false
	for i, r := range text {
		if blank && !IsSpace(r) {
			words = append(words, text[start:i])
			start = i
		}
		blank = IsSpace(r)
	}
	return append(words, text[start:])
}
