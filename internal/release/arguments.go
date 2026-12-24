package release

import (
	"embed"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pytext"
)

// A command line is read as Python's argparse reads it, and refused in its words: the playbook, the server's units and the
// operator's own habits were made with it. An option may be cut short, and is given its value after a space or an =.

// help holds what each command says of itself with --help. Its first paragraph is what a mistake is shown with.
//
//go:embed help
var help embed.FS

func helpOf(command string) string {
	text, err := help.ReadFile("help/" + command + ".txt")
	if err != nil {
		return "" // each command has its file: a test holds it
	}
	return string(text)
}

// misuse is a command line that is not one of watadeploy's. of is the command it is about, "watadeploy" for the whole.
type misuse struct{ of, said string }

func (m misuse) Error() string {
	usage, _, _ := strings.Cut(helpOf(m.of), "\n\n")
	name := "watadeploy"
	if m.of != name {
		name += " " + m.of
	}
	return usage + "\n" + name + ": error: " + m.said
}

// helpAsked is what a command line that asks for help gets: that of a command, or of the whole.
type helpAsked string

func (helpAsked) Error() string { return "help" }

// form is what may be written after a command.
type form struct {
	of      string
	options map[string]bool // true for one that takes a value
	places  []place
}

// place is one of a command's own words: a container, a release.
type place struct {
	name    string
	many    bool // as many as there are
	needed  bool
	choices []string
}

// filled is a form once read.
type filled struct {
	given     map[string]string
	words     map[string][]string
	strangers []string // what no command knows
}

const helpOption = "--help"

// option is the one that a word names, whole or cut short, "" when it names none.
func (f form) option(word string) string {
	name, _, _ := strings.Cut(word, "=")
	if strings.HasPrefix(word, "-h") {
		return helpOption
	}
	found := ""
	for option := range f.options {
		if option == name {
			return option
		}
		if len(name) > 2 && strings.HasPrefix(option, name) {
			found = option // no two of a command's begin alike
		}
	}
	if found == "" && len(name) > 2 && strings.HasPrefix(helpOption, name) {
		found = helpOption
	}
	return found
}

var negative = regexp.MustCompile(`^-(\d+|\d*\.\d+)$`)

// isOption says whether a word is an option, one that no command knows included.
func (f form) isOption(word string) bool {
	if len(word) < 2 || word[0] != '-' {
		return false
	}
	return f.option(word) != "" || !negative.MatchString(word) && !strings.Contains(word, " ")
}

// fill reads the words of a command.
func (f form) fill(words []string) (*filled, error) {
	found, left := &filled{given: map[string]string{}, words: map[string][]string{}}, f.places
	for len(words) > 0 {
		if !f.isOption(words[0]) {
			next := slices.IndexFunc(words, f.isOption)
			if next < 0 {
				next = len(words)
			}
			said := words[:next]
			words = words[next:]
			for ; len(left) > 0 && len(said) > 0; left = left[1:] {
				taken := 1
				if left[0].many {
					taken = len(said)
				}
				if choices := left[0].choices; choices != nil && !slices.Contains(choices, said[0]) {
					return nil, misuse{f.of, wrongChoice(left[0].name, said[0], choices)}
				}
				found.words[left[0].name] = said[:taken]
				said = said[taken:]
			}
			found.strangers = append(found.strangers, said...)
			continue
		}
		word := words[0]
		words = words[1:]
		option := f.option(word)
		_, value, explicit := strings.Cut(word, "=")
		switch {
		case option == "":
			found.strangers = append(found.strangers, word)
			continue
		case option == helpOption:
			return nil, helpAsked(f.of)
		case !f.options[option] && explicit:
			return nil, misuse{f.of, "argument " + option + ": ignored explicit argument " + pytext.Repr(value)}
		case f.options[option] && !explicit:
			if len(words) == 0 || f.isOption(words[0]) {
				return nil, misuse{f.of, "argument " + option + ": expected one argument"}
			}
			value, words = words[0], words[1:]
		}
		found.given[option] = value
	}
	for _, place := range left {
		if place.needed {
			return nil, misuse{f.of, "the following arguments are required: " + place.name}
		}
	}
	return found, nil
}

func wrongChoice(name, word string, choices []string) string {
	return fmt.Sprintf("argument %s: invalid choice: %s (choose from %s)", name, pytext.Repr(word), strings.Join(choices, ", "))
}

// commands are watadeploy's, in the order that it says them.
var commands = []form{
	{of: "status"},
	{of: "plan", options: map[string]bool{"--services": true, "--platform": false, "--force": false}},
	{of: "apply", options: map[string]bool{
		"--services": true, "--platform": false, "--force": false, "--no-dump": false, "--by": true,
	}},
	{of: "rollback", options: map[string]bool{"--force": false}, places: []place{{name: "containers", many: true}}},
	{of: "runtime", options: map[string]bool{"--force": false, "--no-dump": false}, places: []place{
		{name: "container"}, {name: "language", choices: []string{deploy.Python, deploy.Go, both}},
	}},
	{of: "full", options: map[string]bool{"--force": false}},
	{of: "check-config"},
	{of: "check-image", places: []place{{name: "version", needed: true}}},
	{of: "serve-requests"},
	{of: "bootstrap"},
	{of: "prune", options: map[string]bool{"--keep": true}},
}

// asked is what a command line asks.
type asked struct {
	command                 string
	json                    bool
	services                []string // nil for all
	force, platform, noDump bool
	by                      string
	containers              []string // those that are named
	language, version       string
	keep                    int
}

// read reads a whole command line.
func read(line []string) (*asked, error) {
	whole := form{of: "watadeploy", options: map[string]bool{"--json": false}}
	at := slices.IndexFunc(line, func(word string) bool { return !whole.isOption(word) })
	if at < 0 {
		at = len(line)
	}
	first, err := whole.fill(line[:at])
	if err != nil {
		return nil, err
	}
	if at == len(line) {
		return nil, misuse{whole.of, "the following arguments are required: command"}
	}
	which := slices.IndexFunc(commands, func(f form) bool { return f.of == line[at] })
	if which < 0 {
		var names []string
		for _, command := range commands {
			names = append(names, command.of)
		}
		return nil, misuse{whole.of, wrongChoice("command", line[at], names)}
	}
	command := commands[which]
	rest, err := command.fill(line[at+1:])
	if err != nil {
		return nil, err
	}
	a := &asked{
		command: command.of, containers: append(rest.words["containers"], rest.words["container"]...), by: "watadeploy", keep: keptReleases,
	}
	_, a.json = first.given["--json"]
	_, a.force = rest.given["--force"]
	_, a.platform = rest.given["--platform"]
	_, a.noDump = rest.given["--no-dump"]
	a.language = strings.Join(rest.words["language"], "")
	a.version = strings.Join(rest.words["version"], "")
	if by, is := rest.given["--by"]; is {
		a.by = by
	}
	if names := rest.given["--services"]; names != "" {
		a.services = []string{}
		for name := range strings.SplitSeq(names, ",") {
			if name = pytext.Strip(name); name != "" {
				a.services = append(a.services, name)
			}
		}
	}
	if keep, is := rest.given["--keep"]; is {
		if a.keep, err = strconv.Atoi(pytext.Strip(keep)); err != nil {
			return nil, misuse{command.of, "argument --keep: invalid int value: " + pytext.Repr(keep)}
		}
	}
	if strangers := slices.Concat(first.strangers, rest.strangers); len(strangers) > 0 {
		return nil, misuse{whole.of, "unrecognized arguments: " + strings.Join(strangers, " ")}
	}
	return a, nil
}
