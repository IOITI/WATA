package turbo

import "github.com/IOITI/wata/internal/pyjson"

// freshAfter is how many seconds after its opening a position first seen is taken to be quoted since its purchase.
const freshAfter = 120

// WaitForFreshQuote says whether a position just bought is judged from Saxo's next quote alone
// (trade.config.position_management.wait_for_fresh_quote): yes, unless the configuration says false.
func WaitForFreshQuote(positionManagement *pyjson.Object) bool {
	wait, is := positionManagement.Get("wait_for_fresh_quote").(bool)
	return wait || !is
}

// Fresh tells whether a position's quote is newer than its purchase, before the monitor judges it. One per position;
// the zero value has seen no quote.
//
// An order is filled at the live price, so the bid standing when a position appears is often older than its purchase:
// set against the price paid, it shows a gain or a loss that never was. On 19 October 2026 a stop was "hit at
// -8.47 %" on a bid 17 to 27 seconds older than the purchase, and the sale filled at +0.51 %. So a position first seen
// just after its opening is not judged until its bid changes. A quote that does not change says nothing new: waiting
// for it costs no information.
type Fresh struct {
	judged, waiting bool
	bid             float64 // the one it was first seen at
}

// Judged says whether the position may be judged on bid at now. opened is when it was bought, 0 when that is not known:
// it is then judged at once.
func (f *Fresh) Judged(bid, opened, now float64) bool {
	switch {
	case f.judged:
	case !f.waiting && (opened == 0 || now-opened >= freshAfter), f.waiting && bid != f.bid:
		f.judged, f.waiting = true, false
	case !f.waiting:
		f.waiting, f.bid = true, bid
	}
	return f.judged
}

// Waiting says whether its bid is still the one standing at its purchase.
func (f *Fresh) Waiting() bool { return f.waiting }
