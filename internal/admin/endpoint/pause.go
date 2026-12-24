package endpoint

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Pause is the operator's switch of the endpoint, from the System page, kept in a file of the console's own so that a
// restart keeps it.
type Pause struct {
	path string

	mu    sync.Mutex
	state *pyjson.Object // paused, changed_at
}

const moment = "2006-01-02T15:04:05Z"

// OpenPause reads the switch. A file that cannot be read keeps the endpoint paused: the safe side.
func OpenPause(path string, log *slog.Logger) *Pause {
	return &Pause{path: path, state: readPause(path, log)}
}

func readPause(path string, log *slog.Logger) *pyjson.Object {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return pyjson.Obj("paused", false, "changed_at", nil)
	}
	var found any
	if err == nil {
		found, err = pyjson.Unmarshal(content)
	}
	if err != nil {
		log.Error("The MCP endpoint's switch (" + path + ") cannot be read, it is taken as paused: " + pytext.OSError(err))
		return pyjson.Obj("paused", true, "changed_at", nil)
	}
	object, _ := found.(*pyjson.Object)
	if object == nil {
		object = pyjson.Obj()
	}
	paused, is := object.Get("paused").(bool)
	return pyjson.Obj("paused", paused || !is, "changed_at", object.Get("changed_at"))
}

// Paused says whether the operator switched the endpoint off.
func (p *Pause) Paused() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	paused, _ := p.state.Get("paused").(bool)
	return paused
}

// State is the switch and when it was last turned.
func (p *Pause) State() *pyjson.Object {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state.Clone()
}

// Set turns it.
func (p *Pause) Set(paused bool, now time.Time) (*pyjson.Object, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := pyjson.Obj("paused", paused, "changed_at", now.UTC().Format(moment))
	if err := os.MkdirAll(filepath.Dir(p.path), 0o777); err != nil {
		return nil, err
	}
	partial := p.path + ".part"
	if err := os.WriteFile(partial, pyjson.MustMarshal(state, pyjson.Style{}), 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(partial, p.path); err != nil {
		return nil, err
	}
	p.state = state
	return state.Clone(), nil
}
