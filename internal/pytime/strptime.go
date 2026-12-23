package pytime

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pytext"
)

// directives are what Python's strptime reads for each letter of a format, in its order of preference.
var directives = map[byte]string{
	'Y': `\d\d\d\d`,
	'm': `1[0-2]|0[1-9]|[1-9]`,
	'd': `3[0-1]|[1-2]\d|0[1-9]|[1-9]| [1-9]`,
	'H': `2[0-3]|[0-1]\d|\d| \d`, // 3.12 took no space there
	'M': `[0-5]\d|\d`,
	'S': `6[0-1]|[0-5]\d|\d`,
	'f': `[0-9]{1,6}`,
}

// blanks are what a space of a format stands for: Python's \s+.
const blanks = `[\s\v\x1c-\x1f\x85\p{Z}]+`

type format struct {
	pattern *regexp.Regexp
	letters []byte
}

var formats sync.Map // text of a format -> *format

func formatOf(text string) *format {
	if known, there := formats.Load(text); there {
		return known.(*format)
	}
	var pattern strings.Builder
	f := &format{}
	pattern.WriteString(`^(?i:`)
	for i := 0; i < len(text); i++ {
		if text[i] == ' ' {
			pattern.WriteString(blanks)
			continue
		}
		if text[i] != '%' {
			pattern.WriteString(regexp.QuoteMeta(text[i : i+1]))
			continue
		}
		i++
		directive, known := directives[text[i]]
		if !known {
			panic("pytime: strptime's %" + text[i:i+1] + " is not written: WATA's Python never uses it")
		}
		pattern.WriteString("(" + directive + ")")
		f.letters = append(f.letters, text[i])
	}
	pattern.WriteString(`)`)
	f.pattern = regexp.MustCompile(pattern.String())
	formats.Store(text, f)
	return f
}

// Strptime is datetime.strptime(text, format), for the letters Y m d H M S and f. The moment has no zone in Python: it
// is given here as a clock in UTC would show it. It takes what Python takes (2026-1-5T3:04:05z for
// %Y-%m-%dT%H:%M:%SZ) and refuses in its words.
func Strptime(text, layout string) (time.Time, error) {
	f := formatOf(layout)
	found := f.pattern.FindStringSubmatchIndex(text)
	if found == nil {
		return time.Time{}, errors.New("time data " + pytext.Repr(text) + " does not match format " + pytext.Repr(layout))
	}
	if found[1] != len(text) {
		return time.Time{}, errors.New("unconverted data remains: " + text[found[1]:])
	}
	parts := map[byte]int{'Y': 1900, 'm': 1, 'd': 1}
	for i, letter := range f.letters {
		read := strings.TrimSpace(text[found[2*i+2]:found[2*i+3]])
		if letter == 'f' {
			read += strings.Repeat("0", 6-len(read))
		}
		parts[letter], _ = strconv.Atoi(read) // the pattern lets digits through and nothing else
	}
	return moment(parts['Y'], parts['m'], parts['d'], clock{parts['H'], parts['M'], parts['S'], parts['f']}, time.UTC)
}
