// Package rulechecks keeps what the console knows of whether each Pine script can become a signal rule as it is: what
// its source says, read by the checker, and what run tests found on recorded bars (packages research/rulecheck and
// research/study). Nothing of it trades.
//
// Each report is kept by what runs (rule_checks/<digest>.json of the Technical Analysis folder: the source and its
// libraries), so that a script saved, copied, taken from LuxAlgo or pinned by a rule is read once. rule_checks/luxalgo.json
// says which report is each LuxAlgo indicator's.
package rulechecks

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	luxAlgoIndex = "luxalgo.json"
	mostKept     = 2000
)

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}\n?$`)

// Store is the reports kept in a Technical Analysis folder.
type Store struct {
	// LooksOnly keeps nothing: for a console that only shows.
	LooksOnly bool

	folder string
	mu     sync.Mutex // held over writes, and the index
}

// NewStore is the reports of that folder.
func NewStore(taFolder string) *Store {
	return &Store{folder: filepath.Join(taFolder, "rule_checks")}
}

func (s *Store) path(digest string) (string, bool) {
	return filepath.Join(s.folder, digest+".json"), digestPattern.MatchString(digest)
}

// Get is the report of a digest, nil when none is kept.
func (s *Store) Get(digest string) *pyjson.Object {
	path, valid := s.path(digest)
	if !valid {
		return nil
	}
	found, err := jsonfile.Object(path)
	if err != nil {
		return nil
	}
	return found
}

func (s *Store) write(path string, value any) error {
	if err := os.MkdirAll(s.folder, 0o777); err != nil {
		return err
	}
	return jsonfile.Write(path, value, pyjson.Style{Unicode: true})
}

// Put keeps a report under its digest, and prunes the oldest beyond those kept.
func (s *Store) Put(entry *pyjson.Object) error {
	if s.LooksOnly {
		return nil
	}
	path, valid := s.path(entry.Text("digest"))
	if !valid {
		return os.ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(path, entry); err != nil {
		return err
	}
	if slug := entry.In("about").Get("luxalgo"); pyjson.Truthy(slug) {
		name, _ := slug.(string)
		index := s.index()
		index.Set(name, entry.Get("digest"))
		if err := s.write(filepath.Join(s.folder, luxAlgoIndex), index); err != nil {
			return err
		}
	}
	s.prune()
	return nil
}

func (s *Store) index() *pyjson.Object {
	found, err := jsonfile.Object(filepath.Join(s.folder, luxAlgoIndex))
	if err != nil {
		return &pyjson.Object{}
	}
	return found
}

// LuxAlgoSlugs are the LuxAlgo indicators a report was made of.
func (s *Store) LuxAlgoSlugs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(s.index().Keys())
}

// OfLuxAlgo is the newest report of a LuxAlgo indicator, whichever source it read; nil when none was made.
func (s *Store) OfLuxAlgo(slug string) *pyjson.Object {
	digest := s.digestOf(slug)
	if digest == "" {
		return nil
	}
	return s.Get(digest)
}

func (s *Store) digestOf(slug string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.index().Text(slug)
}

func (s *Store) prune() {
	entries, err := os.ReadDir(s.folder)
	if err != nil {
		return
	}
	type kept struct {
		name string
		at   int64
	}
	var reports []kept
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") || entry.Name() == luxAlgoIndex {
			continue
		}
		if found, err := entry.Info(); err == nil {
			reports = append(reports, kept{entry.Name(), found.ModTime().UnixNano()})
		}
	}
	if len(reports) <= mostKept {
		return
	}
	slices.SortStableFunc(reports, func(a, b kept) int { return cmp.Compare(a.at, b.at) })
	for _, old := range reports[:len(reports)-mostKept] {
		_ = os.Remove(filepath.Join(s.folder, old.name)) // one that stays is tried again at the next
	}
}
