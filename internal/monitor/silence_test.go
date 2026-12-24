package monitor

import (
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/postgres"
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
		d.floor.ended["5001"] = true                                               // its row is closed, the stream still lists it
		d.floor.adopted = []postgres.OpenPosition{{ID: "5999", Direction: "long"}} // and a row of one it does not list
		time.Sleep(2 * time.Minute)
		d.locked(func() { d.m.watchStream(t.Context()) })
		if d.m.silentSince != 0 || len(d.Told("said")) != 0 {
			t.Error(d.Told("said"))
		}
	})
}

// A position that Saxo holds and WATA has no row of gets one back after a minute when WATA bought it; one it did not buy is
// named once and left alone, however long it stays; and one Saxo says it is selling gets none.
func TestOnlyAPositionWataBoughtAndStillHoldsGetsARowBack(t *testing.T) {
	for _, c := range []struct {
		name             string
		ours             bool
		status           string
		adopted, foreign int
	}{{"bought by WATA", true, "Open", 1, 0}, {"not bought by WATA", false, "Open", 0, 1}, {"being sold", true, "Closing", 0, 0}} {
		led(t, 1, `[]`, func(t *testing.T, d *desk) {
			d.positions[0].List("row")[2] = c.ours
			d.positions[0].In("one").In("PositionBase").Set("Status", c.status)
			d.positions[0].List("row")[0] = nil // no row of it was ever written
			for range 10 {
				d.locked(func() { d.m.reconcile(t.Context()) })
				time.Sleep(30 * time.Second)
				d.m.sales.Wait(time.Minute)
			}
			named := 0
			for _, one := range d.Told("said") {
				if strings.Contains(one, "was not bought by WATA") {
					named++
				}
			}
			if got := len(d.Told("position")); got != c.adopted || named != c.foreign {
				t.Errorf("%s: %d rows made and left alone %d times: %v", c.name, got, named, d.Told("said"))
			}
		})
	}
}

// A minute is counted anew once a position had its row back: it is not adopted at the first look that misses it.
func TestAPositionLostAgainIsWaitedForAgain(t *testing.T) {
	led(t, 1, `[]`, func(t *testing.T, d *desk) {
		look := func() { d.locked(func() { d.m.reconcile(t.Context()) }) }
		d.floor.ended["5001"] = true
		look()
		time.Sleep(30 * time.Second)
		delete(d.floor.ended, "5001") // its row is there after all
		look()
		time.Sleep(time.Minute)
		d.floor.ended["5001"] = true
		look()
		if got := d.Told("position"); len(got) != 0 {
			t.Errorf("adopted at once: %v", got)
		}
	})
}
