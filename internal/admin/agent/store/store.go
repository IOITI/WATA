// Package store is the AI agent's files, under admin.persistant.agent_path:
//
//	conversations/<id>/meta.json        what the pages list of it, written whole
//	conversations/<id>/messages.jsonl   the Claude API transcript, only ever appended to
//	conversations/<id>/activity.jsonl   each step with its moments and outcome, only ever appended to
//	conversations/<id>/claude.jsonl     what Claude did on a research task from outside WATA
//	conversations/<id>/proposals.json   what it proposed and what became of it, written whole
//	conversations/<id>/files/<file id>  a file the operator attached, sent with each of its requests
//	artefacts.jsonl                     what conversations made: runs, scripts, experiments, proposals
//	spend.jsonl                         what each answer of the API cost: the month's total
//	pause.json                          the operator's pause of new requests
//
// The transcript is never rewritten: the Claude API keeps a thinking block valid only while everything before it is
// sent again as it was, and its cache is a prefix too. Ids are matched against their pattern before any path is built.
// A line cut short by a stop is skipped when read back.
package store

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

// The journals of a conversation.
const (
	Messages = "messages"
	Activity = "activity"
	Claude   = "claude"
)

// Draft is what a conversation keeps besides its journals: the unsaved draft of a script it reviews.
const Draft = "draft.pine"

