package experiments

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/IOITI/wata/internal/pyjson"
)

// Experiment is an experiment as its events leave it. An optional value is nil when there is none.
type Experiment struct {
	ID, Title, Hypothesis, Family string
	Plan, MadeBy, MadeVia, Task   any // a text
	MotivatedBy, Criteria         []any
	OpenedAt                      string
	Runs                          []Run
	Elsewhere                     []Trials
	Trials                        int64
	Verdict                       string // "" while it is open
	Notes, ConcludedAt, Candidate any    // a text
	Checks                        any    // an object
	Forward, Review               *pyjson.Object
	// Cause is what it was opened to correct, About whose days that was noted on: "" for an experiment that says none.
	Cause, About string
}

// Run is a run of an experiment.
type Run struct {
	Run, Kind string
	Trials    int64
	Lockbox   bool
	Note, At  string
}

// Trials are configurations tried outside the runs.
type Trials struct {
	Trials   int64
	Note, At string
}

// Object is the experiment as the pages and Claude read it.
func (e *Experiment) Object() *pyjson.Object {
	runs := make([]any, len(e.Runs))
	for i, run := range e.Runs {
		runs[i] = pyjson.Obj("run", run.Run, "kind", run.Kind, "trials", run.Trials, "lockbox", run.Lockbox,
			"note", run.Note, "at", run.At)
	}
	elsewhere := make([]any, len(e.Elsewhere))
	for i, entry := range e.Elsewhere {
		elsewhere[i] = pyjson.Obj("trials", entry.Trials, "note", entry.Note, "at", entry.At)
	}
	var verdict any
	if e.Verdict != "" {
		verdict = e.Verdict
	}
	said := pyjson.Obj("id", e.ID, "title", e.Title, "hypothesis", e.Hypothesis, "family", e.Family,
		"plan", e.Plan, "made_by", e.MadeBy, "made_via", e.MadeVia, "task", e.Task,
		"motivated_by", e.MotivatedBy, "criteria", e.Criteria, "opened_at", e.OpenedAt,
		"runs", runs, "elsewhere", elsewhere, "trials", e.Trials, "verdict", verdict, "notes", e.Notes,
		"concluded_at", e.ConcludedAt, "candidate", e.Candidate, "checks", e.Checks,
		"forward", pyjson.ObjectOrNull(e.Forward), "review", pyjson.ObjectOrNull(e.Review))
	if e.Cause != "" {
		said.Set("cause", e.Cause).Set("about", pyjson.TextOrNull(e.About))
	}
	return said
}

// reader takes the values an event must hold, and remembers the first that is missing.
type reader struct {
	event *pyjson.Object
	err   error
}

func (r *reader) value(key string) any {
	if !r.event.Has(key) && r.err == nil {
		r.err = fmt.Errorf("an event of the experiment journal has no %q", key)
	}
	return r.event.Get(key)
}

func (r *reader) text(key string) string {
	text, _ := r.value(key).(string)
	return text
}

func (r *reader) whole(key string) int64 {
	n, _ := pyjson.Whole(r.value(key))
	return n
}

