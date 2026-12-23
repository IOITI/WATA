package pine

import (
	"regexp"
	"strconv"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
)

// The two kinds of bars a script runs on.
const (
	TimeBars  = "time"
	RangeBars = "range"
)

const maxRangeTicks = 100_000

// Bars are what a script runs on: bars of time, or bars of a range, of so many ticks of the asset.
type Bars struct {
	Kind      string
	Timeframe string // of bars of time, as Pine names it: "5" for minutes, "45S" for seconds
	Ticks     int    // of bars of a range
}

// Label is the bars in a word: 5, 45S or R60.
func (b Bars) Label() string {
	if b.Kind == TimeBars {
		return b.Timeframe
	}
	return "R" + strconv.Itoa(b.Ticks)
}

// Object is the bars as rules.json has them.
func (b Bars) Object() *pyjson.Object {
	if b.Kind == TimeBars {
		return pyjson.Obj("type", b.Kind, "timeframe", b.Timeframe)
	}
	return pyjson.Obj("type", b.Kind, "ticks", b.Ticks)
}

// Series makes these bars of one side of an asset, a tick of a range being one unit of the last of its prices' decimals.
func (b Bars) Series(side bars.Side, decimals int) (bars.Series, error) {
	if b.Kind == TimeBars {
		seconds, _ := TimeframeSeconds(b.Timeframe)
		return bars.NewTimeBars(seconds, side)
	}
	return bars.NewRangeBars(int64(b.Ticks), decimals, side)
}

var timeframePattern = regexp.MustCompile(`^([1-9][0-9]{0,5})([Ss]?)$`)

// TimeframeSeconds is the length of a timeframe: "5" is 300 seconds, "45S" is 45. It is false of a text that is none, or
// of one WATA makes no bars of: they last from ten seconds to a day.
func TimeframeSeconds(timeframe string) (int64, bool) {
	found := timeframePattern.FindStringSubmatch(timeframe)
	if found == nil {
		return 0, false
	}
	seconds, _ := strconv.ParseInt(found[1], 10, 64)
	if found[2] == "" {
		seconds *= 60
	}
	return seconds, seconds >= bars.Seconds && seconds <= bars.LongestInterval
}

// TimeframeName is a length as Pine names it: whole minutes as a number, any other in seconds.
func TimeframeName(seconds int64) string {
	if seconds%60 == 0 {
		return strconv.FormatInt(seconds/60, 10)
	}
	return strconv.FormatInt(seconds, 10) + "S"
}
