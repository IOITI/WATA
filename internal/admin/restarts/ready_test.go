package restarts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/logs"
	"github.com/IOITI/wata/internal/admin/services"
	"github.com/IOITI/wata/internal/pyjson"
)

var began = time.Date(2026, 10, 24, 8, 0, 0, 0, time.UTC)

// seenIn is what a service that was restarted may be seen by: the database's rows, by their table, and the other services.
type seenIn struct {
	rows      map[string]*pyjson.Object
	consumers map[string]int64
	signals   int
	wrong     error
}

func (s *seenIn) Object(_ context.Context, sql string, arguments ...any) (*pyjson.Object, error) {
	for table, row := range s.rows {
		if name, of, _ := strings.Cut(table, " "); strings.Contains(sql, "FROM "+name) && (of == "" || arguments[0] == of) {
			return row, s.wrong
		}
	}
	return nil, s.wrong
}

func (s *seenIn) LatestSignals(context.Context) ([]*pyjson.Object, error) {
	return make([]*pyjson.Object, s.signals), s.wrong
}

func (s *seenIn) WatchlistHealth(context.Context) (*pyjson.Object, error) { return nil, s.wrong }

func (s *seenIn) Queues(context.Context) ([]services.Queue, error) {
	var queues []services.Queue
	for name, consumers := range s.consumers {
		queues = append(queues, services.Queue{Name: name, Consumers: consumers})
	}
	return queues, s.wrong
}

func TestAServiceIsAtWorkAgainByWhatItLeavesOnceStarted(t *testing.T) {
	before, after := began.Add(-time.Microsecond), began
	started := func(at any) *pyjson.Object { return pyjson.Obj("started_at", at) }
	stated := func(at time.Time, detail any) *pyjson.Object {
		return pyjson.Obj("started_at", at, "state", "streaming", "detail", detail)
	}
	read := map[string]int64{"trading-ops": 1, "telegram_channel": 1}
	for _, c := range []struct {
		service string
		seen    seenIn
		is      bool
		said    string
	}{
		{"trader", seenIn{}, false, "No heartbeat of its new start yet"},
		{"trader", seenIn{rows: map[string]*pyjson.Object{"service_heartbeat trader": started(before)}}, false, "No heartbeat of its new start yet"},
		{"trader", seenIn{rows: map[string]*pyjson.Object{"service_heartbeat trader": started(nil)}}, false, "No heartbeat of its new start yet"},
		{"trader", seenIn{rows: map[string]*pyjson.Object{"service_heartbeat position_monitor": started(after)}}, false, "No heartbeat of its new start yet"},
		{"trader", seenIn{rows: map[string]*pyjson.Object{"service_heartbeat trader": started(after)}}, true, "Beating again"},
		{"position_monitor", seenIn{rows: map[string]*pyjson.Object{"service_heartbeat position_monitor": started(before)}, consumers: read}, false, "No heartbeat of its new start yet"},
		{"position_monitor", seenIn{rows: map[string]*pyjson.Object{"service_heartbeat position_monitor": started(after)}}, false, "No consumer on trading-ops yet"},
		{"position_monitor", seenIn{rows: map[string]*pyjson.Object{"service_heartbeat position_monitor": started(after)}, consumers: map[string]int64{"trading-ops": 0, "telegram_channel": 1}}, false, "No consumer on trading-ops yet"},
		{"position_monitor", seenIn{rows: map[string]*pyjson.Object{"service_heartbeat position_monitor": started(after)}, consumers: read}, true, "Beating again"},
		{"web_server", seenIn{}, true, "Answering, 0 signals in store"},
		{"web_server", seenIn{signals: 1}, true, "Answering, 1 signal in store"},
		{"watchlist_manager", seenIn{}, true, "Answering"},
		{"telegram", seenIn{consumers: map[string]int64{"trading-ops": 1}}, false, "No consumer on telegram_channel yet"},
		{"telegram", seenIn{consumers: read}, true, "Consuming telegram_channel"},
		{"price_recorder", seenIn{}, false, "No bar recorded since its start yet"},
		{"price_recorder", seenIn{rows: map[string]*pyjson.Object{"price_recorder_coverage": pyjson.Obj("ts", before)}}, false, "No bar recorded since its start yet"},
		{"price_recorder", seenIn{rows: map[string]*pyjson.Object{"price_recorder_coverage": pyjson.Obj("ts", after)}}, true, "Recording"},
		{"capital_feed", seenIn{}, false, "No state written since its start yet"},
		{"capital_feed", seenIn{rows: map[string]*pyjson.Object{"ta_engine_state": stated(after, "x")}}, false, "No state written since its start yet"},
		{"capital_feed", seenIn{rows: map[string]*pyjson.Object{"capital_feed_state": stated(after, "2 epics")}}, true, "streaming: 2 epics"},
		{"capital_feed", seenIn{rows: map[string]*pyjson.Object{"capital_feed_state": stated(after, nil)}}, true, "streaming"},
		{"ta_engine", seenIn{rows: map[string]*pyjson.Object{"ta_engine_state": stated(before, "2 rules")}}, false, "No state written since its start yet"},
		{"ta_engine", seenIn{rows: map[string]*pyjson.Object{"ta_engine_state": stated(after, "one: ")}}, true, "streaming: one"},
	} {
		work := &Work{Database: &c.seen, Services: &c.seen, WatchlistOn: true}
		is, said, err := work.seen(t.Context(), c.service, began, line{which: -1})
		if is != c.is || said != c.said || err != nil {
			t.Errorf("%s: at work %t, %q, %v; not %t, %q", c.service, is, said, err, c.is, c.said)
		}
		// What cannot be asked is no sign of work.
		c.seen.wrong = errors.New("down")
		if is, _, err := work.seen(t.Context(), c.service, began, line{which: -1}); is || err == nil {
			t.Errorf("%s: at work %t while nothing can be asked (%v)", c.service, is, err)
		}
	}
	off := &seenIn{wrong: errors.New("down")}
	if is, said, err := (&Work{Services: off}).seen(t.Context(), "watchlist_manager", began, line{}); !is || err != nil ||
		said != "Running; not used by the trader (disabled in the configuration)" {
		t.Errorf("a watchlist that nobody reads is asked all the same: %t, %q, %v", is, said, err)
	}
}

