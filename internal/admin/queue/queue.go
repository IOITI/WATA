// Package queue is the research queue: hypotheses waiting to be tried, the operator's, the AI agent's and Claude's,
// which the autopilot routine works through one at a time.
//
// A hypothesis is one the data can refute, its family of ideas, what it must show and the days it came from, with who
// filed it: the operator, from the Research queue page or a run's autopsy, or a research task, the agent's
// (agent:<conversation>) or one Claude concluded (claude:<token>). It is waiting, taken by a task, done or dropped.
//
// The operator's are taken first, in the operator's order; then the others, oldest first, those of a family tried long
// with no kept conclusion that held on later days put last: the next try of an idea that keeps failing waits.
//
// They are kept in research_queue.json beside the agent's conversations, written whole with a revision, so that a change
// made meanwhile is never overwritten. The agent and Claude keep AgentWaiting of them waiting at most between them,
// PerConversation from one conversation. Nothing here trades, nor starts anything by itself: the autopilot asks for a
// task.
package queue

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/verdict"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

const file = "research_queue.json"

var itemID = regexp.MustCompile(`^q[0-9a-f]{8}\n?$`)

// The states of a hypothesis.
const (
	Waiting = "waiting"
	Taken   = "taken"
	Done    = "done"
	Dropped = "dropped"
)

// Operator is who files the operator's own.
const Operator = "operator"

// What the agent may keep waiting, in all and from one conversation.
const (
	AgentWaiting    = 20
	PerConversation = 3
)

const (
	keptSettled = 100 // once done or dropped, the newest
	maxTitle    = 120
	maxText     = 2000
	maxSource   = 80
	tiredTrials = 100
	// A hypothesis taken whose task never started (the console stopped in between) waits again after this long.
	startingFor = 10 * time.Minute
)

// Tired gives the families tried long with no kept conclusion that held on later days, from the track record.
func Tired(record *pyjson.Object) map[string]bool {
	found := map[string]bool{}
	for _, entry := range record.Objects("families") {
		trials, _ := pyjson.Real(entry.Get("trials"))
		if trials >= tiredTrials && !pyjson.Truthy(entry.In("forward").Get("held")) {
			found[entry.Text("family")] = true
		}
	}
	return found
}

func written(item *pyjson.Object) string {
	if at := item.Text("updated_at"); at != "" {
		return at
	}
	return item.Text("created_at")
}