// Experiments are every experiment, its runs and its conclusion, oldest first.
func (j *Journal) Experiments() ([]*Experiment, error) {
	events, err := j.events()
	if err != nil {
		return nil, err
	}
	var found []*Experiment
	places := map[string]int{}
	for _, event := range events {
		r := reader{event: event}
		key, _ := event.Get("experiment").(string)
		kind := r.text("event")
		place, known := places[key]
		switch {
		case kind == "opened":
			motivated := event.List("motivated_by")
			criteria := event.List("criteria")
			opened := &Experiment{
				ID: key, Title: r.text("title"), Hypothesis: r.text("hypothesis"), Family: r.text("family"),
				Plan: event.Get("plan"), MadeBy: event.Get("made_by"), MadeVia: event.Get("made_via"), Task: event.Get("task"),
				MotivatedBy: append([]any{}, motivated...), Criteria: append([]any{}, criteria...), OpenedAt: r.text("at"),
				Cause: event.Text("cause"), About: event.Text("about"),
			}
			if known {
				found[place] = opened
			} else {
				places[key] = len(found)
				found = append(found, opened)
			}
		case !known:
		case kind == "run":
			note, _ := event.Get("note").(string)
			run := Run{Run: r.text("run"), Kind: r.text("kind"), Trials: r.whole("trials"),
				Lockbox: pyjson.Truthy(event.Get("lockbox")), Note: note, At: r.text("at")}
			found[place].Runs = append(found[place].Runs, run)
			found[place].Trials += run.Trials
		case kind == "trials":
			entry := Trials{Trials: r.whole("trials"), Note: r.text("note"), At: r.text("at")}
			found[place].Elsewhere = append(found[place].Elsewhere, entry)
			found[place].Trials += entry.Trials
		case kind == "concluded":
			e := found[place]
			e.Verdict, e.Notes, e.ConcludedAt = r.text("verdict"), r.value("notes"), r.value("at")
			e.Candidate, e.Checks = event.Get("candidate"), event.Get("checks")
		case kind == "forward":
			// The check's newest word: its start, then its end with what it found.
			facts := pyjson.Obj()
			for name, value := range event.All() {
				if name != "event" && name != "experiment" && name != "at" {
					facts.Set(name, value)
				}
			}
			var started, ended any
			if before := found[place].Forward; before != nil {
				started = before.Get("started_at")
			}
			switch event.Get("state") {
			case "started":
				started = r.value("at")
			case "ended":
				ended = r.value("at")
			}
			found[place].Forward = facts.Set("started_at", started).Set("ended_at", ended)
		case kind == "reviewed":
			found[place].Review = pyjson.Obj("conversation", event.Get("conversation"), "tone", event.Get("tone"),
				"line", event.Get("line"), "at", r.value("at"))
		}
		// Any other event (written by a newer admin) is left aside: an older one still reads the journal.
		if r.err != nil {
			return nil, r.err
		}
	}
	return found, nil
}

// Get gives one experiment; a Refusal that is ErrUnknown when there is none.
func (j *Journal) Get(id string) (*Experiment, error) {
	experiments, err := j.Experiments()
	if err != nil {
		return nil, err
	}
	for _, experiment := range experiments {
		if experiment.ID == id {
			return experiment, nil
		}
	}
	return nil, &Refusal{Sentence: "No experiment " + repr(id), unknown: true}
}

// Family is a family of ideas with its trials.
type Family struct {
	Name   string
	Trials int64
}

// FamilyTrials is how many configurations the family was tried with, every experiment of it together.
func (j *Journal) FamilyTrials(family string) (int64, error) {
	experiments, err := j.Experiments()
	var total int64
	for _, experiment := range experiments {
		if experiment.Family == family {
			total += experiment.Trials
		}
	}
	return total, err
}

// Families are every family of ideas with its trials, the most tried first.
func (j *Journal) Families() ([]Family, error) {
	experiments, err := j.Experiments()
	var found []Family
	places := map[string]int{}
	for _, experiment := range experiments {
		place, known := places[experiment.Family]
		if !known {
			place = len(found)
			places[experiment.Family] = place
			found = append(found, Family{Name: experiment.Family})
		}
		found[place].Trials += experiment.Trials
	}
	slices.SortFunc(found, func(a, b Family) int {
		return cmp.Or(cmp.Compare(b.Trials, a.Trials), cmp.Compare(a.Name, b.Name))
	})
	return found, err
}

// TrialsUntil is the trials a family had been tried with by moment (a time of the journal, …Z): the configurations
// tried before a run and with it, not those tried after, which are what its figures are corrected with.
func TrialsUntil(experiments []*Experiment, family, moment string) int64 {
	var total int64
	for _, experiment := range experiments {
		if experiment.Family != family {
			continue
		}
		for _, run := range experiment.Runs {
			if run.At <= moment {
				total += run.Trials
			}
		}
		for _, entry := range experiment.Elsewhere {
			if entry.At <= moment {
				total += entry.Trials
			}
		}
	}
	return total
}
