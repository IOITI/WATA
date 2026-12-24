// Package teller says on Telegram what the AI agent wrote once it is written, so that the operator does not have to wait
// for it: a request asked with "tell me on Telegram", a research task's end, the daily debrief, the morning briefing,
// an alert's triage, a rule's go-live dossier, a routine's task, a day the US market is closed, and each question a
// research task asks.
//
// What is still to tell is kept in tell.json beside the agent's conversations, so that an admin restarted meanwhile
// tells it all the same. Nothing is told twice; a note is dropped with its conversation, or once older than a week.
package teller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	file = "tell.json"
	// Tick is how often what ended is looked at.
	Tick     = 20 * time.Second
	keptFor  = 7 * 24 * time.Hour
	keptAsks = 200 // the questions told, the newest kept: a question is told once
)

// The kinds of a note: what is told.
const (
	Answer   = "answer"   // the answer to one request
	Task     = "task"     // a research task's end
	Debrief  = "debrief"  // the daily debrief of a day
	Briefing = "briefing" // the morning briefing of a day
	Triage   = "triage"   // an alert's triage
	Line     = "line"     // a line that needs no conversation
	Dossier  = "dossier"  // a signal rule's go-live dossier
	Routine  = "routine"  // a routine's research task, at its end
)

var kinds = []string{Answer, Task, Debrief, Briefing, Triage, Line, Dossier, Routine}

// Agent is what the teller reads of the AI agent. A conversation that is not there is a NotFound refusal.
type Agent interface {
	Conversation(ctx context.Context, id string) (*pyjson.Object, error)
	// WaitingQuestions gives each question a research task asks the operator: conversation, asked_at, title, question,
	// choices.
	WaitingQuestions(ctx context.Context) ([]*pyjson.Object, error)
}

// Teller tells.
type Teller struct {
	agent  Agent
	path   string
	notify func(ctx context.Context, message string) error
	now    func() time.Time
	redact func(string) string
	log    *slog.Logger // under src.admin.agent_telegram
	id     func() string
	keep   int        // the questions told that are kept
	mu     sync.Mutex // the notes are added from the routes and the schedules, and read by the tick
}

// New is the teller of the agent's folder. agent may be set later with Read, the agent being made after what it tells.
func New(agentPath string, notify func(context.Context, string) error, now func() time.Time,
	redact func(string) string, log *slog.Logger) *Teller {
	return &Teller{path: filepath.Join(agentPath, file), notify: notify, now: now, redact: redact, log: log, keep: keptAsks,
		id: func() string {
			drawn := make([]byte, 4)
			_, _ = rand.Read(drawn) // never fails
			return hex.EncodeToString(drawn)
		}}
}

// Read sets the agent whose conversations are told; before Keep or TellDue.
func (t *Teller) Read(agent Agent) { t.agent = agent }

func (t *Teller) list(key string) []any {
	object, err := jsonfile.Object(t.path)
	if err == nil {
		if found := object.List(key); found != nil {
			return found
		}
	}
	return []any{}
}

