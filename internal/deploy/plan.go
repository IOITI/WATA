package deploy

import (
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
)

// Kind is what a container is to a deploy.
type Kind int

const (
	Service        Kind = iota // one of WATA's
	Backups                    // the database's dumps, on an image of their own
	Infrastructure             // Traefik, PostgreSQL or RabbitMQ
)

// Change is what a release changes of a container.
type Change string

const (
	Unchanged   Change = "unchanged"      // nothing it runs differs: it is not touched
	Changed     Change = "change"         // its code, its libraries, its compose definition or its image's own settings differ
	Optional    Change = "optional"       // only Python, Node or the system's packages: applied when asked, or with the next change
	FullRestart Change = "infrastructure" // one of the infrastructure's changed, which nothing else applies
	Absent      Change = "absent"         // its compose profile is on, and it has no container: watastart makes one
)

// When is when a step goes.
type When string

const (
	Skip    When = "skip"
	Now     When = "now"
	Pending When = "pending"
)

// The languages a service may run in, as its pin names them.
const (
	Python = "python"
	Go     = "go"
	// Both is the admin's alone: its Go program in front of its Python one, comparing what they answer.
	Both = "both"
)

// LanguageName is how a language is written for people. Python said None of one it does not know.
func LanguageName(language string) string {
	switch language {
	case Python:
		return "Python"
	case Go:
		return "Go"
	case Both:
		return "Python and Go"
	}
	return "None"
}

// Fingerprint is what a container runs of an image, by digests: two that are equal run the same.
type Fingerprint struct {
	Code          string
	Files         map[string]string // each file's digest
	Libraries     string
	Distributions map[string]string // each library's version
	Platform      string
	PlatformSaid  string // "Python 3.14.11, Node v24.1.0"
}

// Container is one of the compose project's as it runs, and what it would run on the newest release.
type Container struct {
	Name, Role string
	Kind       Kind
	Running    bool
	// Image is the one its pin names ("wata-base:0.59.1"), and Version the release that is.
	Image, Version string
	// Current and Target are nil when they cannot be read, or hold nothing of it.
	Current, Target *Fingerprint
	// Compose are the keys of its compose definition that changed. ComposeGone says that the files that made it are gone, and
	// that what changed is unknown.
	Compose     []string
	ComposeGone bool
	// ImageSettings says that the image's own (its environment, its command, its user) differ from the newest's.
	ImageSettings bool
	// Runtime is the language it runs in and Pinned the one its pin names: two only when a switch was cut short.
	Runtime, Pinned string
	// Linked are, for one that runs Go, the files of its Python that changed: none of what it runs, but what others may change
	// with. A fix is made in both languages at once, and neither may go without the other.
	Linked []string
}

// Library is one that changes, "" where it is not there.
type Library struct{ Name, From, To string }

// Reasons are what differs between what a container runs and the newest release.
type Reasons struct {
	Language string
	Unknown  string
	Code     []string // the files that differ
	// Libraries is nil when none differs; empty when they do and none is named.
	Libraries []Library
	Compose   []string
	Image     string
	Platform  string // alone, and optional
}

// Object is them as the status and the pages have them: what differs, and nothing of the rest.
func (r *Reasons) Object() *pyjson.Object {
	said := &pyjson.Object{}
	if r.Language != "" {
		said.Set("language", r.Language)
	}
	if r.Unknown != "" {
		said.Set("unknown", r.Unknown)
	}
	if len(r.Code) > 0 {
		said.Set("code", r.Code)
	}
	if r.Libraries != nil {
		libraries := make([]*pyjson.Object, len(r.Libraries))
		for i, library := range r.Libraries {
			libraries[i] = pyjson.Obj("name", library.Name, "from", pyjson.TextOrNull(library.From), "to", pyjson.TextOrNull(library.To))
		}
		said.Set("libraries", libraries)
	}
	if len(r.Compose) > 0 {
		said.Set("compose", r.Compose)
	}
	if r.Image != "" {
		said.Set("image", r.Image)
	}
	if r.Platform != "" {
		said.Set("platform", r.Platform)
	}
	return said
}

