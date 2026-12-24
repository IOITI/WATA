package prices

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// form is the line a command is asked by, read and answered as Python's argparse did: scripts and habits hold to it.
type form struct {
	program string
	usage   string // what comes before anything that is wrong with a line
	help    string // what follows the usage when help is asked for
	options []option
	needed  string   // the option that must be there, if one must
	oneOf   []string // those of which one must be there, and one alone
}

// option is something a line may say, always with a value.
type option struct {
	name string // --from
	kind string // what its value is, when it is no text
	take func(value string) error
}

// errHelp is a line that asks how the command is asked.
var errHelp = errors.New("help asked")

// read gives a line's options their values, then checks them together. When the command ends there, for a line that is wrong
// or asks for help, what it says is written, and its exit code is given.
func (f form) read(line []string, check func() error, out, wrong io.Writer) (code int, ends bool) {
	err := f.take(line)
	if err == nil && check != nil {
		err = check()
	}
	switch {
	case errors.Is(err, errHelp):
		fmt.Fprint(out, f.usage, f.help)
		return done, true
	case err != nil:
		fmt.Fprintf(wrong, "%s%s: error: %s\n", f.usage, f.program, err)
		return misused, true
	}
	return done, false
}

func (f form) take(line []string) error {
	var unknown, given []string
	for i := 0; i < len(line); i++ {
		word := line[i]
		name, value, joined := strings.Cut(word, "=")
		if word == "-h" {
			return errHelp
		}
		of, err := f.named(name, word)
		switch {
		case err != nil:
			return err
		case of == nil:
			unknown = append(unknown, word)
			continue
		case of.take == nil && joined:
			return fmt.Errorf("argument -h/--help: ignored explicit argument %s", pytext.Repr(value))
		case of.take == nil:
			return errHelp
		case !joined && (i+1 == len(line) || f.isOption(line[i+1])):
			return fmt.Errorf("argument %s: expected one argument", of.name)
		case !joined:
			i++
			value = line[i]
		}
		if err := of.take(value); err != nil {
			return fmt.Errorf("argument %s: invalid %s value: %s", of.name, of.kind, pytext.Repr(value))
		}
		if slices.Contains(f.oneOf, of.name) {
			for _, other := range given {
				if other != of.name && slices.Contains(f.oneOf, other) {
					return fmt.Errorf("argument %s: not allowed with argument %s", of.name, other)
				}
			}
		}
		given = append(given, of.name)
	}
	switch {
	case f.needed != "" && !slices.Contains(given, f.needed):
		return errors.New("the following arguments are required: " + f.needed)
	case len(f.oneOf) > 0 && !slices.ContainsFunc(f.oneOf, func(one string) bool { return slices.Contains(given, one) }):
		return fmt.Errorf("one of the arguments %s is required", strings.Join(f.oneOf, " "))
	case len(unknown) > 0:
		return errors.New("unrecognized arguments: " + strings.Join(unknown, " "))
	}
	return nil
}

// named is the option of a name, which may be cut short as long as one alone begins so; nil when there is none.
func (f form) named(name, word string) (*option, error) {
	if !strings.HasPrefix(name, "--") || name == "--" {
		return nil, nil
	}
	var alike []string
	var found *option
	for _, one := range append([]option{{name: "--help"}}, f.options...) {
		if one.name == name {
			return &one, nil
		}
		if strings.HasPrefix(one.name, name) {
			alike, found = append(alike, one.name), &one
		}
	}
	if len(alike) > 1 {
		return nil, fmt.Errorf("ambiguous option: %s could match %s", word, strings.Join(alike, ", "))
	}
	return found, nil
}

// underZero is a number that begins as an option does.
var underZero = regexp.MustCompile(`^-(\d+(_\d+)*(\.\d+(_\d+)*)?|\.\d+(_\d+)*)$`)

// isOption says whether a word is taken for an option rather than for the value of the one before: one that names an option,
// or could.
func (f form) isOption(word string) bool {
	if len(word) < 2 || word[0] != '-' {
		return false
	}
	name, _, _ := strings.Cut(word, "=")
	of, err := f.named(name, word)
	return of != nil || err != nil || !strings.Contains(word, " ") && !underZero.MatchString(word)
}

func aText(name string, into *string) option {
	return option{name: name, take: func(value string) error {
		*into = value
		return nil
	}}
}

func aDay(name string, into *pytime.Date) option {
	return option{name: name, kind: "fromisoformat", take: func(value string) (err error) {
		*into, err = pytime.ParseDate(value)
		return err
	}}
}

func aWhole(name string, take func(int)) option {
	return option{name: name, kind: "int", take: func(value string) error {
		number, err := strconv.Atoi(pytext.Strip(value))
		if err == nil {
			take(number)
		}
		return err
	}}
}

func aNumber(name string, take func(float64)) option {
	return option{name: name, kind: "float", take: func(value string) error {
		number, err := strconv.ParseFloat(pytext.Strip(value), 64)
		if err == nil || errors.Is(err, strconv.ErrRange) { // one too large for a float is infinite
			take(number)
			return nil
		}
		return err
	}}
}
