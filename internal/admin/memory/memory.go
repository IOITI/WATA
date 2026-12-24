// Package memory is what the AI agent remembers between its conversations: entries, each one thing worth knowing in a
// later one. The agent saves and forgets them, the operator does the same from the Memory page, and Claude, outside WATA,
// reads them and keeps entries of its own through the MCP endpoint: it creates and changes, never forgets, locks or
// renames.
//
// Its files, under admin.persistant.agent_path:
//
//	memory/entries.json   every entry and the number of the last change (seq), written whole
//	memory/journal.jsonl  each change, with the entry before and after it: only ever appended to
//	memory/pause.json     the operator's pause of the agent's changes
//
// A name never builds a path. What an entry says goes to Anthropic with every conversation, so text that looks like a
// secret is refused, whoever wrote it. Neither the agent nor Claude changes a locked entry, nor any while its changes are
// paused: both are the operator's, who may change anything. Every change is kept in the journal with the entry as it was,
// so that any version comes back.
//
// An entry is the object its file holds, in its order: what a Store gives is the caller's own.
package memory

import (
	"bytes"
	"cmp"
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

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const folder = "memory"

var named = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,59}\n?$`)

// The bounds of the memory, as its page says them.
const (
	MaxEntries     = 200
	MaxDescription = 200
	MaxBody        = 4000
	mostNewDays    = 10_000
	historyLines   = 500 // the lines of the journal a page reads at once, the newest
	readerChars    = 80
)

// Kinds are what an entry may be. A preference: what the operator wants or refuses. A lesson: how WATA, its data and its
// tools behave. A finding: what a study concluded, with what it rests on. A reference: where something worth going back
// to is.
func Kinds() []string { return []string{"preference", "lesson", "finding", "reference"} }

// Who changes the memory.
const (
	ByOperator = "operator"
	ByAgent    = "agent"
	ByClaude   = "claude"
)

// What a change is, as the journal says it.
const (
	Created   = "created"
	Changed   = "changed"
	Renamed   = "renamed"
	Forgotten = "forgotten"
	Restored  = "restored"
	Locked    = "locked"
	Unlocked  = "unlocked"
	Paused    = "paused"
	Resumed   = "resumed"
)

// A version of an entry: what the journal keeps before and after a change, and what is brought back.
var versioned = []string{"kind", "description", "body", "locked", "review"}

// How a finding held when it was last checked on days after it was concluded.
var reviews = []string{"holds", "weakening", "doubtful", "too_few_days"}

// Author is who changes the memory: the operator, from an address; the agent, in one of its conversations; or Claude,
// outside WATA, through the MCP endpoint.
type Author struct {
	who          string
	address      any
	conversation any
	request      any
	via          string
}

// Operator is the operator, from an address.
func Operator(address string) Author { return Author{who: ByOperator, address: orNull(address)} }

// Agent is the agent in one of its conversations, at one of its requests when it is known.
func Agent(conversation string, request *int) Author {
	return Author{who: ByAgent, conversation: orNull(conversation), request: pyjson.OrNull(request)}
}

// Claude is Claude outside WATA, by the name of the token it called with.
func Claude(via string) Author {
	return Author{who: ByClaude, via: pytext.Head(cmp.Or(via, ByClaude), readerChars)}
}

func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func (a Author) said(line *pyjson.Object) {
	line.Set("by", a.who).Set("address", a.address).Set("conversation", a.conversation).Set("request", a.request)
	if a.via != "" {
		line.Set("via", a.via)
	}
}

// signed is the entry with the token its author called with when Claude wrote it, without one otherwise.
func (a Author) signed(entry *pyjson.Object, prefix string) {
	if a.via != "" {
		entry.Set(prefix+"_via", a.via)
	} else {
		entry.Delete(prefix + "_via")
	}
}

// Change is what a save asks. What the caller was sent is taken as it came, and refused in a sentence when it is not one.
type Change struct {
	Kind, Description, Body any
	Revision                any // the one its author read; nil for a new entry
	Locked                  *bool
	NewName                 *string
	Create                  bool // a new name only, as the page's form asks
	// SetReview gives a finding's review (Review, nil to take it off): left as it is otherwise.
	SetReview bool
	Review    any
}

// Store is the memory beside the agent's conversations. One instance serves the agent, the endpoint and the routes.
type Store struct {
	root   string
	now    func() time.Time
	redact func(string) string
	log    *slog.Logger
	mu     sync.Mutex // held by every change
}

// New is the memory of the agent's folder. redact takes the secrets out of a text; log is under
// src.admin.agent_memory.
func New(agentPath string, now func() time.Time, redact func(string) string, log *slog.Logger) *Store {
	return &Store{root: filepath.Join(agentPath, folder), now: now, redact: redact, log: log}
}

func (s *Store) path(name string) string { return filepath.Join(s.root, name) }

func (s *Store) stamp(before time.Duration) string {
	return s.now().Add(-before).UTC().Format(pytime.Zulu)
}

// read gives the value of one of its files, nil when there is none.
func (s *Store) read(name string) (any, error) {
	value, err := jsonfile.Read(s.path(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return value, err
}

func (s *Store) write(name string, value any) error {
	return jsonfile.Write(s.path(name), value, pyjson.Style{Indent: 1, Unicode: true})
}

type state struct {
	seq     int64
	entries *pyjson.Object
}

func (s *Store) state() (state, error) {
	value, err := s.read("entries.json")
	if err != nil {
		return state{}, err
	}
	object, _ := value.(*pyjson.Object)
	if object == nil {
		return state{entries: &pyjson.Object{}}, nil
	}
	found := state{entries: object.In("entries")}
	if number, is := pyjson.Real(object.Get("seq")); is {
		found.seq = int64(number)
	}
	if found.entries == nil {
		found.entries = &pyjson.Object{}
	}
	return found, nil
}

func kindOrder(kind any) int {
	text, is := kind.(string)
	if at := slices.Index(Kinds(), text); is && at >= 0 {
		return at
	}
	return len(Kinds())
}

// Entries gives every entry, whole: by kind, in the order of Kinds, then by name. kind "" for every one.
func (s *Store) Entries(kind string) ([]*pyjson.Object, error) {
	state, err := s.state()
	if err != nil {
		return nil, err
	}
	found := []*pyjson.Object{}
	for _, value := range state.entries.All() {
		if entry, is := value.(*pyjson.Object); is && (kind == "" || entry.Get("kind") == kind) {
			found = append(found, entry)
		}
	}
	slices.SortStableFunc(found, func(a, b *pyjson.Object) int {
		return cmp.Or(cmp.Compare(kindOrder(a.Get("kind")), kindOrder(b.Get("kind"))),
			strings.Compare(a.Text("name"), b.Text("name")))
	})
	return found, nil
}

func unknown(name any) error { return refuse.NotFoundf("%s", "No memory entry "+pytext.ReprOf(name)) }

func existing(name string) error {
	if !named.MatchString(name) {
		return unknown(name)
	}
	return nil
}

// Entry gives one entry; a NotFound refusal when none has that name.
func (s *Store) Entry(name string) (*pyjson.Object, error) {
	if err := existing(name); err != nil {
		return nil, err
	}
	state, err := s.state()
	if err != nil {
		return nil, err
	}
	found := state.entries.In(name)
	if found == nil {
		return nil, unknown(name)
	}
	return found, nil
}

// Seq is the number of the last change: a conversation is told what changed after the one it last saw.
func (s *Store) Seq() (int64, error) {
	state, err := s.state()
	return state.seq, err
}

// Pause is the operator's pause of the agent's and Claude's changes: since when and from where, or nil.
func (s *Store) Pause() (any, error) { return s.read("pause.json") }

func (s *Store) journal() ([]*pyjson.Object, error) {
	content, err := os.ReadFile(s.path("journal.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var lines []*pyjson.Object
	number := 0
	for text := range bytes.SplitSeq(content, []byte("\n")) {
		number++
		if pytext.Strip(string(text)) == "" {
			continue
		}
		value, err := pyjson.Unmarshal(text)
		line, is := value.(*pyjson.Object)
		if err != nil || !is {
			// A line the admin was stopped in the middle of.
			s.log.Warn(fmt.Sprintf("The AI agent's memory journal: line %d is not whole, skipped", number))
			continue
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// History gives the changes, newest first, 500 at most; only those of the entry name (under it, or renamed from it) when
// one is given.
func (s *Store) History(name *string) ([]*pyjson.Object, error) {
	lines, err := s.journal()
	if err != nil {
		return nil, err
	}
	found := []*pyjson.Object{}
	for _, line := range slices.Backward(lines) {
		if len(found) == historyLines {
			break
		}
		if name == nil || line.Get("name") == *name || line.Get("from") == *name {
			found = append(found, line)
		}
	}
	return found, nil
}

// ChangesSince gives what changed after seq, but what the agent changed itself in conversation.
func (s *Store) ChangesSince(seq int64, conversation string) ([]*pyjson.Object, error) {
	lines, err := s.journal()
	if err != nil {
		return nil, err
	}
	found := []*pyjson.Object{}
	for _, line := range lines {
		number, _ := pyjson.Real(line.Get("seq"))
		own := line.Get("by") == ByAgent && conversation != "" && line.Get("conversation") == conversation
		if number > float64(seq) && !own {
			found = append(found, line)
		}
	}
	return found, nil
}

// Export gives every entry and the pause, as the page downloads them.
func (s *Store) Export() (*pyjson.Object, error) {
	at := s.stamp(0)
	entries, err := s.Entries("")
	if err != nil {
		return nil, err
	}
	pause, err := s.Pause()
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("exported_at", at, "entries", entries, "pause", pause), nil
}

// Listed is an entry as a list says it: what it is and who keeps it, without its text.
func Listed(entry *pyjson.Object) *pyjson.Object {
	said := &pyjson.Object{}
	for _, key := range []string{
		"name", "kind", "description", "locked", "created_at", "created_by", "created_via", "updated_at", "updated_by",
		"updated_via", "review",
	} {
		said.Set(key, entry.Get(key))
	}
	return said
}

func version(entry *pyjson.Object) any {
	if entry == nil {
		return nil
	}
	kept := &pyjson.Object{}
	for _, key := range versioned {
		kept.Set(key, entry.Get(key))
	}
	return kept
}

type content struct{ kind, description, body string }

// checked is what an entry says, refused with a sentence when it is not one, or holds what looks like a secret.
func (s *Store) checked(kind, description, body any) (content, error) {
	of, is := kind.(string)
	if !is || !slices.Contains(Kinds(), of) {
		return content{}, refuse.Invalidf("%s", "A memory entry's kind is one of "+strings.Join(Kinds(), ", "))
	}
	line, is := description.(string)
	if !is || pytext.Strip(line) == "" {
		return content{}, refuse.Invalidf("A memory entry's description is a line that says when it matters")
	}
	line = pytext.Strip(line)
	if len(pytext.SplitLines(line)) > 1 || pytext.Len(line) > MaxDescription {
		return content{}, refuse.Invalidf("%s", fmt.Sprintf("A memory entry's description is one line of %d characters at most", MaxDescription))
	}
	text, is := body.(string)
	if !is || pytext.Strip(text) == "" {
		return content{}, refuse.Invalidf("A memory entry's text is empty")
	}
	text = pytext.Strip(text)
	if pytext.Len(text) > MaxBody {
		return content{}, refuse.Invalidf("A memory entry's text is 4,000 characters at most: split it, or keep only what a " +
			"later conversation needs")
	}
	for _, part := range [][2]string{{"description", line}, {"text", text}} {
		if s.redact(part[1]) != part[1] {
			return content{}, refuse.Invalidf("%s", "The entry's "+part[0]+" holds what looks like a secret (a key, a token "+
				"or a password): the memory goes to Anthropic with every conversation, so it keeps none")
		}
	}
	return content{of, line, text}, nil
}

// checkedReview is how a finding held when last checked, dated today; refused with a sentence when it is not one, or given
// to another kind than a finding.
func checkedReview(review any, kind any, today string) (any, error) {
	if review == nil {
		return nil, nil
	}
	if kind != "finding" {
		return nil, refuse.Invalidf("Only a finding has a review: how its conclusion held on days after it")
	}
	given, _ := review.(*pyjson.Object)
	status, is := given.Get("status").(string)
	if given == nil || !is || !slices.Contains(reviews, status) {
		return nil, refuse.Invalidf("%s", "A finding's review has a status: one of "+strings.Join(reviews, ", "))
	}
	var others []string
	for key := range given.Keys() {
		if key != "status" && key != "new_days" && key != "at" {
			others = append(others, key)
		}
	}
	if len(others) > 0 {
		slices.Sort(others)
		return nil, refuse.Invalidf("%s", "A finding's review is its status and new_days, not "+strings.Join(others, ", "))
	}
	days, is := pyjson.Whole(given.Get("new_days"))
	if !is || days < 0 || days > mostNewDays {
		return nil, refuse.Invalidf("A finding's review says on how many days after its conclusion it was checked (new_days, " +
			"0 or more)")
	}
	if days == 0 && (status == "holds" || status == "weakening") {
		// The days a conclusion came from never confirm it.
		return nil, refuse.Invalidf("%s", "A finding is "+status+" on days after its conclusion alone: with none yet it is "+
			"too_few_days, or doubtful when its own days do not say what it says")
	}
	return pyjson.Obj("status", status, "new_days", days, "at", today), nil
}

func checkRevision(current *pyjson.Object, revision any) error {
	name := pytext.ReprOf(current.Get("name"))
	if revision == nil {
		return refuse.Invalidf("%s", name+" exists: read it first, then give the revision you read to change it")
	}
	if _, is := pyjson.Whole(revision); !is || !pyjson.Equal(revision, current.Get("revision")) {
		return refuse.NotPossiblef("%s", fmt.Sprintf("%s changed since it was read (it is at revision %s): read it again",
			name, pytext.Str(current.Get("revision"))))
	}
	return nil
}

// commit writes a change: the entries first, so that stopped in between, a change misses its line of history, never the
// other way round.
func (s *Store) commit(state state, author Author, action string, name any, before, after any, said ...any) error {
	line := pyjson.Obj("seq", state.seq+1, "at", s.stamp(0), "action", action, "name", name)
	author.said(line)
	line.Set("before", before).Set("after", after)
	for i := 0; i+1 < len(said); i += 2 {
		line.Set(said[i].(string), said[i+1])
	}
	if err := os.MkdirAll(s.root, 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	if err := s.write("entries.json", pyjson.Obj("seq", state.seq+1, "entries", state.entries)); err != nil {
		return err
	}
	return jsonfile.Append(s.path("journal.jsonl"), line, pyjson.Style{Unicode: true, Compact: true})
}

// checkWriter is what holds back every writer but the operator: the pause, and a locked entry.
func (s *Store) checkWriter(author Author, current *pyjson.Object) error {
	pause, err := s.Pause()
	if err != nil {
		return err
	}
	if pyjson.Truthy(pause) {
		object, _ := pause.(*pyjson.Object)
		since := pytext.Str(object.Get("since"))
		if author.who == ByClaude {
			return refuse.NotPossiblef("%s", "The operator paused the memory's changes (since "+since+
				"): say in your answer what you would save")
		}
		return refuse.NotPossiblef("%s", "The operator paused your memory's changes (since "+since+
			"): say in your answer what you would save or forget")
	}
	if current != nil && pyjson.Truthy(current.Get("locked")) {
		return refuse.NotPossiblef("%s", pytext.ReprOf(current.Get("name"))+" is locked by the operator: read it, never "+
			"change it, and say in your answer what you would change")
	}
	return nil
}

func revisionOf(entry *pyjson.Object) int64 {
	n, _ := pyjson.Whole(entry.Get("revision"))
	return n
}

func full(tail string) error {
	return refuse.NotPossiblef("%s", fmt.Sprintf("The memory holds %d entries, the most it keeps: %s", MaxEntries, tail))
}

// Save creates an entry, or changes it from the revision its author read: a change without it, or from an older one, is
// refused, so that nothing written since is lost unread. A lock and a new name are the operator's: neither the agent nor
// Claude sets one. It gives the entry and what was done, "" when it already said that.
func (s *Store) Save(author Author, name string, change Change) (*pyjson.Object, string, error) {
	said, err := s.checked(change.Kind, change.Description, change.Body)
	if err != nil {
		return nil, "", err
	}
	if !named.MatchString(name) {
		return nil, "", badName()
	}
	operator := author.who == ByOperator
	renamed := ""
	if change.NewName != nil && *change.NewName != name && operator {
		if !named.MatchString(*change.NewName) {
			return nil, "", badName()
		}
		renamed = *change.NewName
	}
	now := s.stamp(0)
	var reviewed any
	if change.SetReview {
		if reviewed, err = checkedReview(change.Review, change.Kind, now[:10]); err != nil {
			return nil, "", err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.state()
	if err != nil {
		return nil, "", err
	}
	current := state.entries.In(name)
	if !operator {
		if err := s.checkWriter(author, current); err != nil {
			return nil, "", err
		}
	}
	if !change.SetReview && said.kind == "finding" && current != nil {
		// A finding keeps the review it had; another kind has none.
		reviewed = current.Get("review")
	}
	if current == nil {
		if change.Revision != nil {
			return nil, "", refuse.NotFoundf("%s", "No memory entry "+pytext.Repr(name)+": forgotten since it was read")
		}
		if state.entries.Len() >= MaxEntries {
			return nil, "", full("merge or forget some first")
		}
		entry := pyjson.Obj("name", name, "kind", said.kind, "description", said.description, "body", said.body,
			"locked", change.Locked != nil && *change.Locked && operator, "revision", int64(1),
			"created_at", now, "created_by", author.who, "created_in", author.conversation,
			"updated_at", now, "updated_by", author.who, "updated_in", author.conversation,
			"read_at", nil, "read_by", nil)
		if reviewed != nil {
			entry.Set("review", reviewed)
		}
		author.signed(entry, "created")
		author.signed(entry, "updated")
		state.entries.Set(name, entry)
		return entry, Created, s.commit(state, author, Created, name, nil, version(entry))
	}
	if change.Create {
		return nil, "", refuse.NotPossiblef("%s", "An entry is named "+pytext.Repr(name)+" already")
	}
	if err := checkRevision(current, change.Revision); err != nil {
		return nil, "", err
	}
	if renamed != "" && state.entries.Has(renamed) {
		return nil, "", refuse.NotPossiblef("%s", "An entry is named "+pytext.Repr(renamed)+" already")
	}
	var lock any
	switch {
	case change.Locked != nil && operator:
		lock = *change.Locked
	case current.Has("locked"):
		lock = current.Get("locked")
	default:
		lock = false
	}
	asked := pyjson.Obj("kind", said.kind, "description", said.description, "body", said.body, "locked", lock, "review", reviewed)
	if renamed == "" && pyjson.Equal(version(current), asked) {
		return current, "", nil
	}
	entry := current.Clone()
	entry.Set("kind", said.kind).Set("description", said.description).Set("body", said.body)
	entry.Set("name", cmp.Or(renamed, name)).Set("locked", lock).Set("revision", revisionOf(current)+1)
	entry.Set("updated_at", now).Set("updated_by", author.who).Set("updated_in", author.conversation)
	if reviewed == nil {
		entry.Delete("review")
	} else {
		entry.Set("review", reviewed)
	}
	author.signed(entry, "updated")
	state.entries.Delete(name)
	state.entries.Set(cmp.Or(renamed, name), entry)
	action := Changed
	var from []any
	if renamed != "" {
		action, from = Renamed, []any{"from", name}
	}
	return entry, action, s.commit(state, author, action, entry.Get("name"), version(current), version(entry), from...)
}

func badName() error {
	return refuse.Invalidf("A memory entry's name is 2 to 60 lowercase letters, digits and dashes, starting with a " +
		"letter or a digit")
}

// Forget forgets an entry from the revision its author read: it stays in the journal, and may come back.
func (s *Store) Forget(author Author, name string, revision any, why string) (*pyjson.Object, error) {
	if author.who == ByClaude {
		return nil, refuse.NotPossiblef("Claude keeps and changes entries, and never forgets one: say which should go, the " +
			"operator forgets it on the Memory page")
	}
	if err := existing(name); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.state()
	if err != nil {
		return nil, err
	}
	current := state.entries.In(name)
	if current == nil {
		return nil, unknown(name)
	}
	if author.who != ByOperator {
		if err := s.checkWriter(author, current); err != nil {
			return nil, err
		}
	}
	if err := checkRevision(current, revision); err != nil {
		return nil, err
	}
	state.entries.Delete(name)
	var reason []any
	if pytext.Strip(why) != "" {
		reason = []any{"why", pytext.Head(pytext.Strip(why), 500)}
	}
	return current, s.commit(state, author, Forgotten, name, version(current), nil, reason...)
}

// Restore brings back the entry as the journal's line seq left it (as it was before, for the line that forgot it).
func (s *Store) Restore(author Author, seq int64) (*pyjson.Object, error) {
	if author.who != ByOperator {
		return nil, refuse.NotPossiblef("Only the operator brings back a version of an entry")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lines, err := s.journal()
	if err != nil {
		return nil, err
	}
	var line *pyjson.Object
	for _, one := range lines {
		if pyjson.Equal(one.Get("seq"), seq) {
			line = one
			break
		}
	}
	kept := line.Get("after")
	if !pyjson.Truthy(kept) {
		kept = line.Get("before")
	}
	had, _ := kept.(*pyjson.Object)
	name := line.Text("name")
	if line == nil || name == "" || !pyjson.Truthy(kept) {
		return nil, refuse.NotPossiblef("That line of the history holds no version of an entry to bring back")
	}
	if _, err := s.checked(had.Get("kind"), had.Get("description"), had.Get("body")); err != nil {
		return nil, err
	}
	state, err := s.state()
	if err != nil {
		return nil, err
	}
	current := state.entries.In(name)
	now := s.stamp(0)
	locked := pyjson.Truthy(had.Get("locked"))
	var entry *pyjson.Object
	if current == nil {
		if state.entries.Len() >= MaxEntries {
			return nil, full("forget one first")
		}
		// A forgotten entry comes back as whoever wrote it: its creation, while the history still has it.
		var born *pyjson.Object
		for _, old := range slices.Backward(lines) {
			if old.Get("name") == name && old.Get("action") == Created {
				born = old
				break
			}
		}
		entry = pyjson.Obj("name", name)
		for key, value := range had.All() {
			entry.Set(key, value)
		}
		entry.Set("locked", locked).Set("revision", int64(1))
		entry.Set("created_at", either(born.Get("at"), now)).Set("created_by", either(born.Get("by"), author.who))
		entry.Set("created_in", born.Get("conversation")).Set("read_at", nil).Set("read_by", nil)
		if pyjson.Truthy(born.Get("via")) {
			entry.Set("created_via", born.Get("via"))
		}
	} else {
		entry = current.Clone()
		for key, value := range had.All() {
			entry.Set(key, value)
		}
		entry.Set("locked", locked).Set("revision", revisionOf(current)+1)
	}
	if !pyjson.Truthy(entry.Get("review")) {
		// A version of before reviews were kept, or of another kind than a finding.
		entry.Delete("review")
	}
	entry.Set("updated_at", now).Set("updated_by", author.who).Set("updated_in", nil)
	author.signed(entry, "updated")
	state.entries.Set(name, entry)
	return entry, s.commit(state, author, Restored, name, version(current), version(entry), "restored", seq)
}

func either(value, or any) any {
	if pyjson.Truthy(value) {
		return value
	}
	return or
}

// SetLock is the operator's lock: the agent and Claude read a locked entry and never change it.
func (s *Store) SetLock(author Author, name string, locked bool) (*pyjson.Object, error) {
	if author.who != ByOperator {
		return nil, refuse.NotPossiblef("Only the operator locks an entry")
	}
	if err := existing(name); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.state()
	if err != nil {
		return nil, err
	}
	current := state.entries.In(name)
	if current == nil {
		return nil, unknown(name)
	}
	if pyjson.Truthy(current.Get("locked")) == locked {
		return current, nil
	}
	entry := current.Clone()
	entry.Set("locked", locked).Set("revision", revisionOf(current)+1)
	entry.Set("updated_at", s.stamp(0)).Set("updated_by", author.who).Set("updated_in", nil)
	author.signed(entry, "updated")
	state.entries.Set(name, entry)
	action := Unlocked
	if locked {
		action = Locked
	}
	return entry, s.commit(state, author, action, name, version(current), version(entry))
}

// SetPause is the operator's pause of the agent's and Claude's changes, at once: they read the memory meanwhile.
func (s *Store) SetPause(author Author, paused bool) (any, error) {
	if author.who != ByOperator {
		return nil, refuse.NotPossiblef("Only the operator pauses the memory's changes")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.Pause()
	if err != nil {
		return nil, err
	}
	if pyjson.Truthy(current) == paused {
		return current, nil
	}
	var value any
	if err := os.MkdirAll(s.root, 0o755); err != nil { //nolint:gosec // as Python makes it
		return nil, err
	}
	action := Resumed
	if paused {
		action = Paused
		value = pyjson.Obj("since", s.stamp(0), "by", author.address)
		if err := s.write("pause.json", value); err != nil {
			return nil, err
		}
	} else if err := os.Remove(s.path("pause.json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	state, err := s.state()
	if err != nil {
		return nil, err
	}
	return value, s.commit(state, author, action, nil, nil, nil)
}

// MarkRead notes the entries read, when and by whom: not a change (no revision, no line of the journal).
func (s *Store) MarkRead(names []string, reader string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.state()
	if err != nil {
		return err
	}
	var read []*pyjson.Object
	for _, name := range names {
		if entry := state.entries.In(name); entry != nil {
			read = append(read, entry)
		}
	}
	if len(read) == 0 {
		return nil
	}
	now := s.stamp(0)
	for _, entry := range read {
		entry.Set("read_at", now).Set("read_by", pytext.Head(reader, readerChars))
	}
	if err := os.MkdirAll(s.root, 0o755); err != nil { //nolint:gosec // as Python makes it
		return err
	}
	return s.write("entries.json", pyjson.Obj("seq", state.seq, "entries", state.entries))
}

// Prune removes the journal's lines older than keepDays: the entries stay as they are.
func (s *Store) Prune(keepDays int) (int, error) {
	limit := s.stamp(time.Duration(keepDays) * 24 * time.Hour)
	s.mu.Lock()
	defer s.mu.Unlock()
	lines, err := s.journal()
	if err != nil {
		return 0, err
	}
	var kept []byte
	left := 0
	for _, line := range lines {
		if line.Text("at") < limit {
			continue
		}
		if kept, err = pyjson.Append(kept, line, pyjson.Style{Unicode: true, Compact: true}); err != nil {
			return 0, err
		}
		kept = append(kept, '\n')
		left++
	}
	if left == len(lines) {
		return 0, nil
	}
	partial := s.path("journal.jsonl.part")
	if err := os.WriteFile(partial, kept, 0o644); err != nil { //nolint:gosec // as Python makes it
		return 0, err
	}
	return len(lines) - left, os.Rename(partial, s.path("journal.jsonl"))
}
