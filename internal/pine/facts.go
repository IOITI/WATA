package pine

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Kind is what a script declares itself to be.
type Kind string

const (
	Indicator Kind = "indicator"
	Strategy  Kind = "strategy"
	Library   Kind = "library"
)

const maxSourceBytes = 256 * 1024

// Facts are what WATA reads of a source without running it.
type Facts struct {
	PineVersion int
	Kind        Kind
	LibraryName string // of a library
	Imports     []Import
}

// Import is a library a source imports.
type Import struct {
	User, Name string
	Version    int
	Alias      string
}

// Object is the import as script.json has it.
func (i Import) Object() *pyjson.Object {
	return pyjson.Obj("user", i.User, "name", i.Name, "version", i.Version, "alias", i.Alias)
}

// set writes the facts of a source in the script.json of its script.
func (f Facts) set(meta *pyjson.Object) {
	meta.Set("kind", string(f.Kind)).Set("pine_version", f.PineVersion).Set("library_name", pyjson.TextOrNull(f.LibraryName))
	meta.Set("imports", objects(f.Imports))
}

// pattern reads a pattern as Python does, whose \s is every blank and whose \d every figure of Unicode.
func pattern(text string) *regexp.Regexp {
	const blank = `[\t-\r\x1c- \x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]`
	return regexp.MustCompile(strings.NewReplacer(`\s`, blank, `\d`, `\p{Nd}`).Replace(text))
}

var (
	versionLine  = pattern(`(?m)^\s*//\s*@version\s*=\s*(\d+)\s*$`)
	pineTSMark   = pattern(`(?m)^\s*//\s*@PineTS`)
	declaration  = pattern(`^(indicator|strategy|library)\s*\(`)
	libraryTitle = pattern(`^library\s*\(\s*(?:title\s*=\s*)?(?:"([^"\n]*)"|'([^'\n]*)')`)
	importLine   = pattern(`(?m)^import\s+([A-Za-z0-9_]+)\s*/\s*([A-Za-z0-9_]+)\s*/\s*(\d+)(?:\s+as\s+([A-Za-z_][A-Za-z0-9_]*))?\s*$`)
)

// ReadFacts reads what a source declares, and refuses one that is no native Pine Script of a version WATA runs: without
// a //@version line, or marked //@PineTS, PineTS would run it as JavaScript.
func ReadFacts(source string) (Facts, error) {
	switch {
	case pytext.Strip(source) == "":
		return Facts{}, invalid("The script is empty")
	case len(source) > maxSourceBytes:
		return Facts{}, invalid("A script is %d KB at most", maxSourceBytes/1024)
	case isPineTS(source):
		return Facts{}, invalid("Only Pine Script is accepted: //@PineTS marks PineTS's JavaScript syntax")
	}
	line := versionLine.FindStringSubmatch(source)
	if line == nil {
		return Facts{}, invalid("The script must say its Pine version, //@version=5 or //@version=6")
	}
	var facts Facts
	switch version := figures(line[1]); version {
	case "5":
		facts.PineVersion = 5
	case "6":
		facts.PineVersion = 6
	default:
		return Facts{}, invalid("Pine Script version %s is not supported: versions 5 and 6 are", version)
	}
	// A declaration starts a line: Pine's top-level statements begin at column 0. The title may be on the next one.
	code := WithoutComments(source)
	begins := len(code) - len(strings.TrimLeftFunc(code, pytext.IsSpace))
	code = code[strings.LastIndexByte(code[:begins], '\n')+1:]
	declared := declaration.FindStringSubmatch(code)
	if declared == nil {
		return Facts{}, invalid("The script must start with indicator(), strategy() or library()")
	}
	facts.Kind = Kind(declared[1])
	if facts.Kind == Library {
		if title := libraryTitle.FindStringSubmatch(code); title != nil {
			facts.LibraryName = pytext.Strip(title[1] + title[2])
		}
		if facts.LibraryName == "" {
			return Facts{}, invalid(`A library must be named: library("Name")`)
		}
	}
	for _, found := range importLine.FindAllStringSubmatch(code, -1) {
		one := Import{User: found[1], Name: found[2], Alias: found[4]}
		if one.Alias == "" {
			one.Alias = one.Name
		}
		var err error
		if one.Version, err = strconv.Atoi(figures(found[3])); err != nil {
			one.Version = math.MaxInt
		}
		facts.Imports = append(facts.Imports, one)
	}
	return facts, nil
}

// isPineTS says whether a line of the source marks it as PineTS's own syntax.
func isPineTS(source string) bool {
	for _, place := range pineTSMark.FindAllStringIndex(source, -1) {
		next, _ := utf8.DecodeRuneInString(source[place[1]:])
		if next != '_' && !unicode.IsLetter(next) && !unicode.IsNumber(next) {
			return true
		}
	}
	return false
}

// isFigures says whether a text is made of figures alone, of any script.
func isFigures(text string) bool {
	return text != "" && strings.IndexFunc(text, func(r rune) bool { return !unicode.IsDigit(r) }) < 0
}

// figures is a whole number written in figures of any script, in ours: ٦ is 6, and 006 too.
func figures(text string) string {
	ours := strings.Map(func(r rune) rune {
		for _, tens := range unicode.Nd.R16 {
			if low := rune(tens.Lo); r >= low && r <= rune(tens.Hi) {
				return '0' + (r-low)%10
			}
		}
		for _, tens := range unicode.Nd.R32 {
			if low := rune(tens.Lo); r >= low && r <= rune(tens.Hi) {
				return '0' + (r-low)%10
			}
		}
		return r
	}, text)
	if significant := strings.TrimLeft(ours, "0"); significant != "" {
		return significant
	}
	return "0"
}

// WithoutComments is a source without its // comments. Its texts are left whole, and its lines where they were.
func WithoutComments(source string) string {
	var code strings.Builder
	code.Grow(len(source))
	var quote byte // what closes the text we are in; 0 outside of one
	for at := 0; at < len(source); at++ {
		char := source[at]
		switch {
		case quote != 0 && char == '\\' && at+1 < len(source):
			code.WriteByte(char)
			at++
			char = source[at]
		case quote != 0:
			if char == quote || char == '\n' {
				quote = 0
			}
		case char == '"' || char == '\'':
			quote = char
		case strings.HasPrefix(source[at:], "//"):
			end := strings.IndexByte(source[at:], '\n')
			if end < 0 {
				return code.String()
			}
			at += end
			char = '\n'
		}
		code.WriteByte(char)
	}
	return code.String()
}
