package rules

import (
	"errors"
	"fmt"
	"math"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

const (
	sizeToLossKey = "size_to_day_loss"
	overshootKey  = "stop_overshoot_percent"

	// MaxOvershoot is the widest allowance for a stop's sale, and DefaultOvershoot the one of who sets none.
	MaxOvershoot     = 20.0
	DefaultOvershoot = 2.0
)

// What fails an entry when not one turbo fits what the day may still lose: for the backtests' tallies, and by the name the
// journal and the messages have for it.
const (
	NoRoomToday = "day_limit"
	KindNoRoom  = "DayLimitReached"
)

// DayLimit keeps a day within the loss it is allowed (day_trading.max_day_loss_percent) by the size of its orders: each is
// small enough that its stop does not take the day past it (risk_management.size_to_day_loss; off unless true). Without
// it, that loss only refuses the entry after it: a day at -10 % still puts the whole account on its next trade, and ends far
// under.
//
// It counts on the account, in euros: what the account has now against what it had as the day began. What a sale loses
// beyond the stop and its allowance goes past the limit all the same: Saxo quotes a turbo about every 30 seconds, and one
// may be knocked out between two quotes.
type DayLimit struct {
	On        bool
	MaxLoss   pynum.Number // the day's, in percent of what the account had as it began: -14
	StopLoss  pynum.Number // a position's, in percent of the price paid: -8
	Overshoot float64      // how many points past its stop a position is expected to be sold
}

// DayLimitFrom reads the limit: its switch and its allowance from the risk_management rule's settings, the two losses as
// the entries and the exits are given them.
func DayLimitFrom(risk *pyjson.Object, maxLoss, stopLoss pynum.Number) DayLimit {
	limit := DayLimit{MaxLoss: maxLoss, StopLoss: stopLoss, Overshoot: DefaultOvershoot}
	limit.On, _ = risk.Get(sizeToLossKey).(bool)
	if points, is := pyjson.Number(risk.Get(overshootKey)); is {
		limit.Overshoot = points
	}
	return limit
}

// CheckDayLimit says why the limit's settings are not valid.
func CheckDayLimit(risk *pyjson.Object) error {
	if value := risk.Get(sizeToLossKey); value != nil {
		if _, is := value.(bool); !is {
			return errors.New(sizeToLossKey + " must be true or false")
		}
	}
	if value := risk.Get(overshootKey); value != nil {
		if x, is := pyjson.Number(value); !is || !(x >= 0 && x <= MaxOvershoot) {
			return fmt.Errorf("%s must be between 0 and %s", overshootKey, pynum.General(MaxOvershoot, 6))
		}
	}
	return nil
}

// Risk is the share of its price that a position is counted to lose, from 0 to 1: its stop, and the allowance past it.
func (l DayLimit) Risk() float64 {
	return min(1, (max(0, -l.StopLoss.Float())+l.Overshoot)/100)
}

// Left is what the day may still lose before its limit, for an account that is worth so much now and was worth opened as
// the day began: negative once it is past it.
func (l DayLimit) Left(worth, opened float64) float64 {
	return (worth - opened) - float64(opened*l.MaxLoss.Float()/100)
}

// Most is how many turbos may be bought at an ask for their stop to lose no more than what is left.
func (l DayLimit) Most(left, ask float64) int {
	if !(left > 0) { // nor when it is no number
		return 0
	}
	each := ask * l.Risk()
	if each <= 0 {
		return math.MaxInt32
	}
	// A hair more than what is left is what the binary writing of the two makes of an exact share.
	return int(min(math.MaxInt32, math.Floor(left/each+1e-9)))
}

// Share is the part of the account that the next order may use, from 0 to 1, whatever a turbo costs.
func (l DayLimit) Share(worth, opened float64) float64 {
	left, risk := l.Left(worth, opened), l.Risk()
	switch {
	case !(left > 0) || worth <= 0:
		return 0
	case risk <= 0:
		return 1
	}
	return min(1, left/(worth*risk))
}

// Smaller says that an order is smaller than what the funds would have paid for, given what the day may still lose.
func Smaller(held, paid int, left float64) string {
	return fmt.Sprintf("Held to the day's limit: %d turbos in the place of %d, %.2f more may be lost today", held, paid, left)
}

// NoRoom says why an entry buys nothing: not one turbo at an ask fits what is left.
func (l DayLimit) NoRoom(left, ask float64) string {
	return fmt.Sprintf("No room left under the day's limit (%s%%): %.2f more may be lost today, and one turbo at %s may lose %.2f "+
		"(its stop %s%%, and %s points for a late sale)", l.MaxLoss, max(0, left), pynum.Repr(ask), ask*l.Risk(), l.StopLoss,
		pynum.General(l.Overshoot, 6))
}
