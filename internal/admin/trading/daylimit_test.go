package trading

import (
	"context"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/health"
	"github.com/IOITI/wata/internal/pyjson"
)

func TestWhatMayStillBeLostIsTheTradersToSay(t *testing.T) {
	now := time.Now()
	room := pyjson.Obj("day_limit", pyjson.Obj("day", "2026-10-14", "result_percent", -10, "room_percent", 4, "next_order_percent", 44.4))
	unknown := pyjson.Obj("day_limit", pyjson.Obj("day", "2026-10-14", "result_percent", nil, "room_percent", nil, "next_order_percent", nil))
	for name, c := range map[string]struct {
		figures *pyjson.Object
		at      time.Time
		want    string
	}{
		"known":                   {room, now, `{"result_percent": -10, "room_percent": 4, "next_order_percent": 44.4}`},
		"the day's start unknown": {unknown, now, `{"result_percent": null, "room_percent": null, "next_order_percent": null}`},
		"not heard":               {room, now.Add(time.Hour), "null"},
		"not restarted since":     {pyjson.Obj("in_hand", nil), now, "null"},
	} {
		p := &Pages{Beats: func(context.Context) (map[string]health.Beat, error) {
			return map[string]health.Beat{"trader": {At: now, Figures: c.figures}}, nil
		}}
		found, err := p.dayLimit(t.Context(), c.at)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(pyjson.MustMarshal(found, pyjson.Style{})); got != c.want {
			t.Errorf("%s: %s", name, got)
		}
	}
}