var (
	// ErrUnknown is what an error wraps when there is no such conversation: never made, removed, or a malformed id.
	// Such an error is also a refusal of the kind refuse.NotFound.
	ErrUnknown = errors.New("no such conversation")

	// The patterns end as Python's "$" does: before a last line break too.
	conversationID = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{6}\n?$`)
	fileID         = regexp.MustCompile(`^f[0-9a-f]{10}\n?$`)
	proposalID     = regexp.MustCompile(`^p[0-9a-f]{8}\n?$`)

	line  = pyjson.Style{Compact: true, Unicode: true}
	whole = pyjson.Style{Indent: 1, Unicode: true}
)

// IsConversationID, IsFileID and IsProposalID say whether a text has the form of such an id.
func IsConversationID(id string) bool { return conversationID.MatchString(id) }
func IsFileID(id string) bool         { return fileID.MatchString(id) }
func IsProposalID(id string) bool     { return proposalID.MatchString(id) }

// Stamp is a moment, in seconds since 1970, as the files write it: 2026-12-24T09:30:00Z.
func Stamp(seconds float64) string { return at(seconds).Format("2006-01-02T15:04:05Z") }

// MonthOf is the month of a moment, YYYY-MM in UTC: what Spent is asked.
func MonthOf(seconds float64) string { return at(seconds).Format("2006-01") }

func at(seconds float64) time.Time { return time.UnixMicro(int64(pynum.RoundInt(seconds * 1e6))).UTC() }

// NewID names a conversation made now.
func NewID(now float64) string {
	var random [3]byte
	_, _ = rand.Read(random[:]) // never fails
	return at(now).Format("20060102-150405") + "-" + hex.EncodeToString(random[:])
}

// Store is the folder of the agent's files. One Store writes them: the service's, the loop's and the routes'.
type Store struct {
	root string
	log  *slog.Logger
	lock sync.Mutex // held around every write, and a read that is written back
}

// New is the store of a folder, which says on log the lines it cannot read.
func New(root string, log *slog.Logger) *Store { return &Store{root: root, log: log} }

// Root is the folder.
func (s *Store) Root() string { return s.root }

func unknown(id string) error {
	return &refuse.Error{Kind: refuse.NotFound, Said: "No conversation " + pytext.Repr(id), Cause: ErrUnknown}
}

func (s *Store) folder(id string) (string, error) {
	if !IsConversationID(id) {
		return "", unknown(id)
	}
	return filepath.Join(s.root, "conversations", id), nil
}

func (s *Store) existing(id string) (string, error) {
	folder, err := s.folder(id)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(filepath.Join(folder, "meta.json")); err != nil || !info.Mode().IsRegular() {
		return "", unknown(id)
	}
	return folder, nil
}

// Create makes a conversation of its meta, which names it ("id").
func (s *Store) Create(meta *pyjson.Object) error {
	folder, err := s.folder(meta.Text("id"))
	if err != nil {
		return err
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	if err := os.MkdirAll(filepath.Dir(folder), 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	if err := os.Mkdir(folder, 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	return jsonfile.Write(filepath.Join(folder, "meta.json"), meta, whole)
}

// Meta is what is listed of a conversation.
func (s *Store) Meta(id string) (*pyjson.Object, error) {
	folder, err := s.existing(id)
	if err != nil {
		return nil, err
	}
	meta, err := jsonfile.Object(filepath.Join(folder, "meta.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, unknown(id)
	}
	return meta, err
}

// UpdateMeta writes the meta with these changes made to it, and gives it.
func (s *Store) UpdateMeta(id string, changes *pyjson.Object) (*pyjson.Object, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	meta, err := s.Meta(id)
	if err != nil {
		return nil, err
	}
	for key, value := range changes.All() {
		meta.Set(key, value)
	}
	folder, err := s.existing(id)
	if err != nil {
		return nil, err
	}
	return meta, jsonfile.Write(filepath.Join(folder, "meta.json"), meta, whole)
}

// IDs are the conversations' ids, in order.
func (s *Store) IDs() []string {
	entries, err := os.ReadDir(filepath.Join(s.root, "conversations"))
	if err != nil {
		return nil //nolint:nilerr // a folder that cannot be read holds none, as Python has it
	}
	var ids []string
	for _, entry := range entries { // sorted by name
		if IsConversationID(entry.Name()) {
			ids = append(ids, entry.Name())
		}
	}
	return ids
}

// Metas is every conversation, the last changed first.
func (s *Store) Metas() ([]*pyjson.Object, error) {
	var metas []*pyjson.Object
	for _, id := range s.IDs() {
		meta, err := s.Meta(id)
		if errors.Is(err, ErrUnknown) {
			continue
		}
		if err != nil {
			return nil, err
		}
		metas = append(metas, meta)
	}
	slices.SortStableFunc(metas, func(a, b *pyjson.Object) int {
		return strings.Compare(b.Text("updated_at"), a.Text("updated_at"))
	})
	return metas, nil
}

func (s *Store) journal(id, journal string) (string, error) {
	if journal != Messages && journal != Activity && journal != Claude {
		return "", fmt.Errorf("No journal %s", pytext.Repr(journal))
	}
	folder, err := s.existing(id)
	if err != nil {
		return "", err
	}
	return filepath.Join(folder, journal+".jsonl"), nil
}

// Append adds a line to a journal of a conversation.
func (s *Store) Append(id, journal string, value *pyjson.Object) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	path, err := s.journal(id, journal)
	if err != nil {
		return err
	}
	return jsonfile.Append(path, value, line)
}

// Read gives the lines of a journal, in order; those a stop left cut are skipped, and said.
func (s *Store) Read(id, journal string) ([]*pyjson.Object, error) {
	path, err := s.journal(id, journal)
	if err != nil {
		return nil, err
	}
	return s.lines(path)
}

// lines reads a record. A line ends at "\n" alone: the separators a text may hold (U+2028, U+0085...) are written as
// they are, and a line cut at one would be read as two that are not whole.
func (s *Store) lines(path string) ([]*pyjson.Object, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Python reads the file as UTF-8 before it looks at a line: a stop in the middle of a character fails them all.
	if !utf8.Valid(content) {
		return nil, fmt.Errorf("%s is not UTF-8", path)
	}
	var values []*pyjson.Object
	number := 0
	for text := range bytes.SplitSeq(content, []byte("\n")) {
		number++
		if pytext.Strip(string(text)) == "" {
			continue
		}
		value, err := pyjson.Unmarshal(text)
		if err != nil {
			// A line the admin was stopped in the middle of: what follows it was written after a restart.
			s.log.Warn(fmt.Sprintf("%s: line %d is not whole, skipped", path, number))
			continue
		}
		if object, is := value.(*pyjson.Object); is {
			values = append(values, object)
		}
	}
	return values, nil
}

// Proposals is what a conversation proposed, by id; empty for one that proposed nothing.
func (s *Store) Proposals(id string) (*pyjson.Object, error) {
	folder, err := s.existing(id)
	if err != nil {
		return nil, err
	}
	proposals, err := jsonfile.Object(filepath.Join(folder, "proposals.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return &pyjson.Object{}, nil
	}
	return proposals, err
}

// WriteProposals writes them whole.
func (s *Store) WriteProposals(id string, proposals *pyjson.Object) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	folder, err := s.existing(id)
	if err != nil {
		return err
	}
	return jsonfile.Write(filepath.Join(folder, "proposals.json"), proposals, whole)
}

func (s *Store) file(id, name string) (string, error) {
	if name != Draft {
		return "", fmt.Errorf("No file %s", pytext.Repr(name))
	}
	folder, err := s.existing(id)
	if err != nil {
		return "", err
	}
	return filepath.Join(folder, name), nil
}

// WriteFile writes the draft of a conversation (Draft).
func (s *Store) WriteFile(id, name, text string) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	path, err := s.file(id, name)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o644) //nolint:gosec // read by the services beside
}

// ReadFile reads it; there is false when the conversation has none.
func (s *Store) ReadFile(id, name string) (text string, there bool, err error) {
	path, err := s.file(id, name)
	if err != nil {
		return "", false, err
	}
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	return string(content), err == nil, err
}

// WriteAttachment keeps a file attached to a conversation: sent with each of its requests, removed with it.
func (s *Store) WriteAttachment(id, file string, data []byte) error {
	if !IsFileID(file) {
		return fmt.Errorf("No file %s", pytext.Repr(file))
	}
	folder, err := s.existing(id)
	if err != nil {
		return err
	}
	folder = filepath.Join(folder, "files")
	s.lock.Lock()
	defer s.lock.Unlock()
	if err := os.MkdirAll(folder, 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	partial := filepath.Join(folder, file+".part")
	if err := os.WriteFile(partial, data, 0o644); err != nil { //nolint:gosec // read by the services beside
		return err
	}
	return os.Rename(partial, filepath.Join(folder, file))
}

// ReadAttachment reads it; there is false once it is gone, or for what is no file's id.
func (s *Store) ReadAttachment(id, file string) (data []byte, there bool, err error) {
	if !IsFileID(file) {
		return nil, false, nil
	}
	folder, err := s.existing(id)
	if err != nil {
		return nil, false, err
	}
	data, err = os.ReadFile(filepath.Join(folder, "files", file))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	return data, err == nil, err
}

// Remove removes a conversation.
func (s *Store) Remove(id string) error {
	folder, err := s.existing(id)
	if err != nil {
		return err
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	return os.RemoveAll(folder)
}

func (s *Store) across(name string, value *pyjson.Object) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	return jsonfile.Append(filepath.Join(s.root, name), value, line)
}

// AddArtefact notes something a conversation made.
func (s *Store) AddArtefact(value *pyjson.Object) error { return s.across("artefacts.jsonl", value) }

// Artefacts is every one of them, in the order they were made.
func (s *Store) Artefacts() ([]*pyjson.Object, error) {
	return s.lines(filepath.Join(s.root, "artefacts.jsonl"))
}

// AddSpend notes what an answer cost.
func (s *Store) AddSpend(value *pyjson.Object) error { return s.across("spend.jsonl", value) }

// Spent is what the answers of a month (YYYY-MM, UTC) cost, as estimated when they came.
func (s *Store) Spent(month string) (float64, error) {
	costs, err := s.costs(month)
	return pynum.Sum(costs), err
}

// SpentSaid is it as the pages say it: Python's sum of no cost is a whole 0.
func (s *Store) SpentSaid(month string) (any, error) {
	costs, err := s.costs(month)
	if err != nil || len(costs) == 0 {
		return 0, err
	}
	return pynum.Round(pynum.Sum(costs), 4), nil
}

func (s *Store) costs(month string) ([]float64, error) {
	lines, err := s.lines(filepath.Join(s.root, "spend.jsonl"))
	if err != nil {
		return nil, err
	}
	var costs []float64
	for _, spend := range lines {
		if said, is := spend.Get("at").(string); !is || !strings.HasPrefix(said, month) {
			continue
		}
		cost, _ := pyjson.Number(spend.Get("usd"))
		costs = append(costs, cost)
	}
	return costs, nil
}

// Pause is the operator's pause of new requests, since when and from where; nil when there is none.
func (s *Store) Pause() (*pyjson.Object, error) {
	pause, err := jsonfile.Object(filepath.Join(s.root, "pause.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return pause, err
}

// SetPause pauses new requests, or lets them again, and gives the pause as it stands. by is who asked, a text or nil.
func (s *Store) SetPause(paused bool, by any, now float64) (*pyjson.Object, error) {
	path := filepath.Join(s.root, "pause.json")
	s.lock.Lock()
	defer s.lock.Unlock()
	if !paused {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		return nil, nil
	}
	if err := os.MkdirAll(s.root, 0o755); err != nil { //nolint:gosec // as Python makes it
		return nil, err
	}
	pause := pyjson.Obj("since", Stamp(now), "by", by)
	return pause, jsonfile.Write(path, pause, whole)
}

// Prune removes the conversations left unchanged for keepDays, with their lines of spending and artefacts, and says
// which. One queued, running or waiting is kept.
func (s *Store) Prune(now float64, keepDays int) ([]string, error) {
	limit := Stamp(now - float64(keepDays*86400))
	metas, err := s.Metas()
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, meta := range metas {
		status := meta.Text("status")
		if meta.Text("updated_at") < limit && status != "queued" && status != "running" && status != "waiting" {
			if err := s.Remove(meta.Text("id")); err != nil {
				return removed, err
			}
			removed = append(removed, meta.Text("id"))
		}
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	for _, name := range []string{"artefacts.jsonl", "spend.jsonl"} {
		path := filepath.Join(s.root, name)
		lines, err := s.lines(path)
		if err != nil {
			return removed, err
		}
		var kept []byte
		count := 0
		for _, one := range lines {
			if one.Text("at") < limit {
				continue
			}
			if kept, err = pyjson.Append(kept, one, line); err != nil {
				return removed, err
			}
			kept = append(kept, '\n')
			count++
		}
		if count == len(lines) {
			continue
		}
		if err := os.WriteFile(path+".part", kept, 0o644); err != nil { //nolint:gosec // read by the services beside
			return removed, err
		}
		if err := os.Rename(path+".part", path); err != nil {
			return removed, err
		}
	}
	return removed, nil
}
