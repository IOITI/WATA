package tools

// The AI agent's memory: what it, the operator and Claude kept between conversations. memory_list and memory_read change
// nothing of what the entries say (a read is noted on them: when, by whom); memory_write keeps Claude's own entries,
// through the store's own checks: created, or changed from the revision read, never in an entry the operator locked nor
// while the operator paused the memory's changes, and never forgotten, locked or renamed here.

import (
	"context"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/memory"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// Entries read in one call, at most.
const mostRead = 10

// Memory is the AI agent's memory as the tools use it.
type Memory interface {
	Entries(kind string) ([]*pyjson.Object, error)
	Pause() (any, error)
	MarkRead(names []string, reader string) error
	Save(author memory.Author, name string, change memory.Change) (*pyjson.Object, string, error)
}

func (r *Research) kept() (Memory, error) {
	if r.Memory == nil {
		return nil, refuse.NotPossiblef("The AI agent's memory is not kept on this server")
	}
	return r.Memory, nil
}

func (r *Research) memoryTools() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "memory_list", Run: r.memoryList},
		{Name: "memory_read", Run: r.memoryRead},
		{Name: "memory_write", Run: r.memoryWrite},
	}
}

func (r *Research) memoryList(_ context.Context, a *pyjson.Object) (any, error) {
	kind := a.Text("kind")
	if kind != "" && !slices.Contains(memory.Kinds(), kind) {
		return nil, refuse.NotPossiblef("A kind is one of %s", strings.Join(memory.Kinds(), ", "))
	}
	kept, err := r.kept()
	if err != nil {
		return nil, err
	}
	entries, err := kept.Entries(kind)
	if err != nil {
		return nil, err
	}
	paused, err := kept.Pause()
	if err != nil {
		return nil, err
	}
	// Since when, never by whom: the record keeps the operator's address, which leaves the server here.
	if record, is := paused.(*pyjson.Object); is {
		paused = pyjson.Obj("since", record.Get("since"))
	}
	lines := []any{}
	for _, entry := range entries {
		lines = append(lines, memory.Listed(entry))
	}
	return compacted(pyjson.Obj("entries", lines, "count", len(entries), "paused", paused)), nil
}

func (r *Research) memoryRead(ctx context.Context, a *pyjson.Object) (any, error) {
	names := listOf(a.Get("names"))
	if len(names) < 1 || len(names) > mostRead {
		return nil, refuse.NotPossiblef("Read 1 to %d entries at once", mostRead)
	}
	kept, err := r.kept()
	if err != nil {
		return nil, err
	}
	wanted := []string{}
	for _, one := range names {
		if name, is := one.(string); is && !slices.Contains(wanted, name) {
			wanted = append(wanted, name)
		}
	}
	entries, err := kept.Entries("")
	if err != nil {
		return nil, err
	}
	found := map[string]*pyjson.Object{}
	for _, entry := range entries {
		found[entry.Text("name")] = entry
	}
	read, unknown, marked := []any{}, []any{}, []string{}
	for _, name := range wanted {
		entry := found[name]
		if entry == nil {
			unknown = append(unknown, name)
			continue
		}
		marked = append(marked, name)
		read = append(read, picked(entry, []string{"name", "kind", "description", "body", "locked", "revision", "created_at",
			"created_by", "created_in", "created_via", "updated_at", "updated_by", "updated_in", "updated_via", "review"}))
	}
	if len(read) > 0 {
		reader := madeVia(ctx)
		if reader == "" {
			reader = claude
		}
		if err := kept.MarkRead(marked, reader); err != nil {
			return nil, err
		}
	}
	return compacted(pyjson.Obj("entries", read, "unknown", unknown)), nil
}

func (r *Research) memoryWrite(ctx context.Context, a *pyjson.Object) (any, error) {
	revision := whole(a, "revision")
	if revision < 0 {
		return nil, refuse.NotPossiblef("revision is 0 for a new entry, else the revision memory_read gave")
	}
	kept, err := r.kept()
	if err != nil {
		return nil, err
	}
	change := memory.Change{Kind: a.Get("kind"), Description: a.Get("description"), Body: a.Get("body"), Create: revision == 0}
	if revision != 0 {
		change.Revision = revision
	}
	if review := a.Get("review"); review != nil {
		change.SetReview, change.Review = true, review
	}
	entry, action, err := kept.Save(memory.Claude(madeVia(ctx)), a.Text("name"), change)
	if err != nil {
		return nil, err
	}
	if action == "" {
		return compacted(pyjson.Obj("unchanged", entry.Get("name"), "revision", entry.Get("revision"))), nil
	}
	return compacted(pyjson.Obj(action, entry.Get("name"), "revision", entry.Get("revision"), "review", entry.Get("review"),
		"next", "Say in your answer what you kept, and under which name.")), nil
}
