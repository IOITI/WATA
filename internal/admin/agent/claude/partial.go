package claude

import (
	"errors"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
)

// A tool's input arrives in pieces, and the SDK reads what has come so far with jiter's partial mode: what is not
// finished is left out (a string with its key, a number cut short), what is open is closed with what it holds, and what
// follows a whole value is not read.

var (
	errCut  = errors.New("the text ends in the middle of a value")
	errJSON = errors.New("expected value")
)

// jiter refuses a value nested deeper than this.
const deepest = 200

type partial struct {
	text  string
	at    int
	depth int
}

// parsePartial is jiter.from_json(text, partial_mode=True).
func parsePartial(text string) (any, error) {
	p := &partial{text: text}
	value, err := p.value()
	// A container cut short holds what it has; a text that is only part of a string or a word is nothing.
	if errors.Is(err, errCut) && value != nil {
		return value, nil
	}
	return value, err
}

func (p *partial) space() {
	for p.at < len(p.text) && strings.IndexByte(" \t\n\r", p.text[p.at]) >= 0 {
		p.at++
	}
}

// next is the first byte that is no space, or errCut at the end.
func (p *partial) next() (byte, error) {
	p.space()
	if p.at >= len(p.text) {
		return 0, errCut
	}
	return p.text[p.at], nil
}

// value reads a value. With errCut a container is given too: what it holds; a scalar is not.
func (p *partial) value() (any, error) {
	first, err := p.next()
	if err != nil {
		return nil, err
	}
	switch first {
	case '{', '[':
		if p.depth++; p.depth > deepest {
			return nil, errJSON
		}
		defer func() { p.depth-- }()
		p.at++
		if first == '{' {
			return p.object()
		}
		return p.array()
	case '"':
		text, err := p.string()
		if err != nil {
			return nil, err
		}
		return text, nil
	case 't':
		return p.word("true", true)
	case 'f':
		return p.word("false", false)
	case 'n':
		return p.word("null", nil)
	}
	return p.number()
}

func (p *partial) word(word string, value any) (any, error) {
	rest := p.text[p.at:]
	if strings.HasPrefix(rest, word) {
		p.at += len(word)
		return value, nil
	}
	if strings.HasPrefix(word, rest) {
		return nil, errCut
	}
	return nil, errJSON
}

func digits(text string, at int) int {
	for at < len(text) && text[at] >= '0' && text[at] <= '9' {
		at++
	}
	return at
}

func (p *partial) number() (any, error) {
	start := p.at
	for _, word := range []string{"NaN", "Infinity", "-Infinity"} {
		rest := p.text[start:]
		if strings.HasPrefix(rest, word) {
			p.at += len(word)
			return pyjson.UnmarshalString(word)
		}
		if strings.HasPrefix(word, rest) {
			return nil, errCut
		}
	}
	at := start
	if p.text[at] == '-' {
		at++
	}
	// some reads one digit at least.
	some := func() error {
		end := digits(p.text, at)
		if end == at {
			if at >= len(p.text) {
				return errCut
			}
			return errJSON
		}
		at = end
		return nil
	}
	if at < len(p.text) && p.text[at] == '0' {
		at++
		if digits(p.text, at) != at {
			return nil, errJSON
		}
	} else if err := some(); err != nil {
		return nil, err
	}
	if at < len(p.text) && p.text[at] == '.' {
		at++
		if err := some(); err != nil {
			return nil, err
		}
	}
	if at < len(p.text) && (p.text[at] == 'e' || p.text[at] == 'E') {
		at++
		if at < len(p.text) && (p.text[at] == '+' || p.text[at] == '-') {
			at++
		}
		if err := some(); err != nil {
			return nil, err
		}
	}
	p.at = at
	return pyjson.UnmarshalString(p.text[start:at])
}

func hex4(text string) (rune, error) {
	var value rune
	// jiter looks for the four before it reads them.
	if len(text) < 4 {
		return 0, errCut
	}
	for i := range 4 {
		digit := strings.IndexByte("0123456789abcdef", text[i]|0x20)
		if digit < 0 || (text[i] < '0') {
			return 0, errJSON
		}
		value = value<<4 | rune(digit)
	}
	return value, nil
}

func (p *partial) string() (string, error) {
	start := p.at
	for at := start + 1; at < len(p.text); at++ {
		switch c := p.text[at]; {
		case c == '"':
			p.at = at + 1
			read, err := pyjson.UnmarshalString(p.text[start:p.at])
			if err != nil {
				return "", errJSON
			}
			text, _ := read.(string)
			return text, nil
		case c < 0x20:
			return "", errJSON
		case c == '\\':
			if at++; at >= len(p.text) {
				return "", errCut
			}
			if strings.IndexByte(`"\/bfnrt`, p.text[at]) >= 0 {
				continue
			}
			if p.text[at] != 'u' {
				return "", errJSON
			}
			high, err := hex4(p.text[at+1:])
			if err != nil {
				return "", err
			}
			at += 4
			switch {
			case high >= 0xDC00 && high < 0xE000:
				return "", errJSON
			case high >= 0xD800 && high < 0xDC00:
				// The other half of a pair must follow.
				rest := p.text[at+1:]
				if len(rest) < 2 {
					if strings.HasPrefix(`\u`, rest) {
						return "", errCut
					}
					return "", errJSON
				}
				if rest[:2] != `\u` {
					return "", errJSON
				}
				low, err := hex4(rest[2:])
				if err != nil {
					return "", err
				}
				if low < 0xDC00 || low >= 0xE000 {
					return "", errJSON
				}
				at += 6
			}
		}
	}
	return "", errCut
}

func (p *partial) array() (any, error) {
	items := []any{}
	for first := true; ; first = false {
		c, err := p.next()
		if err != nil {
			return items, err
		}
		if c == ']' {
			p.at++
			return items, nil
		}
		if !first {
			if c != ',' {
				// jiter ends a container where no separator follows an entry, and reads on in the one around it.
				return items, nil
			}
			p.at++
			if c, err = p.next(); err != nil {
				return items, err
			}
			if c == ']' {
				return nil, errJSON
			}
		}
		item, err := p.value()
		if err != nil {
			if !errors.Is(err, errCut) {
				return nil, err
			}
			if item != nil {
				items = append(items, item)
			}
			return items, err
		}
		items = append(items, item)
	}
}

func (p *partial) object() (any, error) {
	object := &pyjson.Object{}
	for first := true; ; first = false {
		c, err := p.next()
		if err != nil {
			return object, err
		}
		if c == '}' {
			p.at++
			return object, nil
		}
		if !first {
			if c != ',' {
				// jiter ends a container where no separator follows an entry, and reads on in the one around it.
				return object, nil
			}
			p.at++
			if c, err = p.next(); err != nil {
				return object, err
			}
		}
		if c != '"' {
			return nil, errJSON
		}
		name, err := p.string()
		if err != nil {
			if errors.Is(err, errCut) {
				return object, err
			}
			return nil, err
		}
		if c, err = p.next(); err != nil {
			return object, err
		}
		if c != ':' {
			return nil, errJSON
		}
		p.at++
		value, err := p.value()
		if err != nil {
			if !errors.Is(err, errCut) {
				return nil, err
			}
			// An open container stays, with what it holds; anything else goes with its key.
			if value != nil {
				object.Set(name, value)
			}
			return object, err
		}
		object.Set(name, value)
	}
}
