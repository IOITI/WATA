// Package pattern reads a regular expression as Python's re reads it, and looks for it with Go's regexp.
//
// A schema's pattern comes with the schema, often somebody else's: Go's search takes a time that grows with the text
// alone, where Python's can take one that doubles with each character. What it gives up is what Go's cannot look for: a
// look ahead or behind, a group met again... Such a pattern is refused aloud (Unsupported), never answered otherwise
// than Python would.
package pattern

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Pattern is a regular expression of Python's.
type Pattern struct {
	search      *regexp.Regexp
	ascii       bool  // it is Python's on a text of ASCII alone: Go's \b knows no other letter
	unsupported error // why Go cannot look for it, nil when it can
}

// Invalid is why a text is no regular expression.
type Invalid struct {
	Kind string // the exception Python raises: PatternError, but for a count too large (OverflowError)...
	Why  string
}

func (e *Invalid) Error() string { return e.Why }

// Unsupported is why an answer that Python has cannot be given here.
type Unsupported struct{ Why string }

func (e *Unsupported) Error() string { return "not looked for in Go: " + e.Why }

// Read is re.compile(text): an *Invalid error for what is no regular expression. One that Go cannot look for is read
// all the same, and refused once something is to be searched.
func Read(text string) (*Pattern, error) {
	r := reader{text: runes(text), names: map[string]int{}, groups: []group{{}}}
	whole, err := r.expression()
	if err != nil {
		return nil, err
	}
	w := writer{cannot: r.doubt}
	w.alternatives(whole, true)
	if w.cannot != "" {
		return &Pattern{unsupported: &Unsupported{w.cannot}}, nil
	}
	p := &Pattern{ascii: w.ascii}
	p.search, p.unsupported = compiled(w.out.String())
	return p, nil
}

func compiled(expression string) (*regexp.Regexp, error) {
	search, err := regexp.Compile(expression)
	if err != nil {
		return nil, &Unsupported{err.Error()} // it is too large
	}
	return search, nil
}

// Search is whether re.search finds the pattern in a text. It fails with an *Unsupported error, rather than answer
// otherwise than Python.
func (p *Pattern) Search(text string) (bool, error) {
	if p.unsupported != nil {
		return false, p.unsupported
	}
	if strings.IndexFunc(text, func(r rune) bool { return r >= utf8.RuneSelf }) < 0 {
		return p.search.MatchString(text), nil
	}
	if p.ascii {
		return false, &Unsupported{"\\b in a text of other letters than ASCII's"}
	}
	text, err := decodable(text)
	if err != nil {
		return false, err
	}
	return p.search.MatchString(text), nil
}

// Half of a pair of UTF-16 is a character to Python, which a document of JSON may hold ("\ud800"), and none that Go
// decodes. In the pattern and in the text alike it is moved to the end of the last private plane, where nobody writes.
const (
	firstHalf, lastHalf = 0xd800, 0xdfff
	firstMoved          = lastRune - (lastHalf - firstHalf)
)

// half is the half of a pair a text begins with, 0 when it begins otherwise: pyjson keeps it in three bytes.
func half(text string) rune {
	if len(text) < 3 || text[0] != 0xed || text[1]&0xe0 != 0xa0 || text[2]&0xc0 != 0x80 {
		return 0
	}
	return 0xd000 | rune(text[1]&0x3f)<<6 | rune(text[2]&0x3f)
}

func runes(text string) []rune {
	var all []rune
	for i := 0; i < len(text); {
		if r := half(text[i:]); r != 0 {
			all = append(all, r)
			i += 3
			continue
		}
		r, size := utf8.DecodeRuneInString(text[i:])
		all = append(all, r)
		i += size
	}
	return all
}

// decodable is a text with its halves moved.
func decodable(text string) (string, error) {
	all := runes(text)
	for i, r := range all {
		if r >= firstMoved {
			return "", &Unsupported{"a character of the last private plane"}
		}
		if r >= firstHalf && r <= lastHalf {
			all[i] = r - firstHalf + firstMoved
		}
	}
	return string(all), nil
}
