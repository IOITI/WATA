package regimes

import (
	"math"

	"github.com/IOITI/wata/internal/pytime"
)

var newYork = pytime.MustZone("America/New_York")

// usSession is how long the US market is open, in minutes: six hours and a half.
const usSession = 390

// SessionParts are where a moment may stand against the US open, in order.
var SessionParts = []string{
	"Before the US open", "Hour before the US open", "US open, first hour", "US midday", "US afternoon", "After the US close",
}

// USOpen is the moment the US market opens on a day: 9:30 in New York.
func USOpen(day pytime.Date) int64 { return day.Localize(9, 30, 0, newYork).Unix() }

// MinutesAfterOpen are the whole minutes from a day's US open to a moment, negative before it.
func MinutesAfterOpen(moment float64, day pytime.Date) int {
	return int(math.Floor((moment - float64(USOpen(day))) / 60))
}

// SessionPart is where a moment stands against the US open, from its minutes after it.
func SessionPart(minutes int) string {
	for i, until := range [...]int{-60, 0, 60, 240, usSession} {
		if minutes < until {
			return SessionParts[i]
		}
	}
	return SessionParts[len(SessionParts)-1]
}