// Ordered gives the waiting hypotheses in the order they are taken, then the others, newest first.
func Ordered(items []*pyjson.Object, tired map[string]bool) []*pyjson.Object {
	var operators, others, rest []*pyjson.Object
	for _, item := range items {
		switch {
		case item.Get("state") != Waiting:
			rest = append(rest, item)
		case item.Get("by") == Operator:
			operators = append(operators, item)
		default:
			others = append(others, item)
		}
	}
	place := func(item *pyjson.Object) float64 { n, _ := pyjson.Real(item.Get("order")); return n }
	held := func(item *pyjson.Object) int {
		if family, is := item.Get("family").(string); is && tired[family] {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(operators, func(a, b *pyjson.Object) int {
		return cmp.Or(cmp.Compare(place(a), place(b)), strings.Compare(a.Text("created_at"), b.Text("created_at")))
	})
	slices.SortStableFunc(others, func(a, b *pyjson.Object) int {
		return cmp.Or(cmp.Compare(held(a), held(b)), strings.Compare(a.Text("created_at"), b.Text("created_at")))
	})
	slices.SortStableFunc(rest, func(a, b *pyjson.Object) int { return strings.Compare(written(b), written(a)) })
	return append(append(append([]*pyjson.Object{}, operators...), others...), rest...)
}

func stripped(value any) string {
	if !pyjson.Truthy(value) {
		return ""
	}
	return pytext.Strip(pytext.Str(value))
}

// CheckedItem is a hypothesis's words, criteria and days, checked as an experiment's are.
func CheckedItem(fields *pyjson.Object, today pytime.Date) (*pyjson.Object, error) {
	title, hypothesis, family := stripped(fields.Get("title")), stripped(fields.Get("hypothesis")), stripped(fields.Get("family"))
	if title == "" || hypothesis == "" || family == "" {
		return nil, refuse.Invalidf("A hypothesis has a title, the hypothesis itself and its family")
	}
	long := func(name string) bool {
		value := fields.Get(name)
		return pyjson.Truthy(value) && pytext.Len(pytext.Str(value)) > maxText
	}
	if pytext.Len(title) > maxTitle || long("hypothesis") || long("rationale") {
		return nil, refuse.Invalidf("%s", fmt.Sprintf("A title is %d characters at most, a hypothesis %d", maxTitle, maxText))
	}
	criteria, err := experiments.CheckedCriteria(fields.Get("criteria"))
	if err != nil {
		return nil, refuse.Invalidf("%s", err.Error())
	}
	days, err := experiments.CheckedDays(fields.Get("motivated_by"), today)
	if err != nil {
		return nil, refuse.Invalidf("%s", err.Error())
	}
	figures := verdict.CriteriaFigures()
	kept := []any{}
	for _, criterion := range criteria {
		if !slices.Contains(figures, criterion.Figure) {
			return nil, refuse.Invalidf("%s", "No figure "+pytext.Repr(criterion.Figure)+": a criterion is one of "+strings.Join(figures, ", "))
		}
		kept = append(kept, criterion.Object())
	}
	motivated := []any{}
	for _, day := range days {
		motivated = append(motivated, day)
	}
	var rationale any
	if why := stripped(fields.Get("rationale")); why != "" {
		rationale = why
	}
	return pyjson.Obj("title", title, "hypothesis", hypothesis, "family", pytext.Head(family, 80), "rationale", rationale,
		"criteria", kept, "motivated_by", motivated), nil
}

// Queue is the queue beside the agent's conversations.
type Queue struct {
	path string
	now  func() time.Time
	id   func() string // a new hypothesis's
	keep int           // done or dropped ones kept
	mu   sync.Mutex    // held by every change
}

// New is the queue of the agent's folder.
func New(agentPath string, now func() time.Time) *Queue {
	return &Queue{path: filepath.Join(agentPath, file), now: now, keep: keptSettled, id: func() string {
		drawn := make([]byte, 4)
		_, _ = rand.Read(drawn) // never fails
		return "q" + hex.EncodeToString(drawn)
	}}
}

// Numbered has new hypotheses take their ids from id: for tests, where they are told apart.
func (q *Queue) Numbered(id func() string) { q.id = id }

func (q *Queue) stamp(before time.Duration) string {
	return q.now().Add(-before).UTC().Format(pytime.Zulu)
}

// read gives the hypotheses, none when the file cannot be read.
func (q *Queue) read() []*pyjson.Object {
	object, err := jsonfile.Object(q.path)
	if err != nil {
		return nil //nolint:nilerr // a queue that cannot be read holds nothing, as Python takes it
	}
	return object.Objects("items")
}

func revisionOf(items []*pyjson.Object) (string, error) {
	text, err := pyjson.Marshal(listed(items), pyjson.Style{SortKeys: true})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])[:16], nil
}

func listed(items []*pyjson.Object) []any {
	list := make([]any, len(items))
	for i, item := range items {
		list[i] = item
	}
	return list
}

// Load gives the revision, and the hypotheses in their order: what the page is answered.
func (q *Queue) Load(tired map[string]bool) (*pyjson.Object, error) {
	items := q.read()
	revision, err := revisionOf(items)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("revision", revision, "items", listed(Ordered(items, tired))), nil
}