func (t *Teller) write(notes, questions []any) error {
	if err := os.MkdirAll(filepath.Dir(t.path), 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	return jsonfile.Write(t.path, pyjson.Obj("notes", notes, "questions", questions), pyjson.Style{Unicode: true})
}

// Note is something to tell once it ends. Conversation is "" for a Line, whose words are Text; Request is nil for a
// task.
type Note struct {
	Conversation, Kind string
	Request            *int
	Label, Text        string
}

// Add keeps a note: said at a next look once its request or task ended, a line at the next one.
func (t *Teller) Add(note Note) (*pyjson.Object, error) {
	if !slices.Contains(kinds, note.Kind) || (note.Kind == Line) != (note.Conversation == "") {
		return nil, fmt.Errorf("No kind of note %s for %s", pytext.Repr(note.Kind), pytext.ReprOf(pyjson.TextOrNull(note.Conversation))) //nolint:staticcheck // Python's words
	}
	conversation, request := pyjson.TextOrNull(note.Conversation), pyjson.OrNull(note.Request)
	kept := pyjson.Obj("id", t.id(), "conversation", conversation, "kind", note.Kind, "request", request,
		"label", pyjson.TextOrNull(note.Label), "at", t.now().UTC().Format(pytime.Zulu))
	if note.Kind == Line {
		kept.Set("text", note.Text)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	notes := []any{}
	for _, found := range t.list("notes") {
		object, _ := found.(*pyjson.Object)
		if note.Kind != Line && object.Get("conversation") == conversation && object.Get("kind") == note.Kind &&
			pyjson.Equal(object.Get("request"), request) {
			continue
		}
		notes = append(notes, found)
	}
	return kept, t.write(append(notes, kept), t.list("questions"))
}

// Notes gives what is still to tell.
func (t *Teller) Notes() []*pyjson.Object {
	t.mu.Lock()
	defer t.mu.Unlock()
	var notes []*pyjson.Object
	for _, found := range t.list("notes") {
		if object, is := found.(*pyjson.Object); is {
			notes = append(notes, object)
		}
	}
	return notes
}

// settle removes the notes told, or gone stale; those added meanwhile are kept.
func (t *Teller) settle(told []any) error {
	if len(told) == 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	left := []any{}
	for _, found := range t.list("notes") {
		object, _ := found.(*pyjson.Object)
		id := object.Get("id")
		if !slices.ContainsFunc(told, func(one any) bool { return pyjson.Equal(one, id) }) {
			left = append(left, found)
		}
	}
	return t.write(left, t.list("questions"))
}

func (t *Teller) questionTold(key string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	told := append(t.list("questions"), key)
	return t.write(t.list("notes"), told[max(0, len(told)-t.keep):])
}

// tellQuestions says each question a research task asks the operator, once.
func (t *Teller) tellQuestions(ctx context.Context) ([]string, error) {
	told := t.list("questions")
	waiting, err := t.agent.WaitingQuestions(ctx)
	if err != nil {
		return nil, err
	}
	var sent []string
	for _, question := range waiting {
		conversation := pytext.Str(question.Get("conversation"))
		key := conversation + "@" + pytext.Str(question.Get("asked_at"))
		if slices.Contains(told, any(key)) {
			continue
		}
		title := pytext.Str(question.Get("title"))
		message := "\u2753 WATA's research task \u201c" + title + "\u201d asks:\n\n" + pytext.Str(question.Get("question"))
		var choices []string
		for _, choice := range question.List("choices") {
			choices = append(choices, pytext.Str(choice))
		}
		if len(choices) > 0 {
			message += "\n\nChoices: " + strings.Join(choices, " / ")
		}
		message = t.redact(message + "\n\nThe task waits for your answer, in " + ended("AI agent \u203a "+title))
		if err := t.notify(ctx, message); err != nil {
			if ctx.Err() != nil {
				return sent, ctx.Err() // stopped: it is said at the next start
			}
			t.log.Warn(fmt.Sprintf("The question of %s could not be said on Telegram: %v", conversation, err))
			continue
		}
		if err := t.questionTold(key); err != nil {
			return sent, err
		}
		sent = append(sent, message)
	}
	return sent, nil
}

func (t *Teller) tellNotes(ctx context.Context) ([]string, error) {
	notes := t.Notes()
	oldest := t.now().Add(-keptFor).UTC().Format(pytime.Zulu)
	var settled []any
	var sent []string
	for _, note := range notes {
		if note.Text("at") < oldest {
			t.log.Info(fmt.Sprintf("The AI agent's note on %s was never told: dropped", pytext.Str(note.Get("conversation"))))
			settled = append(settled, note.Get("id"))
			continue
		}
		var conversation *pyjson.Object
		if note.Get("kind") != Line {
			found, err := t.agent.Conversation(ctx, note.Text("conversation"))
			if refuse.Is(err, refuse.NotFound) {
				settled = append(settled, note.Get("id"))
				continue
			}
			if err != nil {
				if ctx.Err() != nil {
					break // stopped: it is said at the next start
				}
				// The others are told all the same, where Python tells none.
				t.log.Warn(fmt.Sprintf("The AI agent's note on %s could not be read: %v", pytext.Str(note.Get("conversation")), err))
				continue
			}
			conversation = found
		}
		said, ready := message(note, conversation)
		if !ready {
			continue
		}
		said = t.redact(said)
		if err := t.notify(ctx, said); err != nil {
			if ctx.Err() != nil {
				break // stopped: it is said at the next start
			}
			t.log.Warn(fmt.Sprintf("The AI agent's note on %s could not be said on Telegram: %v",
				pytext.Str(note.Get("conversation")), err))
			continue
		}
		settled = append(settled, note.Get("id"))
		sent = append(sent, said)
	}
	return sent, t.settle(settled)
}

// TellDue tells each question asked and each note whose request or task ended, once; it gives what was sent.
func (t *Teller) TellDue(ctx context.Context) ([]string, error) {
	sent, err := t.tellQuestions(ctx)
	if err != nil {
		return sent, err
	}
	notes, err := t.tellNotes(ctx)
	return append(sent, notes...), err
}

// Keep tells what ends, until ctx is done.
func (t *Teller) Keep(ctx context.Context) {
	for {
		if _, err := t.TellDue(ctx); err != nil && ctx.Err() == nil {
			t.log.Warn(fmt.Sprintf("The AI agent's Telegram notes could not be looked at: %v", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(Tick):
		}
	}
}
