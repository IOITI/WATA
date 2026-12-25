package marketdays

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"

	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const storeVersion = 1

var assetKey = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)

// Unreadable is a file of the market days that is there and cannot be read: it is left as it is. It is a refusal too, so that
// whoever has no word of their own for it (Claude's tools) still says why.
type Unreadable struct{ said string }

func (e *Unreadable) Error() string { return e.said }
func (e *Unreadable) Unwrap() error { return refuse.NotPossiblef("%s", e.said) }

// IsUnreadable says whether an error is such a file.
func IsUnreadable(err error) bool {
	_, is := errors.AsType[*Unreadable](err)
	return is
}

// Asset is an index whose sessions are kept.
type Asset struct{ Provider, Key string }

// Ref names it, provider/key.
func (a Asset) Ref() string { return providers.Ref(a.Provider, a.Key) }

// featureStore keeps what each session of an index was, a file an index.
type featureStore struct {
	folder string
	mu     sync.Mutex // one change at a time
	cache  sync.Mutex
	read_  map[string]document
}

type document struct {
	written  int64
	sessions *pyjson.Object // day → entry, not to be changed
}

func (s *featureStore) path(asset Asset) (string, error) {
	if asset.Provider != providers.Capital && asset.Provider != providers.Dukascopy || !assetKey.MatchString(asset.Key) {
		return "", refuse.NotFoundf("No index %s/%s", asset.Provider, asset.Key)
	}
	return filepath.Join(s.folder, asset.Provider+"-"+asset.Key+".json"), nil
}

// sessions are those kept of an index, by their day. What is given is not to be changed.
func (s *featureStore) sessions(asset Asset) (*pyjson.Object, error) {
	path, err := s.path(asset)
	if err != nil {
		return nil, err
	}
	seen, err := os.Stat(path)
	if err != nil {
		return &pyjson.Object{}, nil //nolint:nilerr // no file, no session, as Python
	}
	written := seen.ModTime().UnixNano()
	s.cache.Lock()
	known, there := s.read_[path]
	s.cache.Unlock()
	if there && known.written == written {
		return known.sessions, nil
	}
	unreadable := func(why string) error { return &Unreadable{fmt.Sprintf("%s cannot be read (%s)", path, why)} }
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, unreadable(pytext.OSError(err))
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, unreadable(err.Error())
	}
	object, _ := value.(*pyjson.Object)
	sessions, is := object.Get("sessions").(*pyjson.Object)
	if !is {
		return nil, unreadable("not a file of sessions")
	}
	s.cache.Lock()
	defer s.cache.Unlock()
	if s.read_ == nil {
		s.read_ = map[string]document{}
	}
	s.read_[path] = document{written, sessions}
	return sessions, nil
}

// token changes when the file of an index does.
func (s *featureStore) token(asset Asset) int64 {
	path, err := s.path(asset)
	if err != nil {
		return 0
	}
	seen, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return seen.ModTime().UnixNano()
}

// change keeps the entries given and forgets the days whose entry is nil.
func (s *featureStore) change(asset Asset, entries map[string]*pyjson.Object) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept, err := s.sessions(asset)
	if err != nil {
		return err
	}
	sessions := map[string]any{}
	maps.Insert(sessions, kept.All())
	changed := false
	for day, entry := range entries {
		before, there := sessions[day]
		if entry == nil {
			changed = changed || there
			delete(sessions, day)
		} else {
			changed = changed || !there || !pyjson.Equal(before, entry)
			sessions[day] = entry
		}
	}
	if !changed {
		return nil
	}
	if err := os.MkdirAll(s.folder, 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	path, err := s.path(asset)
	if err != nil {
		return err
	}
	sorted := &pyjson.Object{}
	for _, day := range slices.Sorted(maps.Keys(sessions)) {
		sorted.Set(day, sessions[day])
	}
	return jsonfile.Write(path, pyjson.Obj("version", storeVersion, "asset", asset.Ref(), "sessions", sorted),
		pyjson.Style{Indent: 2})
}

// exists says whether there is something at a path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
