package pattern

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// set is some characters: the first and the last of each run of them, in order, no two runs touching.
type set []rune

const lastRune = unicode.MaxRune

var (
	newline = set{'\n', '\n'}

	asciiDigits = set{'0', '9'}
	asciiWord   = set{'0', '9', 'A', 'Z', '_', '_', 'a', 'z'}
	asciiSpaces = set{'\t', '\r', ' ', ' '}

	digits = sync.OnceValue(func() set { return among(unicode.Nd) })
	word   = sync.OnceValue(func() set { return join(among(unicode.L, unicode.N), set{'_', '_'}) })
	// spaces is str.isspace(): the four separators of ASCII are blanks to Python.
	spaces = sync.OnceValue(func() set { return join(among(unicode.White_Space), set{0x1c, 0x1f}) })
)

// among is what some tables of Unicode hold.
func among(tables ...*unicode.RangeTable) set {
	var s set
	add := func(low, high, stride rune) {
		if stride == 1 {
			s = append(s, low, high)
			return
		}
		for r := low; r <= high; r += stride {
			s = append(s, r, r)
		}
	}
	for _, table := range tables {
		for _, run := range table.R16 {
			add(rune(run.Lo), rune(run.Hi), rune(run.Stride))
		}
		for _, run := range table.R32 {
			add(rune(run.Lo), rune(run.Hi), rune(run.Stride))
		}
	}
	return join(s)
}

// join is what is in any of some sets, whose runs may be in any order here and lie over one another.
func join(sets ...set) set {
	type run struct{ first, last rune }
	var runs []run
	for _, s := range sets {
		for i := 0; i < len(s); i += 2 {
			runs = append(runs, run{s[i], s[i+1]})
		}
	}
	slices.SortFunc(runs, func(a, b run) int { return int(a.first - b.first) })
	var all set
	for _, r := range runs {
		if n := len(all); n > 0 && r.first <= all[n-1]+1 {
			all[n-1] = max(all[n-1], r.last)
			continue
		}
		all = append(all, r.first, r.last)
	}
	return all
}

// others is what is not in the set.
func (s set) others() set {
	var all set
	next := rune(0)
	for i := 0; i < len(s); i += 2 {
		if s[i] > next {
			all = append(all, next, s[i]-1)
		}
		next = s[i+1] + 1
	}
	if next <= lastRune {
		all = append(all, next, lastRune)
	}
	return all
}

// between is what the set has from one character to another, moved by so much.
func (s set) between(first, last, by rune) set {
	var some set
	for i := 0; i < len(s); i += 2 {
		if low, high := max(s[i], first), min(s[i+1], last); low <= high {
			some = append(some, low+by, high+by)
		}
	}
	return some
}

// ascii is whether every one of its characters is of ASCII.
func (s set) ascii() bool { return len(s) == 0 || s[len(s)-1] < utf8.RuneSelf }

// bothCases is the set with the other case of each of its letters of ASCII.
func (s set) bothCases() set {
	const toLower = 'a' - 'A'
	return join(s, s.between('A', 'Z', toLower), s.between('a', 'z', -toLower))
}

// elsewhere is, for the letters of ASCII that have one, their other case outside of it: a dotless i, a long s, the sign
// of the kelvin.
var elsewhere = map[rune]set{'i': {0x130, 0x131}, 'k': {0x212a, 0x212a}, 's': {0x17f, 0x17f}}

// anyCase is a set of ASCII with every other case of its letters.
func (s set) anyCase() set {
	s = s.bothCases()
	for letter, others := range elsewhere {
		if len(s.between(letter, letter, 0)) > 0 {
			s = join(s, others)
		}
	}
	return s
}

// String is the set in a regular expression of Go's, the halves of pairs moved to where the text's are.
func (s set) String() string {
	s = join(s.between(0, firstHalf-1, 0), s.between(firstHalf, lastHalf, firstMoved-firstHalf), s.between(lastHalf+1, firstMoved-1, 0))
	if len(s) == 0 {
		return fmt.Sprintf(`[^\x{0}-\x{%x}]`, lastRune)
	}
	var out strings.Builder
	out.WriteByte('[')
	for i := 0; i < len(s); i += 2 {
		fmt.Fprintf(&out, `\x{%x}-\x{%x}`, s[i], s[i+1])
	}
	out.WriteByte(']')
	return out.String()
}
