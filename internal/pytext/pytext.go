// Package pytext does to a text what Python's str does, where Go's own functions give something else.
//
// Python counts and cuts a text by its characters, quotes a name in a message with repr, and ends a line at more
// places than a newline: WATA's messages and files rest on each.
package pytext

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Len is len(text): how many characters it has.
func Len(text string) int {
	n := utf8.RuneCountInString(text)
	for at := strings.IndexByte(text, halfMark); at >= 0; at = strings.IndexByte(text, halfMark) {
		if text = text[at:]; isHalf(text) {
			n -= 2 // each of its three bytes was counted
		}
		text = text[1:]
	}
	return n
}

// Head is text[:n]: its first n characters, or all of it when it has fewer.
func Head(text string, n int) string {
	if len(text) <= n {
		return text
	}
	at := 0
	for ; n > 0 && at < len(text); n-- {
		_, size := first(text[at:])
		at += size
	}
	return text[:at]
}

// Tail is text[-n:], n being 1 at least: its last n characters, or all of it when it has fewer.
func Tail(text string, n int) string {
	at := len(text)
	for ; n > 0 && at > 0; n-- {
		if at >= 3 && isHalf(text[at-3:]) {
			at -= 3
			continue
		}
		_, size := utf8.DecodeLastRuneInString(text[:at])
		at -= size
	}
	return text[at:]
}

// Half of a pair of UTF-16 is a character to Python, which JSON may hold ("\ud800") and no file. pyjson keeps it as the
// three bytes UTF-8 would give it, which Go takes for three characters: this is the first of them.
const halfMark = 0xed

func isHalf(text string) bool {
	return len(text) >= 3 && text[0] == halfMark && text[1] >= 0xa0 && text[1] < 0xc0 && text[2]&0xc0 == 0x80
}

// first is a text's first character, and how many bytes it takes.
func first(text string) (rune, int) {
	if isHalf(text) {
		return 0xd000 | rune(text[1]&0x3f)<<6 | rune(text[2]&0x3f), 3
	}
	return utf8.DecodeRuneInString(text)
}

// IsSpace is Python's isspace() of one character: Go's, and the four separators of ASCII.
func IsSpace(r rune) bool { return r >= 0x1c && r <= 0x1f || unicode.IsSpace(r) }

// Strip is text.strip().
func Strip(text string) string { return strings.TrimFunc(text, IsSpace) }

// Fields is text.split(): what lies between the blanks.
func Fields(text string) []string { return strings.FieldsFunc(text, IsSpace) }

// Decode is data.decode("utf-8", "replace"): what is no UTF-8 is read as U+FFFD, one for a character that breaks off
// after a few bytes, where Go counts one for each byte.
func Decode(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var text strings.Builder
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size == 1 {
			for size < len(data) && !utf8.FullRune(data[:size+1]) {
				size++
			}
		}
		text.WriteRune(r)
		data = data[size:]
	}
	return text.String()
}

// Unquote is urllib's unquote(text): %41 is A, and a % that escapes nothing stays as it is.
func Unquote(text string) string {
	if !strings.Contains(text, "%") {
		return text
	}
	data := make([]byte, 0, len(text))
	for i := 0; i < len(text); i++ {
		if text[i] == '%' && i+2 < len(text) {
			if value, err := hex.DecodeString(text[i+1 : i+3]); err == nil {
				data = append(data, value[0])
				i += 2
				continue
			}
		}
		data = append(data, text[i])
	}
	return Decode(data)
}

// Quote is urllib's quote(text): all but letters, digits and _.-~/ is escaped, byte by byte.
func Quote(text string) string {
	var quoted strings.Builder
	for _, c := range []byte(text) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.-~/", c) >= 0 {
			quoted.WriteByte(c)
		} else {
			fmt.Fprintf(&quoted, "%%%02X", c)
		}
	}
	return quoted.String()
}

// SplitLines is text.splitlines(). Python ends a line at a form feed, at U+2028 and at seven others too.
func SplitLines(text string) []string { return linesOf(text, false) }

