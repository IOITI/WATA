package pine

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Program is a rule with the sources it runs, as the runner is given them.
type Program struct {
	Rule
	Source         string   // of its script
	LibrarySources []string // of its libraries, in their order
}

// Program reads the sources a rule runs, and refuses it when one is no longer there as it was when the rule was saved.
func (r *Rules) Program(rule Rule) (*Program, error) {
	sources, err := r.sources(&rule)
	if err != nil {
		return nil, err
	}
	return &Program{rule, sources[0], sources[1:]}, nil
}

// Ticker is the chart of the rule as a script names it.
func (r *Rule) Ticker() Ticker {
	ticker := Ticker{Asset: r.Asset, Side: r.Side}
	if r.Bars.Kind == RangeBars {
		ticker.Ticks = r.Bars.Ticks
	}
	return ticker
}

// Timeframe is that of the chart as a script reads it. Bars of a range have none: they say a minute.
func (r *Rule) Timeframe() string {
	if r.Bars.Kind == TimeBars {
		return r.Bars.Timeframe
	}
	return "1"
}

// RunKey tells what a rule of rules.json runs: its script is loaded again once this changes.
func (r *Rule) RunKey() string {
	fields := make([]string, len(runFields))
	for i, field := range runFields {
		fields[i] = pytext.ReprOf(r.Kept.Get(field))
	}
	return strings.Join(fields, "\n")
}

// Reads is what a rule reads of the runs of its script, which is all the runner then keeps and answers. A script may raise
// an alert at every bar and draw twenty plots, for a rule that reads five alerts.
type Reads struct {
	All    bool     // every alert, whatever its title: a replay that takes each for a message
	Titles []string // those of the alertcondition() calls that become something, sorted
	Calls  bool     // the calls of alert()
	Plots  bool     // the plots. All of them, since {{plot_0}} counts them
}

// Object is what it reads as the runner is told it.
func (r Reads) Object() *pyjson.Object {
	object := pyjson.Obj("alerts", nil, "alert_calls", r.All || r.Calls, "plots", r.Plots)
	if !r.All {
		object.Set("alerts", r.Titles)
	}
	return object
}

// Reads is what the rule reads of the runs of its script. A plot may be named by the message of an alert: the sources
// are searched for one, their comments too, which is kept in doubt. all makes it read every alert.
func (p *Program) Reads(all bool) Reads {
	reads := Reads{All: all, Calls: cmp.Or(p.AlertCalls, Ignore) != Ignore, Plots: p.ConfidencePlot != ""}
	for _, mapped := range p.Alerts {
		if mapped.Action != Ignore {
			reads.Titles = append(reads.Titles, mapped.Title)
		}
	}
	slices.Sort(reads.Titles)
	reads.Titles = slices.Compact(reads.Titles)
	for _, source := range append([]string{p.Source}, p.LibrarySources...) {
		reads.Plots = reads.Plots || strings.Contains(source, "{{plot")
	}
	return reads
}

// Programs are the rules of rules.json as the engine runs them.
type Programs struct {
	Ready []*Program // in the order of the file
	// Refused says why each of the others cannot run.
	Refused []Refused
	// Contested are the indices on which more than one rule is live: the signals of none of these are sent.
	Contested map[string]bool
}

// Refused is a rule that cannot run.
type Refused struct {
	ID  string // "*" for the whole file, or for a rule that has none
	Why string
}

// refuse says why a rule cannot run, in the place of what was said before of the same one.
func (p *Programs) refuse(id, why string) {
	for i := range p.Refused {
		if p.Refused[i].ID == id {
			p.Refused[i].Why = why
			return
		}
	}
	p.Refused = append(p.Refused, Refused{id, why})
}