func (q *Queue) write(items []*pyjson.Object) (string, error) {
	var settled []*pyjson.Object
	over := func(item *pyjson.Object) bool { return item.Get("state") == Done || item.Get("state") == Dropped }
	for _, item := range items {
		if over(item) {
			settled = append(settled, item)
		}
	}
	slices.SortStableFunc(settled, func(a, b *pyjson.Object) int { return strings.Compare(written(b), written(a)) })
	kept := map[any]bool{}
	for _, item := range settled[:min(len(settled), q.keep)] {
		kept[item.Get("id")] = true
	}
	left := slices.DeleteFunc(slices.Clone(items), func(item *pyjson.Object) bool { return over(item) && !kept[item.Get("id")] })
	if err := os.MkdirAll(filepath.Dir(q.path), 0o755); err != nil { //nolint:gosec // as Python makes it
		return "", err
	}
	if err := jsonfile.Write(q.path, pyjson.Obj("items", listed(left)), pyjson.Style{Indent: 1, Unicode: true}); err != nil {
		return "", err
	}
	return revisionOf(left)
}

// changed applies a change to the hypotheses as they are, and writes them: it gives the new revision and the item the
// change was about. revision, when one is given, is the one the change was made from.
func (q *Queue) changed(revision *string, change func(items []*pyjson.Object) ([]*pyjson.Object, *pyjson.Object, error)) (string, *pyjson.Object, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	items := q.read()
	if revision != nil {
		now, err := revisionOf(items)
		if err != nil {
			return "", nil, err
		}
		if *revision != now {
			return "", nil, refuse.NotPossiblef("The research queue changed since this page read it: read it again")
		}
	}
	items, item, err := change(items)
	if err != nil {
		return "", nil, err
	}
	after, err := q.write(items)
	return after, item, err
}

func find(items []*pyjson.Object, id string) (*pyjson.Object, error) {
	if itemID.MatchString(id) {
		for _, item := range items {
			if item.Get("id") == id {
				return item, nil
			}
		}
	}
	return nil, refuse.Invalidf("%s", "No hypothesis "+pytext.Repr(id)+" in the queue")
}

// Filed is who files a hypothesis: the operator (By Operator, Source what it came from), or the agent or Claude
// (By agent:<conversation> or claude:<token>, from a conversation).
type Filed struct {
	By, Conversation, Source string
	Today                    pytime.Date
	Revision                 *string // the one the page read, when it gives one
}

func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// Add files a hypothesis, last of the operator's when it is theirs; the agent's and Claude's are held to the caps they
// share. Filed again by the same conversation, it is the one already there. It gives the revision and the hypothesis.
func (q *Queue) Add(fields *pyjson.Object, filed Filed) (string, *pyjson.Object, error) {
	checked, err := CheckedItem(fields, filed.Today)
	if err != nil {
		return "", nil, err
	}
	return q.changed(filed.Revision, func(items []*pyjson.Object) ([]*pyjson.Object, *pyjson.Object, error) {
		if filed.Conversation != "" {
			for _, item := range items {
				if item.Get("conversation_from") == filed.Conversation && item.Get("title") == checked.Get("title") {
					return items, item, nil
				}
			}
		}
		if filed.By != Operator {
			waiting, own := 0, 0
			for _, item := range items {
				if item.Get("state") == Waiting && item.Get("by") != Operator {
					waiting++
				}
				if filed.Conversation != "" && item.Get("conversation_from") == filed.Conversation {
					own++
				}
			}
			if waiting >= AgentWaiting {
				return nil, nil, refuse.NotPossiblef("%s", fmt.Sprintf("The queue holds %d hypotheses of the agent's and Claude's "+
					"already: they are tried first", AgentWaiting))
			}
			if own >= PerConversation {
				return nil, nil, refuse.NotPossiblef("%s", fmt.Sprintf("A conversation files %d hypotheses at most", PerConversation))
			}
		}
		order := int64(0)
		if filed.By == Operator {
			last := int64(0)
			for _, item := range items {
				if n, is := pyjson.Whole(item.Get("order")); is && item.Get("by") == Operator && n > last {
					last = n
				}
			}
			order = last + 1
		}
		item := pyjson.Obj("id", q.id())
		for key, value := range checked.All() {
			item.Set(key, value)
		}
		var source any
		if filed.Source != "" {
			source = pytext.Head(filed.Source, maxSource)
		}
		item.Set("by", filed.By).Set("conversation_from", orNull(filed.Conversation)).Set("source", source).
			Set("state", Waiting).Set("order", order).Set("created_at", q.stamp(0)).Set("updated_at", nil).
			Set("taken_at", nil).Set("conversation", nil).Set("experiment", nil).Set("conclusion", nil)
		return append(items, item), item, nil
	})
}

