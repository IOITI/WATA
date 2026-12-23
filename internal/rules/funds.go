package rules

import (
	"fmt"
	"math"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

const (
	retryPercentKey = "funds_retry_percent"
	retriesKey      = "funds_retries"

	defaultRetryPercent = 4.0
	defaultRetries      = 2
	maxRetryPercent     = 25.0
	maxRetries          = 3
)

// FundsRetry is how a purchase Saxo refuses for funds is sent again with fewer turbos: sized again Percent higher above
// the ask each time, Retries times at most (trade.config.buying_power.safety_margins).
//
// WATA sizes an order on the turbo's last quote, which Saxo sends about every 30 seconds, while Saxo checks the cash at
// its live price, a few percent dearer in a fast market.
type FundsRetry struct {
	Percent float64
	Retries int
}

// FundsRetryFrom reads it from trade.config.buying_power: 4 % and twice unless set; 0 for either turns it off.
func FundsRetryFrom(buyingPower *pyjson.Object) FundsRetry {
	margins, _ := buyingPower.Get("safety_margins").(*pyjson.Object)
	retry := FundsRetry{defaultRetryPercent, defaultRetries}
	if margins.Has(retryPercentKey) {
		retry.Percent, _ = pyjson.Number(margins.Get(retryPercentKey))
	}
	if margins.Has(retriesKey) {
		times, _ := pyjson.Number(margins.Get(retriesKey))
		retry.Retries = int(times)
	}
	return retry
}

// CheckFundsRetry says why the retry's settings in buying_power.safety_margins are not valid.
func CheckFundsRetry(margins *pyjson.Object) error {
	if percent := margins.Get(retryPercentKey); percent != nil {
		if x, is := pyjson.Number(percent); !is || !(x >= 0 && x <= maxRetryPercent) {
			return fmt.Errorf("%s must be between 0 and %s (0: an order refused for funds is not sent again)",
				retryPercentKey, pynum.General(maxRetryPercent, 6))
		}
	}
	if retries := margins.Get(retriesKey); retries != nil {
		if x, is := pyjson.Number(retries); !is || x != math.Trunc(x) || !(x >= 0 && x <= maxRetries) {
			return fmt.Errorf("%s must be a whole number from 0 to %d", retriesKey, maxRetries)
		}
	}
	return nil
}

// On says whether an order refused for funds is sent again.
func (r FundsRetry) On() bool { return r.Percent > 0 && r.Retries > 0 }

// Margin is how far above the ask, in percent, the order sent after so many refusals (1, 2...) is sized.
func (r FundsRetry) Margin(attempt int) float64 { return r.Percent * float64(attempt) }

// SizingAsk is the ask an order is sized on, marginPercent above the turbo's own: the ask itself at 0.
func SizingAsk(ask, marginPercent float64) float64 {
	if marginPercent == 0 {
		return ask
	}
	return ask * (1 + marginPercent/100)
}

// NextAmount is how many turbos the next attempt asks for: as sized, but always fewer than the order Saxo refused.
func NextAmount(previous, sized int) int { return max(0, min(sized, previous-1)) }
