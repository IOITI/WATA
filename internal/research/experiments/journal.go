// Package experiments is the experiment journal: what was tried, why, what came of it, and how many configurations
// each family of ideas was tried with, with the lock box beside it.
//
// The count matters: the best of two hundred configurations looks good by chance alone, so the overfitting figures are
// worked out with the trials of the family, every run and every combination of a sweep counting as one. The journal is
// one event a line, never rewritten, read and written by either language.
package experiments

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The words an experiment is concluded with.
const (
	Kept         = "kept"
	Rejected     = "rejected"
	Inconclusive = "inconclusive"
)

// The two ways a criterion bounds its figure.
const (
	AtLeast = "at_least"
	AtMost  = "at_most"
)

const (
	// MaxText is the most characters of a hypothesis, a plan, a conclusion or a note.
	MaxText = 2000
	// A title and a family are named on one line, shorter: they are said in the AI agent's briefs and reviews.
	maxTitle  = 200
	maxFamily = 80
	// What the journal takes, so that no caller makes it grow without end (every tool reads it whole).
	maxOpen         = 100
	maxOpenedADay   = 50
	maxJournalBytes = 32 * 1024 * 1024

	maxTrialsElsewhere = 100_000
	maxMotivatingDays  = 20
	maxCriteria        = 6
	maxReviewLine      = 200
	// Two family names this alike are taken for one spelt twice (a family's trials correct its sweeps).
	similarFamily = 0.8

	// The folder beside the backtests where the server keeps its journal and lock box.
	serverFolder = "_research"
)

var (
	criterionFigure = regexp.MustCompile(`^[a-z][a-z_]{0,39}$`)
	causeName       = regexp.MustCompile(`^[a-z][a-z_]{0,23}$`)
	strategyName    = regexp.MustCompile(`^(rule|configuration|script):[0-9a-f]{12}$`)
	notInFamily     = regexp.MustCompile(`[^a-z0-9]+`)
	verdicts        = []string{Kept, Rejected, Inconclusive}
	reviewTones     = []string{"positive", "mixed", "negative", "neutral"}
)

// ErrUnknown is what errors.Is finds in the refusal of an experiment that is not in the journal.
var ErrUnknown = errors.New("unknown experiment")

// Refusal is a request the journal refuses, said in a sentence.
type Refusal struct {
	Sentence string
	unknown  bool
}

func (r *Refusal) Error() string { return r.Sentence }

// Is tells a refusal of an unknown experiment from the others.
func (r *Refusal) Is(target error) bool { return r.unknown && target == ErrUnknown }

func refuse(said string, values ...any) error {
	return &Refusal{Sentence: fmt.Sprintf(said, values...)}
}

// Journal is a journal file and its lock box.
type Journal struct {
	path, lockboxPath string
	now               func() time.Time
	newID             func() string
	// A line being appended by another goroutine could otherwise be read in part, and the read fail (CI, 2026-11-19:
	// one thread of eight stopped, 159 trials counted of 160).
	lock sync.Mutex
}

// Open gives the journal kept in two files; now is the clock, time.Now when nil.
func Open(journalPath, lockboxPath string, now func() time.Time) *Journal {
	if now == nil {
		now = time.Now
	}
	return &Journal{path: journalPath, lockboxPath: lockboxPath, now: now, newID: randomID}
}

// Server is the journal and the lock box the server keeps for the research of its agents, beside the backtests.
func Server(backtestsPath string) *Journal {
	root := filepath.Join(backtestsPath, serverFolder)
	return Open(filepath.Join(root, "experiments.jsonl"), filepath.Join(root, "lockbox.json"), nil)
}

func randomID() string {
	var raw [3]byte
	rand.Read(raw[:]) //nolint:errcheck // never fails
	return hex.EncodeToString(raw[:])
}

func (j *Journal) stamp() string { return j.now().UTC().Format(pytime.Zulu) }

func (j *Journal) append(event *pyjson.Object) (*pyjson.Object, error) {
	if err := os.MkdirAll(filepath.Dir(j.path), 0o755); err != nil { //nolint:gosec // as Python makes it
		return nil, err
	}
	var size int64
	if found, err := os.Stat(j.path); err == nil {
		size = found.Size()
	}
	if size > maxJournalBytes {
		return nil, refuse("The experiment journal holds %d MB, past the %d MB it takes: nothing more is written to it",
			size/(1024*1024), maxJournalBytes/(1024*1024))
	}
	line := event.Clone().Set("at", j.stamp())
	j.lock.Lock()
	defer j.lock.Unlock()
	if err := jsonfile.Append(j.path, line, pyjson.Style{}); err != nil {
		return nil, err
	}
	return event, nil
}