// Edit is the operator's change of a hypothesis: its words, its state (dropped, or waiting again), or its place among
// theirs.
type Edit struct {
	Fields *pyjson.Object // the words changed; nil or empty for none
	State  *string
	Move   *int
	Today  pytime.Date
}

// Edit changes a hypothesis from the revision the page read.
func (q *Queue) Edit(id, revision string, edit Edit) (string, *pyjson.Object, error) {
	return q.changed(&revision, func(items []*pyjson.Object) ([]*pyjson.Object, *pyjson.Object, error) {
		item, err := find(items, id)
		if err != nil {
			return nil, nil, err
		}
		if edit.Fields.Len() > 0 {
			merged := item.Clone()
			for key, value := range edit.Fields.All() {
				merged.Set(key, value)
			}
			checked, err := CheckedItem(merged, edit.Today)
			if err != nil {
				return nil, nil, err
			}
			for key, value := range checked.All() {
				item.Set(key, value)
			}
		}
		if edit.State != nil {
			if (*edit.State != Waiting && *edit.State != Dropped) || item.Get("state") == Taken {
				return nil, nil, refuse.NotPossiblef("A hypothesis being tried is left to its task; another is dropped or waits again")
			}
			item.Set("state", *edit.State)
		}
		if edit.Move != nil {
			// Moved among the operator's waiting ones; one of the agent's moved there becomes the operator's.
			var theirs []*pyjson.Object
			for _, entry := range Ordered(items, nil) {
				if entry.Get("state") == Waiting && entry.Get("by") == Operator && entry != item {
					theirs = append(theirs, entry)
				}
			}
			theirs = slices.Insert(theirs, max(0, min(len(theirs), *edit.Move)), item)
			item.Set("by", Operator)
			for number, entry := range theirs {
				entry.Set("order", int64(number+1))
			}
		}
		item.Set("updated_at", q.stamp(0))
		return items, item, nil
	})
}

// Remove takes a hypothesis out, unless it is being tried.
func (q *Queue) Remove(id, revision string) (string, error) {
	after, _, err := q.changed(&revision, func(items []*pyjson.Object) ([]*pyjson.Object, *pyjson.Object, error) {
		item, err := find(items, id)
		if err != nil {
			return nil, nil, err
		}
		if item.Get("state") == Taken {
			return nil, nil, refuse.NotPossiblef("A hypothesis being tried is left to its task")
		}
		at := slices.IndexFunc(items, func(one *pyjson.Object) bool { return pyjson.Equal(one, item) })
		return slices.Delete(items, at, at+1), nil, nil
	})
	return after, err
}

func (q *Queue) take(item *pyjson.Object, conversation any) {
	now := q.stamp(0)
	item.Set("state", Taken).Set("conversation", conversation).Set("taken_at", now).Set("updated_at", now)
}

// Take has a task take a hypothesis, by its conversation ("" while it starts): it is the task's until it ends.
func (q *Queue) Take(id, conversation string) (*pyjson.Object, error) {
	_, item, err := q.changed(nil, func(items []*pyjson.Object) ([]*pyjson.Object, *pyjson.Object, error) {
		item, err := find(items, id)
		if err != nil {
			return nil, nil, err
		}
		if item.Get("state") != Waiting {
			return nil, nil, refuse.NotPossiblef("This hypothesis is not waiting any more")
		}
		q.take(item, orNull(conversation))
		return items, item, nil
	})
	return item, err
}

