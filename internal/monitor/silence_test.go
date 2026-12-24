package monitor

import (
	"strings"
	"testing"
	"time"
)

// A stream that brings nothing while positions are held is heard of once it has lasted a minute, once, and once again when
// it is over. A position WATA does not manage asks for no check.
func TestASilentStreamIsSaidOnceAndSoIsItsEnd(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.told(t.Context())
		watch := func(after time.Duration, said int) {
			t.Helper()
			time.Sleep(after)
			d.locked(func() { d.m.watchStream(t.Context()) })
			if all := d.Told("said"); len(all) != said {
				t.Fatalf("%d messages, not %d: %v", len(all), said, all)
			}
		}
		watch(14*time.Second, 0)
		if d.m.silentSince != 0 {
			t.Error("checked through REST before 15 s")
		}
		watch(time.Second, 0)
		if d.m.silentSince == 0 {
			t.Error("not checked through REST after 15 s")
		}
		watch(44*time.Second, 0)
		watch(time.Second, 1)
		watch(30*time.Second, 1)
		d.told(t.Context())
		watch(0, 2)
		if last := d.Told("said")[1]; !strings.Contains(last, "brings prices again") {
			t.Error(last)
		}
		watch(5*time.Second, 2)
	})
}

func TestAPositionWithoutARowAsksForNoCheckOfASilentStream(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		d.told(t.Context())
		d.floor.ended["5001"] = true // its row is closed, the stream still lists it
		time.Sleep(2 * time.Minute)
		d.locked(func() { d.m.watchStream(t.Context()) })
		if d.m.silentSince != 0 || len(d.Told("said")) != 0 {
			t.Error(d.Told("said"))
		}
	})
}
