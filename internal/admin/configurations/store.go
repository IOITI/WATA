package configurations

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	folder    = "configurations"
	indexFile = "index.json"
	// What a configuration's nightly runs said, kept at most.
	historyLines = 400
)

var configurationID = regexp.MustCompile(`^[0-9a-f]{12}$`)

var written = pyjson.Style{Indent: 2}

// ErrUnknown refuses a configuration that is not there.
var ErrUnknown = refuse.NotFoundf("No such configuration")

// CheckID matches a configuration's id before any path is built from it: any other is not found.
func CheckID(configuration string) error {
	if !configurationID.MatchString(configuration) {
		return ErrUnknown
	}
	return nil
}

// Store is what the operator gave each configuration (index.json: its name, its nightly re-run and its last ask) and
// what its nightly runs said (<id>.json): written whole, one change at a time, from the routes and the nightly task
// alike.
type Store struct {
	folder  string
	writing sync.Mutex
	// The index as last read, with the time its file was written: read for every run listed. It is never changed once
	// read: whoever is given a part of it is given a copy.
	reading sync.Mutex
	cached  *pyjson.Object
	at      time.Time
}

// NewStore keeps the configurations of the backtests under root, beside their runs.
func NewStore(root string) *Store { return &Store{folder: filepath.Join(root, folder)} }

func (s *Store) indexPath() string { return filepath.Join(s.folder, indexFile) }

func (s *Store) historyPath(configuration string) string {
	return filepath.Join(s.folder, configuration+".json")
}

func (s *Store) read() *pyjson.Object {
	s.reading.Lock()
	defer s.reading.Unlock()
	info, err := os.Stat(s.indexPath())
	if err != nil {
		return &pyjson.Object{}
	}
	if s.cached != nil && s.at.Equal(info.ModTime()) {
		return s.cached
	}
	found := &pyjson.Object{}
	// A file that cannot be read gives an index of nothing, as one that is not there.
	if held, err := jsonfile.Object(s.indexPath()); err == nil {
		for key, value := range held.All() {
			if entry, is := value.(*pyjson.Object); is && configurationID.MatchString(key) {
				found.Set(key, entry)
			}
		}
	}
	s.cached, s.at = found, info.ModTime()
	return found
}

func (s *Store) write(index *pyjson.Object) error {
	if err := os.MkdirAll(s.folder, 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	if err := jsonfile.Write(s.indexPath(), index, written); err != nil {
		return err
	}
	s.reading.Lock()
	defer s.reading.Unlock()
	s.cached = nil
	return nil
}

// deep is a copy of a value of JSON that shares nothing with it.
func deep(value any) any {
	switch v := value.(type) {
	case *pyjson.Object:
		made := &pyjson.Object{}
		for key, item := range v.All() {
			made.Set(key, deep(item))
		}
		return made
	case []any:
		made := make([]any, len(v))
		for i, item := range v {
			made[i] = deep(item)
		}
		return made
	}
	return value
}

// Index is every configuration the operator gave something to, by id.
func (s *Store) Index() *pyjson.Object { return deep(s.read()).(*pyjson.Object) }

// Entry is what the operator gave one configuration, empty when nothing.
func (s *Store) Entry(configuration string) (*pyjson.Object, error) {
	if err := CheckID(configuration); err != nil {
		return nil, err
	}
	entry, _ := s.read().Get(configuration).(*pyjson.Object)
	if entry == nil {
		return &pyjson.Object{}, nil
	}
	return deep(entry).(*pyjson.Object), nil
}

// NightlyOn says whether a configuration is made again after each trading day; "" is no configuration.
func (s *Store) NightlyOn(configuration string) bool {
	entry, _ := s.read().Get(configuration).(*pyjson.Object)
	nightly, _ := entry.Get("nightly").(*pyjson.Object)
	return pyjson.Truthy(nightly.Get("on"))
}

// Update changes one configuration's entry (made when it had none) and writes it: the entry after. change must not
// change what the store holds but what it is given.
func (s *Store) Update(configuration string, change func(entry *pyjson.Object)) (*pyjson.Object, error) {
	if err := CheckID(configuration); err != nil {
		return nil, err
	}
	s.writing.Lock()
	defer s.writing.Unlock()
	index := deep(s.read()).(*pyjson.Object)
	entry, _ := index.Get(configuration).(*pyjson.Object)
	if entry == nil {
		entry = &pyjson.Object{}
		index.Set(configuration, entry)
	}
	change(entry)
	if err := s.write(index); err != nil {
		return nil, err
	}
	return deep(entry).(*pyjson.Object), nil
}

// Forget takes away the entries of configurations that have no run any more, and what their nightly runs said: how many
// were gone.
func (s *Store) Forget(configurations []string) (int, error) {
	s.writing.Lock()
	defer s.writing.Unlock()
	index := deep(s.read()).(*pyjson.Object)
	gone := 0
	for _, configuration := range configurations {
		if !index.Has(configuration) {
			continue
		}
		index.Delete(configuration)
		gone++
		if err := os.Remove(s.historyPath(configuration)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, err
		}
	}
	if gone > 0 {
		if err := s.write(index); err != nil {
			return 0, err
		}
	}
	return gone, nil
}

func (s *Store) lines(path string) (found []*pyjson.Object) {
	// A record that cannot be read holds nothing.
	held, _ := jsonfile.List(path)
	for _, one := range held {
		if line, is := one.(*pyjson.Object); is {
			found = append(found, line)
		}
	}
	return found
}

// History is what a configuration's nightly runs said, the newest first.
func (s *Store) History(configuration string) ([]*pyjson.Object, error) {
	if err := CheckID(configuration); err != nil {
		return nil, err
	}
	return append([]*pyjson.Object{}, s.lines(s.historyPath(configuration))...), nil
}

// AddHistory puts a nightly run's line first, one of the same run before it replaced.
func (s *Store) AddHistory(configuration string, line *pyjson.Object) error {
	if err := CheckID(configuration); err != nil {
		return err
	}
	s.writing.Lock()
	defer s.writing.Unlock()
	path := s.historyPath(configuration)
	lines := []*pyjson.Object{line}
	for _, old := range s.lines(path) {
		if !pyjson.Equal(old.Get("run"), line.Get("run")) {
			lines = append(lines, old)
		}
	}
	if err := os.MkdirAll(s.folder, 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	return jsonfile.Write(path, lines[:min(len(lines), historyLines)], written)
}

// Replaced is the configuration whose nightly run a run was, with its line's name and last day, once it was replaced;
// nil otherwise.
func (s *Store) Replaced(runID string) *pyjson.Object {
	// No folder, nothing replaced: the names read before an error are still looked at, and there are none.
	names, _ := os.ReadDir(s.folder)
	for _, name := range names {
		configuration := strings.TrimSuffix(name.Name(), ".json")
		if name.Name() == indexFile || !configurationID.MatchString(configuration) {
			continue
		}
		for _, line := range s.lines(s.historyPath(configuration)) {
			if run, is := line.Get("run").(string); is && run == runID {
				return pyjson.Obj("configuration", configuration, "name", line.Get("name"), "to", line.Get("to"))
			}
		}
	}
	return nil
}