func (j *Journal) events() ([]*pyjson.Object, error) {
	j.lock.Lock()
	content, err := os.ReadFile(j.path)
	j.lock.Unlock()
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(string(content), "\r\n", "\n"), "\r", "\n"), "\n")
	// The last piece is empty, or a line another process is still writing: left for the next read.
	lines = lines[:len(lines)-1]
	events := make([]*pyjson.Object, 0, len(lines))
	for _, line := range lines {
		if pytext.Strip(line) == "" {
			continue
		}
		value, err := pyjson.UnmarshalString(line)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(j.path), err)
		}
		event, is := value.(*pyjson.Object)
		if !is {
			return nil, fmt.Errorf("%s holds a line that is no event", filepath.Base(j.path))
		}
		events = append(events, event)
	}
	return events, nil
}

// Opening is what an experiment is opened with. What is left empty (nil) is not written.
type Opening struct {
	Title, Hypothesis, Family string
	Plan                      string
	MadeBy                    *string
	// MadeVia is who asked through what: an MCP token's name, or agent:<conversation>.
	MadeVia string
	// MotivatedBy are the days its idea came from, as CheckedDays takes them.
	MotivatedBy any
	// Criteria are what it sets itself before any run, as CheckedCriteria takes them.
	Criteria any
	// Task is the research task it belongs to.
	Task string
	// Cause is what the days it corrects were noted for, "" for none; About the strategy whose days those are
	// (rule:<id>, configuration:<id> or script:<id>), "" when it says none.
	Cause, About string
}

// New opens an experiment: the event written, its id under experiment.
func (j *Journal) New(opening Opening) (*pyjson.Object, error) {
	title, hypothesis, family := pytext.Strip(opening.Title), pytext.Strip(opening.Hypothesis), pytext.Strip(opening.Family)
	if title == "" || hypothesis == "" || family == "" {
		return nil, refuse("An experiment has a title, a hypothesis and a family")
	}
	for _, text := range []string{title, hypothesis, family, opening.Plan} {
		if pytext.Len(text) > MaxText {
			return nil, refuse("An experiment's texts are %d characters at most", MaxText)
		}
	}
	if pytext.Len(title) > maxTitle || pytext.Len(family) > maxFamily ||
		len(pytext.SplitLines(title)) > 1 || len(pytext.SplitLines(family)) > 1 {
		return nil, refuse("A title is one line of %d characters at most, a family one of %d", maxTitle, maxFamily)
	}
	switch {
	case opening.Cause != "" && !causeName.MatchString(opening.Cause):
		return nil, refuse("cause is one of the causes the days are noted for")
	case opening.About != "" && opening.Cause == "":
		return nil, refuse("about says whose days a cause was noted on: name the cause too")
	case opening.About != "" && !strategyName.MatchString(opening.About):
		return nil, refuse("about is the strategy of the cause: rule:<id>, configuration:<id> or script:<id>")
	}
	experiments, err := j.Experiments()
	if err != nil {
		return nil, err
	}
	moment := j.now().UTC()
	today := moment.Format(time.DateOnly)
	open, opened := 0, 0
	for _, experiment := range experiments {
		if experiment.Verdict == "" {
			open++
		}
		if strings.HasPrefix(experiment.OpenedAt, today) {
			opened++
		}
	}
	if open >= maxOpen {
		return nil, refuse("%d experiments are open: conclude some before opening another", maxOpen)
	}
	if opened >= maxOpenedADay {
		return nil, refuse("%d experiments were opened today (UTC): open more tomorrow", maxOpenedADay)
	}
	// A day ahead of UTC's: the trading timezone's day may have begun already.
	days, err := CheckedDays(opening.MotivatedBy, pytime.DateOf(moment).Add(1))
	if err != nil {
		return nil, err
	}
	criteria, err := CheckedCriteria(opening.Criteria)
	if err != nil {
		return nil, err
	}
	event := pyjson.Obj("event", "opened", "experiment", j.newID(), "title", title, "hypothesis", hypothesis, "family", family)
	if opening.Plan != "" {
		event.Set("plan", pytext.Strip(opening.Plan))
	}
	if opening.MadeBy != nil {
		event.Set("made_by", *opening.MadeBy)
	}
	if opening.MadeVia != "" {
		event.Set("made_via", pytext.Head(opening.MadeVia, 120))
	}
	if len(days) > 0 {
		written := make([]any, len(days))
		for i, day := range days {
			written[i] = day
		}
		event.Set("motivated_by", written)
	}
	if len(criteria) > 0 {
		written := make([]any, len(criteria))
		for i, criterion := range criteria {
			written[i] = criterion.Object()
		}
		event.Set("criteria", written)
	}
	if opening.Task != "" {
		event.Set("task", pytext.Head(opening.Task, 40))
	}
	if opening.Cause != "" {
		event.Set("cause", opening.Cause)
	}
	if opening.About != "" {
		event.Set("about", opening.About)
	}
	return j.append(event)
}

