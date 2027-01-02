package agentreads

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

type release struct {
	status *pyjson.Object
	err    error
}

func (r release) Status(context.Context) (*pyjson.Object, error) { return r.status, r.err }
func (r release) Waiting(*pyjson.Object) *pyjson.Object {
	return pyjson.Obj("admin1", pyjson.Obj("version", "0.2.0", "held", "open"))
}
func (r release) Applying(*pyjson.Object) *pyjson.Object { return nil }
func (r release) Held(context.Context, *pyjson.Object) (map[string]string, error) {
	return map[string]string{"admin1": "a position is open"}, r.err
}

func text(t *testing.T, value *pyjson.Object, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	written, err := pyjson.Marshal(value, pyjson.Style{Unicode: true})
	if err != nil {
		t.Fatal(err)
	}
	return string(written)
}

func holds(t *testing.T, got string, wanted ...string) {
	t.Helper()
	for _, one := range wanted {
		if !strings.Contains(got, one) {
			t.Errorf("%q is not in %s", one, got)
		}
	}
}

func TestTheReadsAreThoseTheAdminHas(t *testing.T) {
	bare := Reads(Sources{})
	if bare.Logs != nil || bare.Release != nil || bare.Engine != nil || bare.Changes == nil || bare.Trading == nil {
		t.Fatalf("an admin with nothing: %+v", bare)
	}
	ctx := context.Background()
	at := time.Date(2026, 10, 12, 8, 0, 0, 0, time.UTC)
	got, err := bare.Changes(ctx, at.Add(-time.Hour), at)
	holds(t, text(t, got, err), `"lines": 0`)

	status := pyjson.Obj("newest", "0.2.0", "last",
		pyjson.Obj("kind", "apply", "version", "0.2.0", "finished_at", "2026-10-12T07:30:00Z"))
	asked := []any{}
	reads := Reads(Sources{
		Log: func(service string, lines int, level, contains string) (*pyjson.Object, error) {
			asked = append(asked, service, lines, level, contains)
			return pyjson.Obj("entries", []any{pyjson.Obj("message", "from 192.0.2.7")}), nil
		},
		Overview: func(context.Context) (*pyjson.Object, error) { return pyjson.Obj("trading_mode", "day_trading"), nil },
		History: func(limit int) ([]*pyjson.Object, error) {
			asked = append(asked, limit)
			return []*pyjson.Object{pyjson.Obj("at", "2026-10-12T07:40:00Z", "action", "saved")}, nil
		},
		Audit: func(limit int) ([]*pyjson.Object, error) {
			asked = append(asked, limit)
			return []*pyjson.Object{pyjson.Obj("at", "2026-10-12T07:50:00Z", "action", "pause")}, nil
		},
		Release: release{status: status},
		Now:     func() time.Time { return at },
	})
	got, err = reads.Logs("trader", 3, "ERROR", "é")
	holds(t, text(t, got, err), "from <address>")
	got, err = reads.Trading(ctx)
	holds(t, text(t, got, err), `"now": "2026-10-12T08:00:00+00:00"`)
	got, err = reads.Changes(ctx, at.Add(-time.Hour), at)
	holds(t, text(t, got, err), `"lines": 3`, `"what": "deploy"`, `"what": "config.json"`, `"action": "pause"`)
	got, err = reads.Release(ctx)
	holds(t, text(t, got, err), `"held": "a position is open"`, `"newest": "0.2.0"`)
	if len(asked) != 6 || asked[0] != "trader" || asked[4] != 1000 || asked[5] != 1000 {
		t.Errorf("asked %v", asked)
	}
}

func TestWhatFailsIsSaid(t *testing.T) {
	gone := errors.New("gone")
	ctx := context.Background()
	fail := func(int) ([]*pyjson.Object, error) { return nil, gone }
	none := func(int) ([]*pyjson.Object, error) { return nil, nil }
	for name, sources := range map[string]Sources{
		"history": {History: fail}, "audit": {History: none, Audit: fail}, "release": {Release: release{err: gone}},
	} {
		if _, err := Reads(sources).Changes(ctx, time.Time{}, time.Time{}); !errors.Is(err, gone) {
			t.Errorf("changes without the %s: %v", name, err)
		}
	}
	reads := Reads(Sources{
		Log:      func(string, int, string, string) (*pyjson.Object, error) { return nil, gone },
		Overview: func(context.Context) (*pyjson.Object, error) { return nil, gone },
		Release:  release{err: gone},
	})
	if _, err := reads.Logs("trader", 1, "", ""); !errors.Is(err, gone) {
		t.Error("logs:", err)
	}
	if _, err := reads.Trading(ctx); !errors.Is(err, gone) {
		t.Error("trading:", err)
	}
	if _, err := reads.Release(ctx); !errors.Is(err, gone) {
		t.Error("release:", err)
	}
}

// What its tool says the agent reads is in the answer: who paused the entries, and what the day may still lose while orders
// are sized to it.
func TestTradingNowSaysWhatItsToolPromises(t *testing.T) {
	at := time.Date(2026, 12, 17, 15, 42, 0, 0, time.UTC)
	exits := pyjson.Obj("falls_to", pyjson.Obj("percent", -15.0), "stop_at_saxo", nil, "saved_since", true)
	overview := pyjson.Obj(
		"timezone", "Europe/Paris", "day", pyjson.Obj("performance_percent", 0.8, "if_sold_now_percent", nil),
		"entries_paused_by_edge_guard", "2026-12-17T10:00:00Z", "day_limit", pyjson.Obj("room_percent", 0.8),
		"open_positions", []any{pyjson.Obj("position_id", "p1", "exits", exits)},
	)
	said, err := TradingNow(overview, at)
	holds(t, text(t, said, err), `"entries_paused_by_edge_guard": "2026-12-17T10:00:00Z"`, `"day_limit": {"room_percent": 0.8}`, `"if_sold_now_percent": null`,
		`"exits": {"falls_to": {"percent": -15.0}, "stop_at_saxo": null, "saved_since": true}`)
	overview.Delete("day_limit")
	if said, err = TradingNow(overview, at); err != nil || said.Has("day_limit") {
		t.Errorf("orders not sized to the day's loss: %v, %v", said, err)
	}
}
