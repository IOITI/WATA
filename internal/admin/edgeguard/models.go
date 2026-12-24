// Package edgeguard is Edge Watch at work (src/admin/edge_watch_service.py): each owner's trades judged against its
// reference run, the new verdicts said, and new entries paused by the edge guard when the operator allows it.
package edgeguard

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/edgewatch"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
)

// Indented is how the files of Edge Watch, and of the forward checks, are written.
var Indented = pyjson.Style{Indent: 2}

// Models are those of reference runs: in memory, else as kept in a folder, else made and kept. Safe for concurrent use.
type Models struct {
	Folder string
	Runs   *backtests.Runs
	// LooksOnly keeps what is made in memory alone, and removes nothing.
	LooksOnly bool

	mu   sync.Mutex
	made map[string]*edgewatch.Model
}

func (m *Models) path(run string) string {
	return filepath.Join(m.Folder, run+"-v"+strconv.Itoa(edgewatch.Version)+".json")
}

// Kept is the model of a run already in memory or in its file, nil otherwise.
func (m *Models) Kept(run string) *edgewatch.Model {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.kept(run)
}

func (m *Models) kept(run string) *edgewatch.Model {
	if found := m.made[run]; found != nil {
		return found
	}
	file, err := jsonfile.Object(m.path(run))
	if err != nil || file.Get("run_id") != run {
		return nil
	}
	found, err := edgewatch.ReadModel(file)
	if err != nil {
		return nil
	}
	return found
}

// Of is the model of a reference run, nil for one whose results cannot be read.
func (m *Models) Of(run string) (*edgewatch.Model, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if found := m.made[run]; found != nil {
		return found, nil
	}
	found := m.kept(run)
	if found == nil {
		days, err := m.Runs.Days(run)
		if err != nil {
			return nil, nil //nolint:nilerr // without its results a run has no model
		}
		trades, err := m.Runs.Trades(run)
		if err != nil {
			return nil, nil //nolint:nilerr // without its results a run has no model
		}
		baseline, err := m.Runs.Baseline(run)
		if err != nil {
			return nil, nil //nolint:nilerr // without its results a run has no model
		}
		object, _ := baseline.(*pyjson.Object)
		found = edgewatch.Build(edgewatch.DayBlocks(days, trades), object, run)
		if err := m.keep(run, found); err != nil {
			return nil, err
		}
	}
	if m.made == nil {
		m.made = map[string]*edgewatch.Model{}
	}
	m.made[run] = found
	return found, nil
}

func (m *Models) keep(run string, made *edgewatch.Model) error {
	if m.LooksOnly {
		return nil
	}
	if err := os.MkdirAll(m.Folder, 0o755); err != nil {
		return err
	}
	return jsonfile.Write(m.path(run), made.Object(), Indented)
}

// Prune drops the models that no reference names any more.
func (m *Models) Prune(kept map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for run := range m.made {
		if !kept[run] {
			delete(m.made, run)
		}
	}
	if m.LooksOnly {
		return
	}
	entries, err := os.ReadDir(m.Folder)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".json")
		run, version := "", name
		if at := strings.LastIndex(name, "-v"); at >= 0 {
			run, version = name[:at], name[at+2:]
		}
		if !kept[run] || version != strconv.Itoa(edgewatch.Version) {
			_ = os.Remove(filepath.Join(m.Folder, entry.Name()))
		}
	}
}

// Parts are the parts of a model that a page is given beside its cone; nil without one.
func Parts(model *edgewatch.Model, keys ...string) any {
	if model == nil {
		return nil
	}
	whole, parts := model.Object(), &pyjson.Object{}
	for _, key := range keys {
		parts.Set(key, whole.Get(key))
	}
	return parts
}
