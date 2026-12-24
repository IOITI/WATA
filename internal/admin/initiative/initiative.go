// Package initiative is what starts the AI agent by itself: the daily debrief once the market is closed, the morning
// briefing before the trading start, the triage of an alert, the go-live dossier of a rule that is ready, and a
// skeptic's review of each kept conclusion.
//
// Each keeps what it did in its own file beside the conversations, so that nothing is asked twice, and none asks while
// nothing new may start (the pause, no key, the month's budget spent: a NotPossible refusal), which it tries again. A
// task started twice costs the operator money: what decides when each starts is held to Python's.
package initiative

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/teller"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// ready is how long a look waits for the agent's tools to start.
const ready = 10 * time.Second

// Ask is a conversation asked of the agent.
type Ask struct {
	Subject       *pyjson.Object // what it is about: kind, id and what names it
	Prompt, By    string
	Model, Effort any            // a text, or nil for the agent's own
	Job, Debrief  *pyjson.Object // the request's own limits and what it is; nil for none
}

// Agent is what starts itself asks of the AI agent. A conversation asked while nothing new may start is a NotPossible
// refusal; one about what is not there an Invalid or NotFound one; a conversation that is not there a NotFound one.
type Agent interface {
	Ready() bool
	Conversation(ctx context.Context, id string) (*pyjson.Object, error)
	Create(ctx context.Context, ask Ask) (string, error)
}

// Jobs is what every one of them is made of.
type Jobs struct {
	Agent    Agent
	Settings agent.Settings
	Config   string // config.json, read again at each look: the trading hours may have been edited
	Folder   string // the agent's
	Teller   *teller.Teller
	Now      func() time.Time
}

func (j Jobs) config() (*pyjson.Object, error) { return jsonfile.Object(j.Config) }

func (j Jobs) tell(note teller.Note) error {
	if j.Teller == nil {
		return nil
	}
	_, err := j.Teller.Add(note)
	return err
}

func stamp(at time.Time) string { return at.UTC().Format(pytime.Zulu) }

// keep looks every so often, once the agent's tools started, until ctx is done.
func keep(ctx context.Context, asked Agent, every time.Duration, log *slog.Logger, what string, look func(context.Context) error) {
	for {
		wait := ready
		if asked.Ready() {
			wait = every
			if err := look(ctx); err != nil && ctx.Err() == nil {
				log.Warn(fmt.Sprintf("The AI agent's %s could not catch up: %v", what, err))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// jobFile is a schedule's file: what it did, by key (a day, a rule, an experiment), the newest kept of them.
type jobFile struct {
	path, key string
	kept      int
	mu        sync.Mutex // held while it is written
}

// read gives what is kept, nothing when the file cannot be read.
func (f *jobFile) read() *pyjson.Object {
	object, err := jsonfile.Object(f.path)
	if err == nil {
		if found := object.In(f.key); found != nil {
			return found
		}
	}
	return &pyjson.Object{}
}

// newest are the entries of the last keys, in the keys' order.
func newest(entries *pyjson.Object, kept int) *pyjson.Object {
	keys := slices.Sorted(entries.Keys())
	found := &pyjson.Object{}
	for _, key := range keys[max(0, len(keys)-kept):] {
		found.Set(key, entries.Get(key))
	}
	return found
}

func writeWhole(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && !errors.Is(err, fs.ErrExist) { //nolint:gosec // as Python makes it
		return err
	}
	return jsonfile.Write(path, value, pyjson.Style{Unicode: true})
}

func (f *jobFile) write(entries *pyjson.Object) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return writeWhole(f.path, pyjson.Obj(f.key, newest(entries, f.kept)))
}

// put writes one entry, the others kept as they are.
func (f *jobFile) put(key string, entry *pyjson.Object) error {
	entries := f.read()
	entries.Set(key, entry)
	return f.write(entries)
}