// RecordRun writes down a run of an experiment, with the configurations it tried.
func (j *Journal) RecordRun(id, run, kind string, trials int64, lockbox bool, note string) (*pyjson.Object, error) {
	if _, err := j.Get(id); err != nil {
		return nil, err
	}
	return j.append(pyjson.Obj("event", "run", "experiment", id, "run", run, "kind", kind, "trials", trials,
		"lockbox", lockbox, "note", note))
}

// RecordTrials counts configurations of an open experiment tried outside its runs, listed apart with what they were.
func (j *Journal) RecordTrials(id string, trials int64, note string) (*pyjson.Object, error) {
	if trials < 1 || trials > maxTrialsElsewhere {
		return nil, refuse("Trials made elsewhere are a whole number from 1 to %s", pynum.GroupedInt(maxTrialsElsewhere))
	}
	text := pytext.Strip(note)
	if text == "" || pytext.Len(text) > MaxText {
		return nil, refuse("Say what was tried, where and on which days, in %d characters at most", MaxText)
	}
	found, err := j.Get(id)
	if err != nil {
		return nil, err
	}
	if found.Verdict != "" {
		return nil, refuse("Experiment %s is concluded (%s): write them in an open experiment of its family", id, found.Verdict)
	}
	return j.append(pyjson.Obj("event", "trials", "experiment", id, "trials", trials, "note", text))
}

// Conclude concludes an experiment, with what it rests on in notes. candidate is the run it keeps ("" for none),
// checks how that run stood against the bar then (nil for none).
func (j *Journal) Conclude(id, verdict, notes, candidate string, checks *pyjson.Object) (*pyjson.Object, error) {
	if !slices.Contains(verdicts, verdict) {
		return nil, refuse("A verdict is one of %s", strings.Join(verdicts, ", "))
	}
	if pytext.Len(notes) > MaxText {
		return nil, refuse("A conclusion is %d characters at most", MaxText)
	}
	if _, err := j.Get(id); err != nil {
		return nil, err
	}
	event := pyjson.Obj("event", "concluded", "experiment", id, "verdict", verdict, "notes", pytext.Strip(notes))
	if candidate != "" {
		event.Set("candidate", candidate)
	}
	if checks != nil && checks.Len() > 0 {
		event.Set("checks", checks)
	}
	return j.append(event)
}

// RecordForward writes that a forward check of the experiment's candidate started or ended, with what it found then.
func (j *Journal) RecordForward(id, check, state string, facts *pyjson.Object) (*pyjson.Object, error) {
	if state != "started" && state != "ended" {
		return nil, refuse("A forward check is started or ended")
	}
	if _, err := j.Get(id); err != nil {
		return nil, err
	}
	event := pyjson.Obj()
	if facts != nil {
		event = facts.Clone()
	}
	event.Set("event", "forward").Set("experiment", id).Set("check", check).Set("state", state)
	return j.append(event)
}

// RecordReview writes a skeptic's review of the experiment's kept conclusion: the conversation it was made in, and its
// verdict on the candidate (nil: it set none). The newest review is the one folded in.
func (j *Journal) RecordReview(id, conversation string, tone, line *string) (*pyjson.Object, error) {
	if tone != nil && !slices.Contains(reviewTones, *tone) {
		return nil, refuse("A review's tone is one of %s", strings.Join(reviewTones, ", "))
	}
	if _, err := j.Get(id); err != nil {
		return nil, err
	}
	var said any
	if line != nil {
		if text := pytext.Head(strings.Join(pytext.Fields(*line), " "), maxReviewLine); text != "" {
			said = text
		}
	}
	return j.append(pyjson.Obj("event", "reviewed", "experiment", id, "conversation", conversation,
		"tone", pyjson.OrNull(tone), "line", said))
}
