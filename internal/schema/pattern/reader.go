package pattern

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// flags change how an expression is read, or how it matches: (?i) and its like, for all of it or for a group.
type flags int

const (
	ignoreCase flags = 1 << iota
	locale
	multiline
	dotAll
	verbose
	onlyASCII
	anyLetter

	alphabets = onlyASCII | locale | anyLetter // of which one at a time holds
)

var flagsOf = map[rune]flags{'i': ignoreCase, 'L': locale, 'm': multiline, 's': dotAll, 'x': verbose, 'a': onlyASCII, 'u': anyLetter}

// within is what holds in a group that turns some on and others off.
func (f flags) within(on, off flags) flags {
	if on&alphabets != 0 {
		f &^= alphabets
	}
	return (f | on) &^ off
}

// op is what a part of an expression does.
type op int

const (
	one op = iota // takes one character of a set
	alternation
	repeat
	other // what Go cannot do
	// The rest takes nothing, and says where it stands: it is never repeated.
	textStart
	lineStart
	end // $: the end of the text, or before the newline it ends with
	lineEnd
	textEnd
	boundary
	noBoundary
)

// node is a part of an expression.
type node struct {
	op    op
	set   set        // the characters one of which it takes
	of    []sequence // a group's alternatives, or the one thing repeated
	min   int
	max   int
	width width
	ascii bool   // it is Go's too on a text of ASCII alone
	why   string // why Go cannot look for it
}

type sequence []node

// width is the fewest and the most characters something takes, unbounded standing for all that is wider than what can
// be looked for behind.
type width struct{ least, most int }

const (
	endless      = 1<<32 - 1 // the count of a repeat that has none, and Python's largest
	widestBehind = 1<<32 - 1
	unbounded    = 1 << 40
	mostGroups   = 1<<30 - 1 // from which a group's number is none, whatever follows
	deepest      = 480       // groups in one another, where Python's own recursion ends
)

func times(n, count int) int {
	if n > 0 && count > unbounded/n {
		return unbounded
	}
	return n * count
}

func (w width) then(next width) width {
	return width{min(w.least+next.least, unbounded), min(w.most+next.most, unbounded)}
}

func (s sequence) width() (w width) {
	for _, n := range s {
		w = w.then(n.width)
	}
	return w
}

func widthOf(alternatives []sequence) width {
	w := alternatives[0].width()
	for _, s := range alternatives[1:] {
		next := s.width()
		w = width{min(w.least, next.least), max(w.most, next.most)}
	}
	return w
}

// token is a character of the expression, or the one after a backslash.
type token struct {
	r       rune
	escaped bool
	end     bool // nothing is left
}

type group struct {
	closed bool
	width  width
}

// reader reads an expression, a token ahead as Python does. The first thing wrong ends it: nothing is left to read
// from then on.
type reader struct {
	text  []rune
	at    int // after the next token
	start int // of the next token
	next  token
	err   error

	flags   flags // those of the whole expression
	groups  []group
	names   map[string]int
	behind  int    // inside a look behind, how many groups were open or closed before it; 0 outside
	largest int    // of the numbers a condition asks about, known to be a group's or not once all is read
	loose   bool   // a look behind may take texts of several lengths
	doubt   string // why this package cannot say whether it is an expression
	depth   int
}

func (r *reader) fail(why string) { r.failAs("PatternError", why) }

func (r *reader) failAs(kind, why string) {
	if r.err == nil {
		r.err = &Invalid{kind, why}
	}
	r.at, r.next = len(r.text), token{end: true}
}

func (r *reader) advance() {
	r.start = r.at
	if r.at >= len(r.text) {
		r.next = token{end: true}
		return
	}
	r.next = token{r: r.text[r.at]}
	r.at++
	if r.next.r != '\\' {
		return
	}
	if r.at >= len(r.text) {
		r.fail("bad escape (end of pattern)")
		return
	}
	r.next = token{r: r.text[r.at], escaped: true}
	r.at++
}

func (r *reader) take() token {
	t := r.next
	r.advance()
	return t
}

func (r *reader) is(c rune) bool { return r.next == token{r: c} }

func (r *reader) match(c rune) bool {
	if !r.is(c) {
		return false
	}
	r.advance()
	return true
}