// TakeNext takes the next waiting hypothesis at once, for a task about to start (Started names it); nil when none waits.
func (q *Queue) TakeNext(tired map[string]bool) (*pyjson.Object, error) {
	_, item, err := q.changed(nil, func(items []*pyjson.Object) ([]*pyjson.Object, *pyjson.Object, error) {
		for _, entry := range Ordered(items, tired) {
			if entry.Get("state") == Waiting {
				q.take(entry, nil)
				return items, entry, nil
			}
		}
		return items, nil, nil
	})
	return item, err
}

// whileTaken changes a hypothesis that a task holds.
func (q *Queue) whileTaken(id string, change func(item *pyjson.Object)) error {
	_, _, err := q.changed(nil, func(items []*pyjson.Object) ([]*pyjson.Object, *pyjson.Object, error) {
		item, err := find(items, id)
		if err != nil {
			return nil, nil, err
		}
		if item.Get("state") == Taken {
			change(item)
		}
		return items, nil, nil
	})
	return err
}

// Started notes the conversation of the task that took a hypothesis, once it started.
func (q *Queue) Started(id, conversation string) error {
	return q.whileTaken(id, func(item *pyjson.Object) {
		item.Set("conversation", conversation).Set("updated_at", q.stamp(0))
	})
}

// PutBack has a hypothesis whose task could not start wait again, in its place.
func (q *Queue) PutBack(id string) error {
	return q.whileTaken(id, func(item *pyjson.Object) {
		item.Set("state", Waiting).Set("conversation", nil).Set("taken_at", nil).Set("updated_at", q.stamp(0))
	})
}

// Settled is what became of the task that took a hypothesis.
type Settled struct {
	Done                   bool // done with what it became; else it waits again
	Experiment, Conclusion string
}

// Settle ends the hypothesis a conversation's task holds, when it holds one.
func (q *Queue) Settle(conversation string, settled Settled) (*pyjson.Object, error) {
	_, item, err := q.changed(nil, func(items []*pyjson.Object) ([]*pyjson.Object, *pyjson.Object, error) {
		for _, item := range items {
			if item.Get("state") != Taken || item.Get("conversation") != conversation {
				continue
			}
			if settled.Done {
				item.Set("state", Done).Set("experiment", orNull(settled.Experiment)).
					Set("conclusion", orNull(pytext.Head(settled.Conclusion, maxText)))
			} else {
				item.Set("state", Waiting).Set("conversation", nil)
			}
			item.Set("updated_at", q.stamp(0))
			return items, item, nil
		}
		return items, nil, nil
	})
	return item, err
}

// Next gives the hypothesis the autopilot takes next, nil when none waits.
func (q *Queue) Next(tired map[string]bool) *pyjson.Object {
	for _, item := range Ordered(q.read(), tired) {
		if item.Get("state") == Waiting {
			return item
		}
	}
	return nil
}

// Taken gives the hypotheses that tasks hold.
func (q *Queue) Taken() []*pyjson.Object {
	return slices.DeleteFunc(slices.Clone(q.read()), func(item *pyjson.Object) bool { return item.Get("state") != Taken })
}

// StaleStarts puts back the hypotheses taken whose task never started, and gives their ids.
func (q *Queue) StaleStarts() ([]string, error) {
	limit := q.stamp(startingFor)
	var stale []string
	for _, item := range q.Taken() {
		if !pyjson.Truthy(item.Get("conversation")) && item.Text("taken_at") < limit {
			stale = append(stale, item.Text("id"))
		}
	}
	for _, id := range stale {
		if err := q.PutBack(id); err != nil {
			return nil, err
		}
	}
	return stale, nil
}
