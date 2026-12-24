// Package argparse reads the line of a command that the operator types as Python's argparse did: habits and scripts hold
// to what is taken, to what is refused and to its words.
package argparse

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pytext"
)

// Takes is how many values an option is given.
type Takes int

const (
	None Takes = iota // it is there or not
	One
	Several // one or more, up to the next option
)

// Option is something a line may say.
type Option struct {
	Name  string // --days
	Takes Takes
	// Type names what its value is, as a refusal says it: "int".
	Type string
	// Set takes the values: none for an option that takes none. An error refuses them.
	Set func(values []string) error
}

// Parser is how a command is asked.
type Parser struct {
	Program string // as the refusals name it
	Usage   string // the lines of usage, each ended
	Help    string // what follows the usage when help is asked for
	Options []Option
	// Argument is the one word the line must say, among Choices; "" when it takes none.
	Argument string
	Choices  []string
}

// Ended is how a line that is not to be run ends: its exit code.
const (
	answered = 0
	misused  = 2
)

var errHelp = errors.New("help asked")

// Parse gives a line's options their values. When the command ends there, for a line that is wrong or asks for help,
// what it says is written, and its exit code is given.
func (p Parser) Parse(line []string, out, wrong io.Writer) (code int, ends bool) {
	switch err := p.take(line); {
	case errors.Is(err, errHelp):
		fmt.Fprint(out, p.Usage, p.Help)
		return answered, true
	case err != nil:
		fmt.Fprintf(wrong, "%s%s: error: %s\n", p.Usage, p.Program, err)
		return misused, true
	}
	return answered, false
}

func (p Parser) take(line []string) error {
	var unknown []string
	chosen := false
	for i := 0; i < len(line); i++ {
		word := line[i]
		if word == "--" { // what follows is no option
			for _, one := range line[i+1:] {
				if err := p.word(one, &chosen, &unknown); err != nil {
					return err
				}
			}
			break
		}
		if !p.isOption(word) {
			if err := p.word(word, &chosen, &unknown); err != nil {
				return err
			}
			continue
		}
		if rest, help := strings.CutPrefix(word, "-h"); help {
			// Letters after it that name no other option are left aside, and the help is shown.
			if value, joined := strings.CutPrefix(rest, "="); joined {
				return ignored("-h/--help", value)
			}
			return errHelp
		}
		name, value, joined := strings.Cut(word, "=")
		option, err := p.named(name, word)
		switch {
		case err != nil:
			return err
		case option == nil:
			unknown = append(unknown, word)
			continue
		case option.Name == "--help" && joined:
			return ignored("-h/--help", value)
		case option.Name == "--help":
			return errHelp
		case option.Takes == None && joined:
			return ignored(option.Name, value)
		}
		var values []string
		switch {
		case option.Takes == None:
		case joined:
			values = []string{value}
		default:
			for i+1 < len(line) && !p.isOption(line[i+1]) && line[i+1] != "--" {
				i++
				values = append(values, line[i])
				if option.Takes == One {
					break
				}
			}
			if len(values) == 0 {
				many := "one argument"
				if option.Takes == Several {
					many = "at least one argument"
				}
				return fmt.Errorf("argument %s: expected %s", option.Name, many)
			}
		}
		if err := option.Set(values); err != nil {
			return fmt.Errorf("argument %s: invalid %s value: %s", option.Name, option.Type, pytext.Repr(values[0]))
		}
	}
	switch {
	case p.Argument != "" && !chosen:
		return errors.New("the following arguments are required: " + p.Argument)
	case len(unknown) > 0:
		return errors.New("unrecognized arguments: " + strings.Join(unknown, " "))
	}
	return nil
}

func ignored(option, value string) error {
	return fmt.Errorf("argument %s: ignored explicit argument %s", option, pytext.Repr(value))
}

// word takes a word that is no option.
func (p Parser) word(word string, chosen *bool, unknown *[]string) error {
	switch {
	case p.Argument == "" || *chosen:
		*unknown = append(*unknown, word)
	case !slices.Contains(p.Choices, word):
		return errors.New(WrongChoice(p.Argument, word, p.Choices...))
	default:
		*chosen = true
	}
	return nil
}

// named is the option of a name, which may be cut short as long as one alone begins so; nil when there is none.
func (p Parser) named(name, word string) (*Option, error) {
	if !strings.HasPrefix(name, "--") {
		return nil, nil
	}
	var alike []string
	var found *Option
	for _, one := range append([]Option{{Name: "--help"}}, p.Options...) {
		if one.Name == name {
			return &one, nil
		}
		if strings.HasPrefix(one.Name, name) {
			alike, found = append(alike, one.Name), &one
		}
	}
	if len(alike) > 1 {
		return nil, fmt.Errorf("ambiguous option: %s could match %s", word, strings.Join(alike, ", "))
	}
	return found, nil
}

// underZero is a number that begins as an option does.
var underZero = regexp.MustCompile(`^-(\d+(_\d+)*(\.\d+(_\d+)*)?|\.\d+(_\d+)*)$`)

// isOption says whether a word is taken for an option rather than for a value: one that names an option, or could.
func (p Parser) isOption(word string) bool {
	if len(word) < 2 || word[0] != '-' || word == "--" {
		return false
	}
	name, _, _ := strings.Cut(word, "=")
	option, err := p.named(name, word)
	return option != nil || err != nil || strings.HasPrefix(word, "-h") || !strings.Contains(word, " ") && !underZero.MatchString(word)
}

// WrongChoice is what argparse says of a word that is none of an argument's choices, in the image's Python and in the
// server's own.
func WrongChoice(argument, word string, choices ...string) string {
	quoted := make([]string, len(choices))
	for i, choice := range choices {
		quoted[i] = pytext.Repr(choice)
	}
	return fmt.Sprintf("argument %s: invalid choice: %s (choose from %s)", argument, pytext.Repr(word), strings.Join(quoted, ", "))
}