// linesOf is text.splitlines(keepends).
func linesOf(text string, keepEnds bool) []string {
	lines := []string{}
	start := 0
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch r {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
		case '\r':
			if strings.HasPrefix(text[i:], "\r\n") {
				size = 2
			}
		default:
			i += size
			continue
		}
		end := i
		i += size
		if keepEnds {
			end = i
		}
		lines = append(lines, text[start:end])
		start = i
	}
	if start < len(text) {
		lines = append(lines, text[start:])
	}
	return lines
}

// Repr is Python's repr(text): between single quotes, or double ones when it holds single ones alone, with what cannot
// be seen written as an escape.
func Repr(text string) string {
	quote := byte('\'')
	if strings.Contains(text, "'") && !strings.Contains(text, `"`) {
		quote = '"'
	}
	b := make([]byte, 0, len(text)+2)
	b = append(b, quote)
	for i := 0; i < len(text); {
		r, size := first(text[i:])
		switch {
		case r == rune(quote) || r == '\\':
			b = append(b, '\\', byte(r))
		case r == '\t':
			b = append(b, `\t`...)
		case r == '\n':
			b = append(b, `\n`...)
		case r == '\r':
			b = append(b, `\r`...)
		case unicode.IsPrint(r):
			b = append(b, text[i:i+size]...)
		case r <= 0xff:
			b = escaped(b, 'x', r, 2)
		case r <= 0xffff:
			b = escaped(b, 'u', r, 4)
		default:
			b = escaped(b, 'U', r, 8)
		}
		i += size
	}
	return string(append(b, quote))
}

func escaped(b []byte, kind byte, r rune, digits int) []byte {
	b = append(b, '\\', kind)
	text := strconv.FormatInt(int64(r), 16)
	for range digits - len(text) {
		b = append(b, '0')
	}
	return append(b, text...)
}

// ReprOf is Python's repr of a value that JSON can hold: None, True, 7, 7.0, 'R60', ['a', 1] or {'a': 1}.
func ReprOf(value any) string {
	switch v := value.(type) {
	case nil:
		return "None"
	case bool:
		if v {
			return "True"
		}
		return "False"
	case string:
		return Repr(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case *big.Int:
		return v.String()
	case float64:
		return pynum.Repr(v)
	case pynum.Number:
		return v.String()
	case []any:
		return listOf(v)
	case []string:
		return listOf(v)
	case []float64:
		return listOf(v)
	case []int:
		return listOf(v)
	case []int64:
		return listOf(v)
	case []*pyjson.Object:
		return listOf(v)
	case *pyjson.Object:
		members := make([]string, 0, v.Len())
		for key, member := range v.All() {
			members = append(members, Repr(key)+": "+ReprOf(member))
		}
		return "{" + strings.Join(members, ", ") + "}"
	}
	return fmt.Sprint(value) // no kind of JSON's: a text in a message or a log line is never worth a service
}

func listOf[T any](list []T) string {
	members := make([]string, len(list))
	for i, member := range list {
		members[i] = ReprOf(member)
	}
	return "[" + strings.Join(members, ", ") + "]"
}

// Str is Python's str of a value read from JSON: a text as it is, anything else as repr writes it.
func Str(value any) string {
	if text, is := value.(string); is {
		return text
	}
	return ReprOf(value)
}

// QueryOf reads the query of an address as Python's urlsplit and parse_qs do: the first value of each name, a name
// without a value left out. Spaces and controls before the address, and tabs and ends of lines anywhere, are nothing.
func QueryOf(address string) map[string]string {
	address = strings.TrimLeftFunc(address, func(r rune) bool { return r <= ' ' })
	address = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(address)
	address, _, _ = strings.Cut(address, "#")
	_, query, _ := strings.Cut(address, "?")
	found := map[string]string{}
	for pair := range strings.SplitSeq(query, "&") {
		name, value, _ := strings.Cut(pair, "=")
		if value == "" {
			continue
		}
		name, value = Unquote(strings.ReplaceAll(name, "+", " ")), Unquote(strings.ReplaceAll(value, "+", " "))
		if _, is := found[name]; !is {
			found[name] = value
		}
	}
	return found
}
