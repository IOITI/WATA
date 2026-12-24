package luxalgo

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pytext"
)

// piece is a stretch of a source: of its code, or the inside of a string literal of it.
type piece struct {
	literal bool
	text    string
}

// pieces reads a source as code and string literals, its comments left out.
func pieces(source string) []piece {
	var (
		found []piece
		code  strings.Builder
	)
	written := func() {
		if code.Len() > 0 {
			found = append(found, piece{false, code.String()})
			code.Reset()
		}
	}
	for at := 0; at < len(source); {
		char := source[at]
		switch {
		case strings.HasPrefix(source[at:], "//"):
			end := strings.IndexByte(source[at:], '\n')
			if end < 0 {
				at = len(source)
			} else {
				at += end
			}
		case char == '"' || char == '\'':
			written()
			var text strings.Builder
			end := at + 1
			for end < len(source) && source[end] != char && source[end] != '\n' {
				if source[end] == '\\' && end+1 < len(source) {
					end++
				}
				r, size := utf8.DecodeRuneInString(source[end:])
				text.WriteRune(r)
				end += size
			}
			found = append(found, piece{true, text.String()})
			// The quote that closes it, or the end of its line.
			at = end + 1
		default:
			code.WriteByte(char)
			at++
		}
	}
	written()
	return found
}

// arguments are those of the call whose "(" is at offset of the piece start, each as its pieces.
func arguments(all []piece, start, offset int) [][]piece {
	var (
		found   [][]piece
		current []piece
	)
	depth := 0
	for index, position := start, offset; index < len(all); index, position = index+1, 0 {
		if all[index].literal {
			current = append(current, all[index])
			continue
		}
		text := all[index].text
		for position < len(text) {
			char := text[position]
			position++
			switch {
			case char == '(' || char == '[':
				depth++
				if depth == 1 && char == '(' {
					continue
				}
			case char == ')' || char == ']':
				depth--
				if depth == 0 {
					return append(found, current)
				}
			case char == ',' && depth == 1:
				found, current = append(found, current), nil
				continue
			}
			if last := len(current) - 1; last >= 0 && !current[last].literal {
				current[last].text += string([]byte{char})
			} else {
				current = append(current, piece{false, string([]byte{char})})
			}
		}
	}
	return found
}

// codeOf is the code of an argument, its strings left out.
func codeOf(argument []piece) string {
	var code strings.Builder
	for _, one := range argument {
		if !one.literal {
			code.WriteString(one.text)
		}
	}
	return pytext.Strip(code.String())
}

// literalOf is the string an argument is (or names, title = "…").
func literalOf(argument []piece) (string, bool) {
	var literals []string
	for _, one := range argument {
		if one.literal {
			literals = append(literals, one.text)
		}
	}
	if code := codeOf(argument); len(literals) != 1 || code != "" && code != "title =" && code != "title=" {
		return "", false
	}
	return literals[0], true
}

// Declared is what a source declares: its alertcondition() titles, its alert() calls, whether it is a strategy().
type Declared struct {
	AlertConditions []string
	AlertCalls      int
	Strategy        bool
}

func declared(source string) Declared {
	found := Declared{}
	all := pieces(source)
	for index, one := range all {
		if one.literal {
			continue
		}
		for position := 0; ; {
			name, opening, is := nextCall(one.text, position)
			if !is {
				break
			}
			position = opening + 1
			switch name {
			case "alertcondition":
				if title := titleOf(arguments(all, index, opening)); title != "" && !slices.Contains(found.AlertConditions, title) {
					found.AlertConditions = append(found.AlertConditions, title)
				}
			case "alert":
				found.AlertCalls++
			case "strategy":
				found.Strategy = true
			}
		}
	}
	return found
}

// titleOf is the title of an alertcondition(): the argument that names it, else the second.
func titleOf(given [][]piece) string {
	for _, argument := range given {
		if strings.HasPrefix(codeOf(argument), "title") {
			if title, is := literalOf(argument); is && title != "" {
				return title
			}
		}
	}
	if len(given) > 1 {
		title, _ := literalOf(given[1])
		return title
	}
	return ""
}

// nextCall is the first call of alertcondition, alert or strategy in a piece of code from position, and where its "(" is.
func nextCall(text string, position int) (name string, opening int, found bool) {
	first := len(text)
	for _, called := range []string{"alertcondition", "alert", "strategy"} {
		for at := position; at <= len(text); at += len(called) {
			offset := strings.Index(text[at:], called)
			if offset < 0 {
				break
			}
			at += offset
			before := ' '
			if at > 0 {
				before, _ = utf8.DecodeLastRuneInString(text[:at])
			}
			rest := text[at+len(called):]
			stripped := strings.TrimLeft(rest, " ")
			if unicode.IsLetter(before) || unicode.IsNumber(before) || before == '_' || before == '.' || !strings.HasPrefix(stripped, "(") {
				continue
			}
			if at < first {
				name, opening, first, found = called, at+len(called)+len(rest)-len(stripped), at, true
			}
			break
		}
	}
	return name, opening, found
}
