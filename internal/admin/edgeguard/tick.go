package edgeguard

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/backtests"
	"github.com/IOITI/wata/internal/admin/counted"
	"github.com/IOITI/wata/internal/admin/edgewatch"
	"github.com/IOITI/wata/internal/admin/hours"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// named is how Telegram, and the guard's pause, name a track.
func named(entry *Entry, track string) string {
	switch {
	case entry.Owner != backtests.LivePaper && track == Real:
		return "the real trades of rule " + pytext.ReprOf(entry.Name)
	case entry.Owner != backtests.LivePaper:
		return "rule " + pytext.ReprOf(entry.Name) + " on paper"
	case track == Real:
		return liveName
	}
	return "the signals received, on paper"
}

func notable(verdict string) bool { return verdict == edgewatch.Broken || verdict == edgewatch.Watch }

// say says each track's new verdict once when it comes to, or leaves, a notable one; the pages are told of every change.
func (w *Watch) say(ctx context.Context, judged *Judgements) error {
	path := filepath.Join(w.folder(), saidFile)
	said, err := jsonfile.Object(path)
	if err != nil || said == nil {
		said = &pyjson.Object{}
	}
	changed := false
	for _, entry := range judged.Entries() {
		names, tracks := entry.tracks()
		for i, name := range names {
			key := entry.Owner + ":" + name
			verdict, before := tracks[i].Judgement.Verdict, said.Get(key)
			if before == verdict {
				continue
			}
			said.Set(key, verdict)
			changed = true
			w.publish("edge_watch_changed", pyjson.Obj("owner", entry.Owner, "track", name, "verdict", verdict))
			was, _ := before.(string)
			if w.Notify != nil && (notable(verdict) || notable(was)) {
				if err := w.Notify(ctx, edgewatch.Said(named(entry, name), tracks[i].Judgement)); err != nil {
					if ctx.Err() != nil {
						return ctx.Err() // cut by the stop: nothing is kept as said, and all of it is said at the next start
					}
					w.Log.Warn("Edge Watch could not say " + key + "'s verdict: " + err.Error())
				}
			}
		}
	}
	if !changed {
		return nil
	}
	if err := os.MkdirAll(w.folder(), 0o755); err != nil {
		return err
	}
	return jsonfile.Write(path, said, Indented)
}

func (w *Watch) publish(kind string, data *pyjson.Object) {
	if w.Publish != nil {
		w.Publish(kind, data)
	}
}

// guard pauses new entries when real trades are broken and the guard is on, and says so once.
func (w *Watch) guard(ctx context.Context, judged *Judgements) error {
	if !judged.GuardOn {
		return nil
	}
	var entry *Entry
	for _, one := range judged.Entries() {
		if one.Real != nil && one.Real.Judgement.GuardRefusal() == "" {
			entry = one
			break
		}
	}
	if entry == nil {
		return nil
	}
	real := entry.Real.Judgement
	paused, err := w.Records.Pause(ctx, w.now().UTC(), entry.Real.TestSince)
	if postgres.Failed(err) {
		w.Log.Warn("The edge guard could not pause new entries: the database is unavailable")
		return nil
	}
	if err != nil || !paused {
		return err
	}
	detail := named(entry, Real) + " since " + entry.Real.Since.String() + ": " + counted.Of(real.N, "trade") + ", " +
		pynum.Signed(real.Cumulative, 2) + " %; " + strings.Join(real.Reasons[:min(2, len(real.Reasons))], "; ")
	w.Log.Warn("The edge guard paused new entries: " + detail)
	w.audit("new entries paused by the edge guard", detail)
	w.publish("entries_paused", &pyjson.Object{})
	if w.Notify == nil {
		return nil
	}
	page := "the rule's page"
	if entry.Owner == backtests.LivePaper {
		page = "the Performance page"
	}
	first, size := utf8.DecodeRuneInString(detail)
	err = w.Notify(ctx, "⏸️ WATA: new entries paused by the edge guard. "+string(unicode.ToUpper(first))+detail[size:]+
		". They stay paused until you resume them from the admin's dashboard; "+page+
		" shows the trades against their reference.")
	if err != nil {
		w.Log.Warn("The edge guard's pause could not be said: " + err.Error())
	}
	return nil
}

// audit writes the guard's pause in the audit trail, as done by the edge guard: nobody's address, and nothing said on
// Telegram but the guard's own message.
func (w *Watch) audit(action, detail string) {
	if w.Audit == "" {
		return
	}
	err := os.MkdirAll(filepath.Dir(w.Audit), 0o755)
	if err == nil {
		err = jsonfile.Append(w.Audit,
			pyjson.Obj("at", pytime.ISO(w.now().UTC()), "ip", "edge-guard", "action", action, "detail", detail), pyjson.Style{})
	}
	if err != nil {
		log := w.AuditLog
		if log == nil {
			log = slog.New(slog.DiscardHandler)
		}
		log.Error("Unable to write the audit entry to " + w.Audit + ": " + pytext.OSError(err))
	}
}

// Tick judges afresh, says what is new and lets the guard act.
func (w *Watch) Tick(ctx context.Context) error {
	judged, err := w.Judgements(ctx, 0)
	if err != nil {
		return err
	}
	if err := w.say(ctx, judged); err != nil {
		return err
	}
	return w.guard(ctx, judged)
}

// Keep judges every 30 seconds while the market is open, every quarter of an hour otherwise, until ctx is done.
func (w *Watch) Keep(ctx context.Context) {
	for ctx.Err() == nil {
		if err := w.Tick(ctx); err != nil && ctx.Err() == nil {
			w.Log.Warn("Edge Watch could not judge: " + err.Error())
		}
		every := closedEvery
		if config, err := w.config(); err == nil && hours.MarketOpen(config, w.now()) {
			every = openEvery
		}
		select {
		case <-ctx.Done():
		case <-time.After(every):
		}
	}
}
