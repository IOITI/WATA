package protocol

import (
	"unicode/utf16"
	"unicode/utf8"
)

// What keeps a body from being JSON and where, in the words of the SDK's reader (pydantic's, jiter).

const (
	deepest = 200  // lists and objects one in another, besides the first
	longest = 4300 // characters of a whole number
)

const (
	noValue   = "expected value"
	noNumber  = "invalid number"
	noMore    = "EOF while parsing a value"
	noMoreOf  = "EOF while parsing a"
	badEscape = "invalid escape"
	loneHalf  = "lone leading surrogate in hex escape"
	cutHalf   = "unexpected end of hex escape"
)

// reading goes through a body. Each of its steps leaves at where it stopped, and gives why when it could not go on.
type reading struct {
	body  []byte
	at    int
	depth int
}

// unreadable is why a body is no JSON, "" for one that is.
func unreadable(body []byte) string {
	r := &reading{body: body}
	why := r.value()
	if why == "" {
		if _, more := r.next(); !more {
			return ""
		}
		why = "trailing characters"
	}
	line, begun := 1, 0
	for i := 0; i < len(body) && i <= r.at; i++ {
		if body[i] == '\n' {
			line, begun = line+1, i+1
		}
		if i == r.at {
			return at(why, line, i+1-begun)
		}
	}
	return at(why, line, max(0, len(body)-begun))
}

// next is the first character that is no blank, false at the end.
func (r *reading) next() (byte, bool) {
	for ; r.at < len(r.body); r.at++ {
		if c := r.body[r.at]; c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			return c, true
		}
	}
	return 0, false
}

// here is the character it is at, 0 at the end.
func (r *reading) here() byte {
	if r.at < len(r.body) {
		return r.body[r.at]
	}
	return 0
}

func (r *reading) value() string {
	c, is := r.next()
	switch {
	case !is:
		return noMore
	case r.depth > deepest:
		return "recursion limit exceeded"
	case c == '{':
		return r.within(r.object)
	case c == '[':
		return r.within(r.list)
	case c == '"':
		return r.text()
	case c == 't':
		return r.word("true")
	case c == 'f':
		return r.word("false")
	case c == 'n':
		return r.word("null")
	case c == 'N':
		return r.word("NaN")
	case c == 'I':
		return r.word("Infinity")
	case c == '-' || isDigit(c):
		return r.number()
	}
	return noValue
}

func (r *reading) within(read func() string) string {
	r.depth++
	defer func() { r.depth-- }()
	r.at++
	return read()
}

func (r *reading) list() string {
	for first := true; ; first = false {
		c, is := r.next()
		switch {
		case !is:
			return noMoreOf + " list"
		case c == ']':
			r.at++
			return ""
		case !first && c != ',':
			return "expected `,` or `]`"
		case !first:
			r.at++
			if c, is = r.next(); !is {
				return noMore
			} else if c == ']' {
				return "trailing comma"
			}
		}
		if why := r.value(); why != "" {
			return why
		}
	}
}

func (r *reading) object() string {
	for first := true; ; first = false {
		c, is := r.next()
		switch {
		case !is:
			return noMoreOf + "n object"
		case c == '}':
			r.at++
			return ""
		case !first && c != ',':
			return "expected `,` or `}`"
		case !first:
			r.at++
			if c, is = r.next(); !is {
				return noMore
			} else if c == '}' {
				return "trailing comma"
			}
		}
		if c != '"' {
			return "key must be a string"
		}
		if why := r.text(); why != "" {
			return why
		}
		if c, is = r.next(); !is {
			return noMoreOf + "n object"
		} else if c != ':' {
			return "expected `:`"
		}
		r.at++
		if why := r.value(); why != "" {
			return why
		}
	}
}

func (r *reading) word(word string) string {
	for i := range len(word) {
		if r.at == len(r.body) {
			return noMore
		}
		if r.body[r.at] != word[i] {
			return "expected ident"
		}
		r.at++
	}
	return ""
}