// Programs reads the rules to run them. Each is checked again, a file being possibly changed by hand, and its sources are
// those it pinned: what runs is what was saved, or nothing.
func (r *Rules) Programs() (Programs, error) {
	var found Programs
	loaded, err := r.Load()
	if errors.Is(err, ErrInvalid) {
		found.refuse("*", err.Error())
		return found, nil
	} else if err != nil {
		return found, err
	}
	live := map[string]bool{}
	found.Contested = map[string]bool{}
	for _, rule := range loaded.Rules {
		program, err := r.runnable(rule)
		if err != nil {
			id, is := rule.Kept.Get("id").(string)
			if !is {
				id = "*"
			}
			found.refuse(id, err.Error())
			continue
		}
		found.Ready = append(found.Ready, program)
		if rule.Mode == Live {
			if live[rule.Indice] {
				found.Contested[rule.Indice] = true
			}
			live[rule.Indice] = true
		}
	}
	return found, nil
}

func (r *Rules) runnable(rule Rule) (*Program, error) {
	if err := checkToRun(rule.Kept); err != nil {
		return nil, err
	}
	return r.Program(rule)
}

// checkToRun refuses a rule that is not as the admin would have saved it.
func checkToRun(rule *pyjson.Object) error {
	text := func(key string) string {
		found, _ := rule.Get(key).(string)
		return found
	}
	if !idPattern.MatchString(text("id")) {
		return invalid("A rule without a valid id")
	}
	if !slices.Contains(Modes, Mode(text("mode"))) {
		return invalid("Unknown mode %s", pytext.ReprOf(rule.Get("mode")))
	}
	if !labelPattern.MatchString(text("indice")) {
		return invalid("No valid indice")
	}
	if _, err := CheckAsset(rule.Get("asset")); err != nil {
		return err
	}
	if _, err := CheckBars(rule.Get("bars")); err != nil {
		return err
	}
	if _, err := CheckInputs(rule.Get("inputs")); err != nil {
		return err
	}
	if _, err := CheckAlerts(rule.Get("alerts")); err != nil {
		return err
	}
	if _, err := CheckHistoryDays(rule.Get("history_days")); err != nil {
		return err
	}
	side, calls := bars.Side(text("side")), Action(text("alert_calls"))
	if side != bars.BidSide && side != bars.AskSide || calls != Ignore && calls != Message {
		return invalid("No valid side or alert() calls")
	}
	list := rule.Get("libraries")
	libraries, is := list.([]any)
	for _, pinned := range append([]any{rule.Get("script")}, libraries...) {
		pin, _ := pinned.(*pyjson.Object)
		if !pin.Has("id") || !pin.Has("version") || !pin.Has("sha256") {
			return invalid("A pinned script without its id, version and sha256")
		}
	}
	// What is missing of the libraries is said as Python says it.
	switch {
	case !rule.Has("libraries"):
		return invalid("'libraries'")
	case !is:
		return invalid("'%s' object is not iterable", pyjson.TypeName(list))
	case slices.ContainsFunc(libraries, func(library any) bool { return !library.(*pyjson.Object).Has("name") }):
		return invalid("'name'")
	}
	return nil
}

// Watched are the rules of a file as the engine runs them, read again only once the file has changed.
type Watched struct {
	rules *Rules
	read  Programs
	seen  fs.FileInfo // the file they were read in; nil when there was none
}

// Watch follows the file of the rules.
func (r *Rules) Watch() *Watched { return &Watched{rules: r} }

// Programs are the rules as the file has them now.
func (w *Watched) Programs() (Programs, error) {
	file, err := os.Stat(w.rules.path)
	if errors.Is(err, fs.ErrNotExist) {
		file = nil
	} else if err != nil {
		return Programs{}, err
	}
	if file == nil || w.seen == nil || !unchanged(file, w.seen) {
		read, err := w.rules.Programs()
		if err != nil {
			return Programs{}, err
		}
		w.read, w.seen = read, file
	}
	return w.read, nil
}

func unchanged(a, b fs.FileInfo) bool {
	return a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && os.SameFile(a, b)
}
