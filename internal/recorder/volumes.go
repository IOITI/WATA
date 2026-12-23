package recorder

import (
	"math"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// volumeFields is what a subscription asks for to be told what was traded.
const volumeFields = "PriceInfoDetails"

// volumeIn is what Saxo counts as traded today on an instrument, in a row of its prices. Not every instrument has one: an
// index never does, and a turbo quoted by its issuer alone may not.
func volumeIn(row *pyjson.Object) (float64, bool) {
	said, _ := row.Get(volumeFields).(*pyjson.Object)
	volume, is := pyjson.Number(said.Get("Volume"))
	return volume, is && !math.IsInf(volume, 0) && !math.IsNaN(volume) && volume >= 0
}

// traded is a day's total, as it was received.
type traded struct {
	total float64
	at    time.Time
}

// volumes are the last totals of the instruments, and those that changed since they were last taken to be written. They
// are kept beside the bars, not in them: a turbo trades a few times a day, and its quote moves all day.
type volumes struct {
	totals  map[key]float64
	changed map[key]traded
}

// note takes a total as it is received. The first one of an instrument is a change.
func (v *volumes) note(of key, total float64, at time.Time) {
	if before, known := v.totals[of]; known && before == total {
		return
	}
	if v.totals == nil {
		v.totals = map[key]float64{}
	}
	if v.changed == nil {
		v.changed = map[key]traded{}
	}
	v.totals[of], v.changed[of] = total, traded{total, at}
}

// take gives the totals that changed and may be written, once; the others wait.
func (v *volumes) take(may func(key) bool) map[key]traded {
	taken := map[key]traded{}
	for of, change := range v.changed {
		if may(of) {
			taken[of] = change
			delete(v.changed, of)
		}
	}
	return taken
}

// giveBack takes back what could not be written, but for what changed again meanwhile.
func (v *volumes) giveBack(taken map[key]traded) {
	for of, change := range taken {
		if _, again := v.changed[of]; !again {
			v.changed[of] = change
		}
	}
}

// retain forgets the totals of what is no longer recorded: found again, theirs is new. What waits to be written stays.
func (v *volumes) retain(kept func(key) bool) {
	for of := range v.totals {
		if !kept(of) {
			delete(v.totals, of)
		}
	}
}
