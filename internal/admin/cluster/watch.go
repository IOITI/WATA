package cluster

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	lookEvery  = 10 * time.Second
	sureAfter  = 30 * time.Second // what lasts less is not said: a server that starts again, a link that comes back, or goes again
	tellWithin = 10 * time.Second
	// stillNews is how old a change of the lead may be for a console that has said nothing yet.
	stillNews = time.Hour
	saidFile  = "said.json"
)

// Watch has what happens to the cluster said, by the console of the server that leads.
type Watch struct {
	Agent   Agent
	Folder  string                                       // where what was said is kept: the other servers have it too, and one that takes over says it no second time
	Notify  func(ctx context.Context, text string) error // Telegram
	Publish func(kind string, data *pyjson.Object)       // the pages
	Log     *slog.Logger
	Now     func() time.Time

	way   int       // at the last look, all was worse than what was said (1), better (-1), or as said
	since time.Time // when it became so

	mu      sync.Mutex
	pending *said // what could not be written down
}

// said is what was.
type said struct {
	Term    int64
	Trouble string
	Grade   int64
}

// Health is the cluster's line of the health, on a server that is in one.
func (w *Watch) Health(ctx context.Context) (health.Entry, bool) {
	entry := health.Entry{ID: "cluster", Name: "Cluster", Status: health.OK}
	s, err := w.Agent.State(ctx)
	if err != nil {
		if refuse.Is(err, refuse.Unavailable) && w.was().Term == 0 {
			return entry, false // there never was one
		}
		entry.Status, entry.Detail = health.Unknown, err.Error()
		return entry, true
	}
	if s.Alone {
		return entry, false
	}
	j := Judge(s, w.now())
	entry.Detail = j.Title
	switch {
	case j.Trouble == "":
	case j.Grave:
		entry.Status, entry.Detail = health.Down, j.Trouble
	default:
		entry.Status, entry.Detail = health.Warning, j.Trouble
	}
	return entry, true
}

func (w *Watch) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Keep looks until ctx ends.
func (w *Watch) Keep(ctx context.Context) {
	for {
		if s, err := w.Agent.State(ctx); err == nil && !s.Alone {
			w.look(ctx, s)
		}
		if pause.For(ctx, lookEvery) != nil {
			return
		}
	}
}

func (w *Watch) was() said {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending != nil {
		return *w.pending
	}
	kept, err := jsonfile.Object(filepath.Join(w.Folder, saidFile))
	if err != nil {
		return said{}
	}
	term, _ := pyjson.Whole(kept.Get("term"))
	grade, _ := pyjson.Whole(kept.Get("grade"))
	return said{Term: term, Trouble: kept.Text("trouble"), Grade: grade}
}

func (w *Watch) look(ctx context.Context, s cluster.State) {
	now, before := w.now(), w.was()
	if 0 < s.Term && s.Term < before.Term {
		before = said{} // of another cluster, which this server was in before
	}
	after := before
	for _, one := range s.History {
		if one.Term <= before.Term || (before.Term == 0 && now.Sub(one.At) > stillNews) {
			continue
		}
		if !w.tell(ctx, happened(one)) {
			break // and at the next look
		}
		after.Term = one.Term
	}
	if before.Term == 0 && after.Term == 0 {
		after.Term = s.Term
	}
	// The words of one trouble may change at each look, with what a copy lacks: it is said when it comes, when it gets worse, and
	// when it is over. One that lasts for days, as a third server that is off, would hide the next.
	j := Judge(s, now)
	if way := cmp.Compare(j.grade(), before.Grade); way != w.way || w.since.IsZero() {
		w.way, w.since = way, now
	}
	if w.way != 0 && now.Sub(w.since) >= sureAfter && w.tell(ctx, became(s, j, w.way)) {
		after.Trouble, after.Grade = j.Trouble, j.grade()
	}
	if after != before && w.Publish != nil {
		w.Publish("cluster_changed", pyjson.Obj("title", j.Title, "trouble", after.Trouble))
	}
	w.keeps(after, after != before)
}

// became says what is worse than what was said, or better.
func became(s cluster.State, j Judged, way int) string {
	switch grade := j.grade(); {
	case grade == 0:
		return "✅ Cluster: " + j.Title
	case way > 0:
		return "⚠️ Cluster: " + j.Trouble + "."
	case grade == covered:
		return "⚠️ Cluster: " + j.Title + " " + j.Trouble + "."
	}
	return "⚠️ Cluster: " + s.Leader + " leads. " + j.Trouble + "."
}

// keeps writes down what was said. What cannot be is remembered, and tried again at the next look: it is not said again meanwhile.
func (w *Watch) keeps(now said, changed bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !changed && w.pending == nil {
		return
	}
	err := os.MkdirAll(w.Folder, 0o755) //nolint:gosec // as the console's other folders
	if err == nil {
		err = jsonfile.Write(filepath.Join(w.Folder, saidFile), pyjson.Obj("term", now.Term, "trouble", now.Trouble, "grade", now.Grade, "at", pytime.ISO(pytime.Now())), pyjson.Style{})
	}
	if err != nil && w.pending == nil {
		w.Log.Warn("What was said of the cluster could not be written down, which is tried again: " + err.Error())
	}
	if w.pending = nil; err != nil {
		w.pending = &now
	}
}

func (w *Watch) tell(ctx context.Context, text string) bool {
	if w.Notify == nil {
		return true
	}
	limited, end := context.WithTimeout(ctx, tellWithin)
	defer end()
	err := w.Notify(limited, text)
	if err != nil && ctx.Err() == nil {
		w.Log.Warn("What happened to the cluster could not be said on Telegram, which is tried again: " + err.Error())
	}
	return err == nil
}

// happened says a change of the lead.
func happened(c cluster.Change) string {
	at := c.At.UTC().Format("15:04:05") + " UTC"
	switch c.How {
	case cluster.Created:
		return fmt.Sprintf("🖧 Cluster: set up at %s. %s leads.", at, c.To)
	case cluster.Took:
		return fmt.Sprintf("⚠️ Cluster: %s took the lead at %s: %s had stopped answering. WATA trades from %s now.", c.To, at, c.From, c.To)
	case cluster.Forced:
		others := c.From + " has to stay off, or come back as a copy."
		if c.From == "" { // it led last itself, and goes on without the others
			others = "The other servers have to stay off, or join again."
		}
		return fmt.Sprintf("⚠️ Cluster: %s was made to lead by force at %s. %s", c.To, at, others)
	}
	return fmt.Sprintf("🔁 Cluster: %s gave the lead to %s at %s.", c.From, c.To, at)
}