// while takes the characters among some that come next, so many at most.
func (r *reader) while(among string, most int) string {
	var taken strings.Builder
	for ; most > 0 && !r.next.end && !r.next.escaped && strings.ContainsRune(among, r.next.r); most-- {
		taken.WriteRune(r.take().r)
	}
	return taken.String()
}

// until takes a name, up to what ends it.
func (r *reader) until(end rune) string {
	var name strings.Builder
	for !r.is(end) {
		if r.next.end {
			r.fail("missing " + string(end) + ", unterminated name")
			return ""
		}
		if t := r.take(); t.escaped {
			name.WriteString(`\` + string(t.r))
		} else {
			name.WriteRune(t.r)
		}
	}
	r.advance()
	if name.Len() == 0 {
		r.fail("missing name")
	}
	return name.String()
}

// expression reads all of it.
func (r *reader) expression() ([]sequence, error) {
	r.advance()
	whole := r.alternatives(0, true)
	switch {
	case r.err != nil:
	case r.flags&onlyASCII != 0 && r.flags&anyLetter != 0:
		r.failAs("ValueError", "ASCII and UNICODE flags are incompatible")
	case !r.next.end:
		r.fail("unbalanced parenthesis")
	case r.largest >= len(r.groups):
		r.fail("invalid group reference " + strconv.Itoa(r.largest))
	case r.loose:
		r.fail("look-behind requires fixed-width pattern")
	}
	return whole, r.err
}

// alternatives reads a|b|c, the whole expression or what a group holds.
func (r *reader) alternatives(f flags, whole bool) []sequence {
	if r.depth++; r.depth > deepest {
		r.failAs("RecursionError", "maximum recursion depth exceeded")
	}
	defer func() { r.depth-- }()
	all := []sequence{r.sequence(f, whole)}
	for r.match('|') {
		if whole {
			f = r.flags // which the first of them may begin with
		}
		all = append(all, r.sequence(f, false))
	}
	return all
}

// sequence reads one thing after the other, up to the end of the alternative. The flags of the whole expression may
// stand at its start alone.
func (r *reader) sequence(f flags, start bool) sequence {
	var s sequence
	for !r.next.end && !r.is('|') && !r.is(')') {
		t := r.take()
		if f&verbose != 0 && !t.escaped {
			if strings.ContainsRune(" \t\n\r\v\f", t.r) {
				continue
			}
			if t.r == '#' {
				for !r.next.end && !r.is('\n') {
					r.advance()
				}
				r.advance()
				continue
			}
		}
		if t.escaped {
			s = append(s, r.escape(t.r, f))
			continue
		}
		switch t.r {
		case '[':
			s = append(s, r.characters(f))
		case '.':
			any := newline.others()
			if f&dotAll != 0 {
				any = set{0, lastRune}
			}
			s = append(s, node{op: one, set: any, width: width{1, 1}})
		case '^':
			s = append(s, place(f, textStart, lineStart))
		case '$':
			s = append(s, place(f, end, lineEnd))
		case '?', '*', '+', '{':
			s = r.repeated(s, t.r, f)
		case '(':
			n, comment, on := r.parenthesis(f)
			switch {
			case comment:
			case on != 0:
				if !start || len(s) > 0 {
					r.fail("global flags not at the start of the expression")
				}
				r.flags |= on
				f = r.flags
			default:
				s = append(s, n)
			}
		default:
			s = append(s, taking(set{t.r, t.r}, nil, false, f))
		}
	}
	return s
}

func place(f flags, ofText, ofLine op) node {
	if f&multiline != 0 {
		return node{op: ofLine}
	}
	return node{op: ofText}
}

// taking is what takes one character among those written and those of some classes, or one that is none of them.
func taking(written set, classes []set, none bool, f flags) node {
	n := node{op: one, width: width{1, 1}}
	switch {
	case f&ignoreCase == 0:
	case f&onlyASCII != 0:
		written = written.bothCases()
	case written.ascii():
		written = written.anyCase()
	default:
		n.why = "(?i) over other letters than ASCII's"
	}
	n.set = join(append(classes, written)...)
	if none {
		n.set = n.set.others()
	}
	return n
}

// class is what \d, \w or \s stands for, or the others for \D, \W and \S.
func class(letter rune, f flags) set {
	var s set
	switch ascii := f&onlyASCII != 0; unicode.ToLower(letter) {
	case 'd':
		if s = asciiDigits; !ascii {
			s = digits()
		}
	case 'w':
		if s = asciiWord; !ascii {
			s = word()
		}
	case 's':
		if s = asciiSpaces; !ascii {
			s = spaces()
		}
	default:
		return nil
	}
	if unicode.IsUpper(letter) {
		return s.others()
	}
	return s
}

// escape reads what a backslash and a letter stand for, outside a set.
func (r *reader) escape(letter rune, f flags) node {
	switch letter {
	case 'A':
		return node{op: textStart}
	case 'Z', 'z':
		return node{op: textEnd}
	case 'b':
		return node{op: boundary, ascii: f&onlyASCII == 0}
	case 'B':
		return node{op: noBoundary, ascii: f&onlyASCII == 0}
	}
	if s := class(letter, f); s != nil {
		return node{op: one, set: s, width: width{1, 1}}
	}
	if letter >= '1' && letter <= '9' {
		return r.reference(letter, f)
	}
	return r.literal(letter, f)
}

// reference reads the number of a group met again; three digits of an octal number are a character.
func (r *reader) reference(digit rune, f flags) node {
	number := string(digit)
	if more := r.while("0123456789", 1); more != "" {
		number += more
		if digit < '8' && more < "8" && !r.next.escaped && r.next.r >= '0' && r.next.r <= '7' && !r.next.end {
			number += string(r.take().r)
			code, _ := strconv.ParseInt(number, 8, 32)
			if code > 0o377 {
				r.fail("octal escape value outside of range 0-0o377")
			}
			return taking(set{rune(code), rune(code)}, nil, false, f)
		}
	}
	n, _ := strconv.Atoi(number)
	if n >= len(r.groups) {
		r.fail("invalid group reference " + number)
		return node{}
	}
	return r.again(n)
}

// again is a group met again, which must be closed, and before the look behind it is asked in.
func (r *reader) again(n int) node {
	r.closedBefore(n)
	if !r.groups[n].closed {
		r.fail("cannot refer to an open group")
	}
	return node{op: other, width: r.groups[n].width, why: "a group met again"}
}

// closedBefore holds a group named in a look behind to be one that was closed before it.
func (r *reader) closedBefore(n int) {
	if r.behind == 0 {
		return
	}
	if n >= len(r.groups) || !r.groups[n].closed {
		r.fail("cannot refer to an open group")
	} else if n >= r.behind {
		r.fail("cannot refer to group defined in the same lookbehind subpattern")
	}
}

const hexDigits, octalDigits = "0123456789abcdefABCDEF", "01234567"

// literal is the character a backslash and what follows it stand for, in a set and outside.
func (r *reader) literal(letter rune, f flags) node {
	c, named := r.character(letter)
	n := taking(set{c, c}, nil, false, f)
	if named {
		n.why = `a character named by \N`
	}
	return n
}

func (r *reader) character(letter rune) (c rune, named bool) {
	coded := func(digits int) rune {
		text := r.while(hexDigits, digits)
		code, _ := strconv.ParseInt(text, 16, 64)
		if len(text) != digits || code > lastRune {
			r.fail(`bad escape \` + string(letter) + text)
			return 0
		}
		return rune(code)
	}
	switch letter {
	case 'a':
		return '\a', false
	case 'b':
		return '\b', false
	case 'f':
		return '\f', false
	case 'n':
		return '\n', false
	case 'r':
		return '\r', false
	case 't':
		return '\t', false
	case 'v':
		return '\v', false
	case 'x':
		return coded(2), false
	case 'u':
		return coded(4), false
	case 'U':
		return coded(8), false
	case 'N':
		if !r.match('{') {
			r.fail("missing {")
		} else {
			r.until('}')
		}
		return 0, true
	case '0':
		code, _ := strconv.ParseInt("0"+r.while(octalDigits, 2), 8, 32)
		return rune(code), false
	}
	if letter < utf8.RuneSelf && (unicode.IsLetter(letter) || unicode.IsDigit(letter)) {
		r.fail(`bad escape \` + string(letter))
	}
	return letter, false
}

// characters reads a set, after its [.
func (r *reader) characters(f flags) node {
	none := r.match('^')
	var written set
	var classes []set
	var why string
	// member reads one: a character, or the class it stands for.
	member := func(t token) (rune, set) {
		if !t.escaped {
			return t.r, nil
		}
		if s := class(t.r, f); s != nil {
			return 0, s
		}
		if t.r >= '1' && t.r <= '7' {
			code, _ := strconv.ParseInt(string(t.r)+r.while(octalDigits, 2), 8, 32)
			if code > 0o377 {
				r.fail("octal escape value outside of range 0-0o377")
			}
			return rune(code), nil
		}
		c, named := r.character(t.r)
		if named {
			why = `a character named by \N`
		}
		return c, nil
	}
	for empty := true; ; empty = false {
		if r.next.end {
			r.fail("unterminated character set")
			return node{}
		}
		t := r.take()
		if t == (token{r: ']'}) && !empty {
			break
		}
		low, some := member(t)
		add := func() {
			if some != nil {
				classes = append(classes, some)
			} else {
				written = append(written, low, low)
			}
		}
		if !r.match('-') {
			add()
			continue
		}
		if r.next.end {
			r.fail("unterminated character set")
			return node{}
		}
		if t = r.take(); t == (token{r: ']'}) {
			add()
			written = append(written, '-', '-')
			break
		}
		high, others := member(t)
		if some != nil || others != nil || high < low && why == "" {
			r.fail("bad character range")
			return node{}
		}
		written = append(written, low, high)
	}
	n := taking(join(written), classes, none, f)
	if why != "" {
		n.why = why
	}
	return n
}

// repeated reads how many times the last thing comes. A { that opens no count is itself.
func (r *reader) repeated(s sequence, sign rune, f flags) sequence {
	least, most := 0, endless
	switch sign {
	case '?':
		most = 1
	case '+':
		least = 1
	case '{':
		here := r.start
		low := r.while("0123456789", len(r.text))
		high := low
		if r.match(',') {
			high = r.while("0123456789", len(r.text))
		} else if low == "" {
			return append(s, taking(set{'{', '{'}, nil, false, f))
		}
		if !r.match('}') {
			if r.err == nil {
				r.at = here
				r.advance()
			}
			return append(s, taking(set{'{', '{'}, nil, false, f))
		}
		for _, bound := range []struct {
			text string
			to   *int
		}{{low, &least}, {high, &most}} {
			if bound.text == "" {
				continue
			}
			n, err := strconv.Atoi(bound.text)
			if err != nil || n >= endless {
				r.failAs("OverflowError", "the repetition number is too large")
				return s
			}
			*bound.to = n
		}
		if most < least {
			r.fail("min repeat greater than max repeat")
		}
	}
	if len(s) == 0 || s[len(s)-1].op >= textStart {
		r.fail("nothing to repeat")
		return s
	}
	last := s[len(s)-1]
	if last.op == repeat {
		r.fail("multiple repeat")
		return s
	}
	n := node{op: repeat, of: []sequence{{last}}, min: least, max: most}
	n.width = width{times(last.width.least, least), times(last.width.most, most)}
	if most == endless && last.width.most > 0 {
		n.width.most = unbounded
	}
	if !r.match('?') && r.match('+') { // as few as can be or as many, it is found or not all the same
		n.why = "a possessive repeat"
	}
	s[len(s)-1] = n
	return s
}

// parenthesis reads what a ( opens: a group, a comment, or the flags on for the whole expression.
func (r *reader) parenthesis(f flags) (n node, comment bool, on flags) {
	name, numbered, why := "", true, ""
	if r.match('?') {
		numbered = false
		switch t := r.take(); {
		case t.escaped || t.end:
			r.fail("unknown extension")
		case t.r == 'P':
			switch {
			case r.match('<'):
				name, numbered = r.name('>'), true
			case r.match('='):
				number, known := r.names[r.name(')')]
				if !known {
					r.fail("unknown group name")
					return n, false, 0
				}
				return r.again(number), false, 0
			default:
				r.fail("unknown extension ?P")
			}
		case t.r == ':':
		case t.r == '#':
			for !r.is(')') {
				if r.next.end {
					r.fail("missing ), unterminated comment")
					return n, true, 0
				}
				r.advance()
			}
			r.advance()
			return n, true, 0
		case t.r == '=' || t.r == '!' || t.r == '<':
			return r.look(t.r == '<', f), false, 0
		case t.r == '(':
			return r.condition(f), false, 0
		case t.r == '>':
			why = "an atomic group"
		case t.r == '-' || flagsOf[t.r] != 0:
			add, remove, whole := r.turned(t.r)
			if whole {
				return n, false, add
			}
			if add&anyLetter != 0 && f&onlyASCII != 0 {
				why = "(?u:) inside (?a)" // whose first character Python looks for in ASCII
			}
			f = f.within(add, remove)
		default:
			r.fail("unknown extension ?" + string(t.r))
		}
	}
	number := len(r.groups)
	if numbered {
		r.groups = append(r.groups, group{})
		if name != "" {
			if _, taken := r.names[name]; taken {
				r.fail("redefinition of group name " + name)
			}
			r.names[name] = number
		}
	}
	n = node{op: alternation, of: r.alternatives(f, false), why: why}
	n.width = widthOf(n.of)
	r.closing()
	if numbered {
		r.groups[number] = group{closed: true, width: n.width}
	}
	return n, false, 0
}

func (r *reader) closing() {
	if !r.match(')') {
		r.fail("missing ), unterminated subpattern")
	}
}

// name reads a group's name, a Python one: str.isidentifier().
func (r *reader) name(end rune) string {
	name := r.until(end)
	for i, c := range name {
		switch {
		case c >= utf8.RuneSelf:
			r.doubt = "a group named with other letters than ASCII's"
		case c != '_' && !unicode.IsLetter(c) && (i == 0 || !unicode.IsDigit(c)):
			r.fail("bad character in group name")
		}
	}
	return name
}

// look reads what must come next, or must not, without being taken; or what must have come before.
func (r *reader) look(behind bool, f flags) node {
	before := r.behind
	if behind {
		if t := r.take(); t != (token{r: '='}) && t != (token{r: '!'}) {
			r.fail("unknown extension ?<")
		}
		if before == 0 {
			r.behind = len(r.groups)
		}
	}
	of := r.alternatives(f, false)
	r.behind = before
	r.closing()
	if w := widthOf(of); behind && (w.least != w.most || w.least > widestBehind) {
		r.loose = true
	}
	return node{op: other, why: "a look ahead or behind"}
}

// condition reads (?(1)yes|no): the one or the other, whether a group was met.
func (r *reader) condition(f flags) node {
	asked := r.until(')')
	number := 0
	if strings.Trim(asked, "0123456789") == "" {
		var err error
		if number, err = strconv.Atoi(asked); err != nil {
			number = unbounded
		}
		switch {
		case number == 0:
			r.fail("bad group number")
		case number >= mostGroups:
			r.fail("invalid group reference " + strings.TrimLeft(asked, "0"))
		}
		r.largest = max(r.largest, number)
	} else {
		known := false
		if number, known = r.names[asked]; !known {
			r.fail("unknown group name")
		}
	}
	r.closedBefore(number)
	yes, no := r.sequence(f, false), sequence(nil)
	if r.match('|') {
		if no = r.sequence(f, false); r.is('|') {
			r.fail("conditional backref with more than two branches")
		}
	}
	r.closing()
	return node{op: other, width: widthOf([]sequence{yes, no}), why: "a condition on a group"}
}

// turned reads which flags are turned on and off, from the first of them: for a group, or for the whole expression.
func (r *reader) turned(letter rune) (on, off flags, whole bool) {
	next := func() (letter rune) {
		t := r.take()
		if t.end || t.escaped {
			return -1
		}
		return t.r
	}
	if letter != '-' {
		for {
			flag := flagsOf[letter]
			on |= flag
			if flag == locale || flag&alphabets != 0 && on&alphabets != flag {
				r.fail("bad inline flags")
			}
			if letter = next(); letter == ')' || letter == '-' || letter == ':' {
				break
			}
			if flagsOf[letter] == 0 {
				r.fail("unknown flag")
				return 0, 0, false
			}
		}
	}
	if letter == ')' {
		return on, 0, true
	}
	if letter == '-' {
		for letter = next(); letter != ':'; letter = next() {
			flag := flagsOf[letter]
			if flag == 0 || flag&alphabets != 0 {
				r.fail("bad inline flags")
				return 0, 0, false
			}
			off |= flag
		}
		if off == 0 {
			r.fail("missing flag")
		}
	}
	if on&off != 0 {
		r.fail("bad inline flags: flag turned on and off")
	}
	return on, off, false
}