// ChangedFiles are the files whose content differs from one fingerprint to another, or that one of them has not.
func ChangedFiles(before, after *Fingerprint) []string {
	return differing(before.files(), after.files())
}

func (f *Fingerprint) files() map[string]string {
	if f == nil {
		return nil
	}
	return f.Files
}

// differing are the keys whose value differs, sorted.
func differing(before, after map[string]string) []string {
	var keys []string
	for key, value := range before {
		if after[key] != value {
			keys = append(keys, key)
		}
	}
	for key, value := range after {
		if _, known := before[key]; !known && value != "" {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// Change is what the newest release changes of a container, and in what.
func (c *Container) Change() (Change, Reasons) {
	var reasons Reasons
	if c.Kind == Infrastructure {
		if len(c.Compose) == 0 {
			return Unchanged, reasons
		}
		return FullRestart, Reasons{Compose: c.Compose}
	}
	if !c.Running {
		return Absent, reasons
	}
	switch {
	case c.Runtime != c.Pinned:
		// Every file differs, being another language's: that is all there is to say.
		reasons.Language = fmt.Sprintf("it runs %s and its pin says %s: a switch was cut short",
			LanguageName(c.Runtime), LanguageName(c.Pinned))
	case c.Current != nil && c.Target == nil && c.Runtime != Python:
		reasons.Unknown = "this release holds no Go version of it"
	case c.Current == nil || c.Target == nil:
		// What it runs cannot be read: changed, rather than left behind unseen.
		reasons.Unknown = "what it runs could not be read"
	default:
		if c.Current.Code != c.Target.Code {
			if reasons.Code = ChangedFiles(c.Current, c.Target); reasons.Code == nil {
				reasons.Code = []string{"(its files differ)"}
			}
		}
		if c.Current.Libraries != c.Target.Libraries {
			before, after := c.Current.Distributions, c.Target.Distributions
			reasons.Libraries = []Library{}
			for _, name := range differing(before, after) {
				reasons.Libraries = append(reasons.Libraries, Library{name, before[name], after[name]})
			}
		}
	}
	if c.ComposeGone {
		reasons.Compose = []string{"(the files that made it are gone)"}
	} else {
		reasons.Compose = c.Compose
	}
	if c.ImageSettings {
		reasons.Image = "the image's own settings (environment, command)"
	}
	if reasons.Object().Len() > 0 {
		return Changed, reasons
	}
	if c.Current.Platform != c.Target.Platform {
		reasons.Platform = c.Target.PlatformSaid
		if reasons.Platform == "" {
			reasons.Platform = "Python, Node or the system's packages"
		}
		return Optional, reasons
	}
	return Unchanged, reasons
}

// Step is what a plan does of a container.
type Step struct {
	Container, Role string
	Change          Change
	When            When
	Version, Target string // the release it runs, and the one it would
	Reasons         Reasons
	// Held is what holds it back, "" for nothing.
	Held string
	// Group numbers those that change because of the same file, 0 for one that does not change. A group moves together: a newer
	// src/admin/ta_rules.py in the console than in the TA engine would let one write rules that the other refuses.
	Group int
	// HeldWith are the members of its group that are held back, when it waits for them.
	HeldWith []string
	// AheadOf are the other members of its group, when it was asked for without them: said, and not refused.
	AheadOf []string

	linked []string
}

// Object is the step as the status has it.
func (s *Step) Object() *pyjson.Object {
	var group any
	if s.Group > 0 {
		group = s.Group
	}
	return pyjson.Obj(
		"container", s.Container, "role", s.Role, "kind", string(s.Change), "when", string(s.When),
		"version", pyjson.TextOrNull(s.Version), "target", pyjson.TextOrNull(s.Target), "reasons", s.Reasons.Object(), "held", pyjson.TextOrNull(s.Held),
		"group", group, "held_with", s.HeldWith, "ahead_of", s.AheadOf,
	)
}

// Asked is what is asked of a plan.
type Asked struct {
	// Wanted are the containers named, nil for all that change.
	Wanted []string
	// Target is the newest release.
	Target string
	// Holds is what else holds a container back, by its name: a dump being written.
	Holds map[string]string
	// Force is for whatever holds them back, and Platform for those whose platform alone changed as well.
	Force, Platform bool
}

// Plan is a step for each container, in the order they are recreated.
func Plan(containers []Container, situation *Situation, asked Asked) ([]*Step, error) {
	steps := make([]*Step, len(containers))
	for i := range containers {
		c := &containers[i]
		change, reasons := c.Change()
		step := &Step{Container: c.Name, Role: c.Role, Change: change, When: Skip, Version: c.Version, Reasons: reasons, linked: c.Linked}
		if change == Changed || change == Optional {
			step.Target = asked.Target
			step.Held = situation.HoldsDeploy(c.Role)
			if also := asked.Holds[c.Name]; also != "" {
				if step.Held != "" {
					step.Held += "; "
				}
				step.Held += also
			}
		}
		steps[i] = step
	}
	group(steps)
	if err := asked.known(steps); err != nil {
		return nil, err
	}
	for _, step := range steps {
		if asked.wants(step) {
			step.decide(steps, asked)
		}
	}
	slices.SortStableFunc(steps, inOrder)
	return steps, nil
}

// known refuses a container asked for that is none of the deploy's.
func (a Asked) known(steps []*Step) error {
	unknown := slices.DeleteFunc(slices.Clone(a.Wanted), func(name string) bool {
		return slices.ContainsFunc(steps, func(step *Step) bool { return step.Container == name })
	})
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)
	return fmt.Errorf("Not containers of this deploy: %s", strings.Join(slices.Compact(unknown), ", "))
}

// wants says whether a step is asked for.
func (a Asked) wants(step *Step) bool {
	named := slices.Contains(a.Wanted, step.Container)
	switch step.Change {
	case Changed:
		return named || a.Wanted == nil
	case Optional:
		return named || a.Wanted == nil && a.Platform
	}
	return false
}

// decide says when a step asked for goes: now, unless something holds it back, or a member of its group.
func (s *Step) decide(steps []*Step, asked Asked) {
	var holding []string
	for _, other := range steps {
		if other != s && (s.Group == 0 || other.Group != s.Group) {
			continue
		}
		if other != s && asked.Wanted != nil && !slices.Contains(asked.Wanted, other.Container) {
			// The group is split on purpose: only the members asked for count.
			s.AheadOf = append(s.AheadOf, other.Container)
			continue
		}
		if other.Held != "" {
			holding = append(holding, other.Container)
		}
	}
	slices.Sort(s.AheadOf)
	switch {
	case asked.Force || len(holding) == 0:
		s.When = Now
	case s.Held != "":
		s.When = Pending
	default:
		s.When = Pending
		s.HeldWith = holding
	}
}

// inOrder orders steps as they are recreated: the infrastructure said first, then the backups, then Order, the control
// service just before the console.
func inOrder(a, b *Step) int {
	if by := a.rank() - b.rank(); by != 0 {
		return by
	}
	return strings.Compare(a.Container, b.Container)
}

func (s *Step) rank() int {
	switch at := slices.Index(Order, s.Role); {
	case s.Change == FullRestart:
		return -2
	case s.Role == "pg_backup":
		return -1
	case s.Role == "service_control":
		return slices.Index(Order, "admin")*2 - 1
	case at < 0:
		return len(Order) * 2
	default:
		return at * 2
	}
}

// group numbers the steps that change because of the same file, in the order they go.
func group(steps []*Step) {
	first := map[*Step]*Step{} // each one's link towards the first of its group
	root := func(step *Step) *Step {
		for first[step] != step {
			step = first[step]
		}
		return step
	}
	owners := map[string]*Step{}
	var changing []*Step
	for _, step := range steps {
		if step.Change != Changed {
			continue
		}
		changing = append(changing, step)
		first[step] = step
		for _, path := range slices.Concat(step.Reasons.Code, step.linked) {
			if owner, known := owners[path]; known {
				first[root(step)] = root(owner)
			} else {
				owners[path] = step
			}
		}
	}
	slices.SortStableFunc(changing, inOrder)
	numbers := map[*Step]int{}
	for _, step := range changing {
		of := root(step)
		if numbers[of] == 0 {
			numbers[of] = len(numbers) + 1
		}
		step.Group = numbers[of]
	}
}

// Summary is a plan in a few lists, for the playbook's output and the pages.
func Summary(steps []*Step) *pyjson.Object {
	those := func(is func(*Step) bool) []string {
		var names []string
		for _, step := range steps {
			if is(step) {
				names = append(names, step.Container)
			}
		}
		return names
	}
	return pyjson.Obj(
		"now", those(func(s *Step) bool { return s.When == Now }),
		"pending", those(func(s *Step) bool { return s.When == Pending }),
		"optional", those(func(s *Step) bool { return s.Change == Optional && s.When != Now }),
		"infrastructure", those(func(s *Step) bool { return s.Change == FullRestart }),
		"unchanged", those(func(s *Step) bool { return s.Change == Unchanged }),
	)
}

// shownFiles is how many files a line names before "and 3 more".
const shownFiles = 12

// String is the step in a line for a person: what changes, and whether it goes now.
func (s *Step) String() string {
	what := s.Reasons.String()
	switch {
	case s.When == Now:
		return fmt.Sprintf("%s: %s → now", s.Container, what)
	case s.When == Pending:
		why := s.Held
		if why == "" {
			why = "waits with " + strings.Join(s.HeldWith, ", ")
		}
		return fmt.Sprintf("%s: %s → pending (%s)", s.Container, what, why)
	case s.Change == FullRestart:
		return fmt.Sprintf("%s: %s → only by a full restart (--full)", s.Container, what)
	case s.Change == Absent:
		return s.Container + ": no container (watastart makes it)"
	case s.Change == Unchanged:
		return s.Container + ": unchanged"
	}
	return s.Container + ": " + what
}

// String is what differs, for a person.
func (r *Reasons) String() string {
	var parts []string
	if r.Language != "" {
		parts = append(parts, r.Language)
	}
	if n := len(r.Code); n > 0 {
		shown, more, s := strings.Join(r.Code[:min(n, shownFiles)], ", "), "", "s"
		if n > shownFiles {
			more = fmt.Sprintf(" and %d more", n-shownFiles)
		}
		if n == 1 {
			s = ""
		}
		parts = append(parts, fmt.Sprintf("code (%d file%s: %s%s)", n, s, shown, more))
	}
	if r.Libraries != nil {
		libraries := make([]string, len(r.Libraries))
		for i, library := range r.Libraries {
			libraries[i] = fmt.Sprintf("%s %s → %s", library.Name, orDash(library.From), orDash(library.To))
		}
		parts = append(parts, fmt.Sprintf("libraries (%s)", strings.Join(libraries, ", ")))
	}
	if len(r.Compose) > 0 {
		parts = append(parts, fmt.Sprintf("compose (%s)", strings.Join(r.Compose, ", ")))
	}
	if r.Image != "" {
		parts = append(parts, r.Image)
	}
	if r.Unknown != "" {
		parts = append(parts, r.Unknown)
	}
	if r.Platform != "" {
		parts = append(parts, fmt.Sprintf("platform only (%s): optional", r.Platform))
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, "; ")
}

func orDash(version string) string {
	if version == "" {
		return "-"
	}
	return version
}