func (r *reading) number() string {
	begun := r.at
	if r.here() == '-' {
		r.at++
	}
	switch c := r.here(); {
	case r.at == len(r.body):
		return noMore
	case c == 'I':
		return r.word("Infinity")
	case c == '0':
		if r.at++; isDigit(r.here()) {
			return noNumber
		}
	case !isDigit(c):
		return noNumber
	}
	if r.digits(); r.at-begun > longest {
		r.at = begun + longest + 1
		return "number out of range"
	}
	if r.here() == '.' {
		r.at++
		if why := r.someDigits(); why != "" {
			return why
		}
	}
	if c := r.here(); c == 'e' || c == 'E' {
		r.at++
		if c := r.here(); c == '-' || c == '+' {
			r.at++
		}
		return r.someDigits()
	}
	return ""
}

func (r *reading) digits() {
	for isDigit(r.here()) {
		r.at++
	}
}

func (r *reading) someDigits() string {
	switch {
	case r.at == len(r.body):
		return noMore
	case !isDigit(r.here()):
		return noNumber
	}
	r.digits()
	return ""
}

func (r *reading) text() string {
	r.at++
	begun, says := r.at, []byte(nil)
	for ; r.at < len(r.body); r.at++ {
		switch c := r.body[r.at]; {
		case c == '"':
			if good := lettersOf(says); good < len(says) {
				r.at = begun + good + 1 // counted in what the text says, its escapes read
				return "invalid unicode code point"
			}
			r.at++
			return ""
		case c < ' ':
			return "control character (\\u0000-\\u001F) found while parsing a string"
		case c == '\\':
			letter, why := r.escape()
			if why != "" {
				return why
			}
			says = utf8.AppendRune(says, letter)
		default:
			says = append(says, c)
		}
	}
	return noMoreOf + " string"
}

// lettersOf is how many bytes are read as letters before one that is not.
func lettersOf(text []byte) int {
	for i := 0; i < len(text); {
		letter, size := utf8.DecodeRune(text[i:])
		if letter == utf8.RuneError && size == 1 {
			return i
		}
		i += size
	}
	return len(text)
}

// escape reads what follows a backslash, up to its last character. A letter of one byte is given for each of the short ones.
func (r *reading) escape() (letter rune, why string) {
	r.at++
	switch r.here() {
	case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
		return ' ', ""
	case 'u':
	default:
		if r.at >= len(r.body) {
			return 0, noMoreOf + " string"
		}
		return 0, badEscape
	}
	half, why := r.unit()
	switch {
	case why != "":
		return 0, why
	case half < 0xD800 || half > 0xDFFF:
		return half, ""
	case half >= 0xDC00:
		return 0, loneHalf
	}
	follows := r.body[r.at+1:]
	switch {
	case len(follows) == 0 || len(follows) == 1 && follows[0] == '\\':
		r.at = len(r.body)
		return 0, noMoreOf + " string"
	case follows[0] != '\\':
		r.at++
		return 0, cutHalf
	case follows[1] != 'u':
		r.at += 2
		return 0, cutHalf
	}
	r.at += 2
	other, why := r.unit()
	switch {
	case why != "":
		return 0, why
	case other < 0xDC00 || other > 0xDFFF:
		return 0, loneHalf
	}
	return utf16.DecodeRune(half, other), ""
}

// unit is the number that four letters after a u write.
func (r *reading) unit() (n rune, why string) {
	if len(r.body)-r.at < 5 {
		r.at = len(r.body)
		return 0, noMoreOf + " string"
	}
	for range 4 {
		r.at++
		switch c := rune(r.body[r.at]); {
		case c >= '0' && c <= '9':
			n = n<<4 + c - '0'
		case c >= 'a' && c <= 'f':
			n = n<<4 + c - 'a' + 10
		case c >= 'A' && c <= 'F':
			n = n<<4 + c - 'A' + 10
		default:
			return 0, badEscape
		}
	}
	return n, ""
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
