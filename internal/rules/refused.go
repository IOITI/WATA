package rules

import (
	"fmt"
	"math"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/turbo"
)

// CloseOnRefusedEntry says whether an entry the trader refuses still sells the positions held the other way
// (trade.config.position_management.close_on_refused_entry): yes, unless the configuration says false.
//
// An entry taken sells the other side before it buys, and the engine sends only the entry of a bar that also raised the
// strategy's exit: that exit would be lost with an entry refused for WATA's own state. When it is the signal itself that
// is turned down (Entry.SignalStands), nothing is sold.
func CloseOnRefusedEntry(positionManagement *pyjson.Object) bool {
	closes, is := positionManagement.Get("close_on_refused_entry").(bool)
	return closes || !is
}

// SoldOtherSide is what the journal says of a refused entry that sold the positions of the other direction: the refusal,
// then the sales, and what could not be sold, "" for nothing.
func SoldOtherSide(reason string, side turbo.Direction, count int, unsold string) string {
	said := fmt.Sprintf("%s; closed %d %s position(s) the signal turned against", strings.TrimRight(reason, "."), count, side)
	if unsold != "" {
		said += ". " + unsold
	}
	return said
}

// OtherSideNotSold is what the journal says when the positions of the other direction could not even be tried.
func OtherSideNotSold(reason string, side turbo.Direction, problem string) string {
	return fmt.Sprintf("%s; the %s position the signal turned against could not be sold: %s", strings.TrimRight(reason, "."), side, problem)
}

// MaxRetryWait is the longest wait, in seconds, before the next try of a sale once its turbo is quoted again.
const MaxRetryWait = 15.0

// RetryAfter is how many seconds the monitor waits after a failed sale, given how many failed and how long ago it began
// to try: a second, twice as long each time; then, once a market may be closed or a turbo no longer quoted, a minute,
// and after an hour five. A weekend of tries every 15 seconds would be thousands of refused requests.
func RetryAfter(attempts int, age float64) float64 {
	switch {
	case age >= 3600:
		return 300
	case age >= 600:
		return 60
	}
	return min(MaxRetryWait, math.Ldexp(1, max(0, attempts-1)))
}