func TestTheSchedulerIsAtWorkAgainOnceItsLogSaysANewStart(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "wata-scheduler", "wata-scheduler.log")
	says := func(line string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = file.WriteString(line + "\n")
		if err := errors.Join(err, file.Close()); err != nil {
			t.Fatal(err)
		}
	}
	work := &Work{Logs: logs.Folder(folder)}
	is := func(before line, want bool, wanted string) {
		t.Helper()
		if is, said, err := work.seen(t.Context(), "scheduler", began, before); is != want || said != wanted || err != nil {
			t.Errorf("at work %t, %q, %v; not %t, %q", is, said, err, want, wanted)
		}
	}
	const none = "No line of its new start in its log yet"
	if before, err := work.before("trader"); before.which >= 0 || err != nil {
		t.Errorf("the trader is told apart by %v, %v", before, err)
	}
	never, err := work.before("scheduler")
	if err != nil {
		t.Fatal(err)
	}
	is(never, false, none)
	says("2026-10-24 07:00:01,000 - INFO - root - WATA scheduler is running")
	is(never, true, "Running since 2026-10-24 07:00:01 (from its log)")
	before, err := work.before("scheduler")
	if err != nil {
		t.Fatal(err)
	}
	is(before, false, none)
	says("2026-10-24 08:00:00,000 - INFO - root - WATA scheduler stopped")
	is(before, false, none)
	says("2026-10-24 08:00:05,000 - INFO - root - Started wata-scheduler application")
	is(before, false, none)
	says("2026-10-24 08:00:06,000 - INFO - root - WATA scheduler is running")
	says("2026-10-24 08:00:07,000 - INFO - root - Next job: the daily report")
	is(before, true, "Running since 2026-10-24 08:00:06 (from its log)")
}
