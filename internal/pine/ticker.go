package pine

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pytext"
)

// The providers of WATA's assets.
const (
	Capital   = "capital"   // the live feed's
	Dukascopy = "dukascopy" // the downloaded history's
	Saxo      = "saxo"      // the recorded turbos
)

// Asset is what a script runs on: an instrument of a provider.
type Asset struct{ Provider, Key string }

// String is the asset as WATA's addresses and messages name it, capital/US100.
func (a Asset) String() string { return a.Provider + "/" + a.Key }

// Ticker is an asset as a Pine script names it, with the bars it is read in: CAPITAL_US100, CAPITAL_US100.ASK.R60.
type Ticker struct {
	Asset
	Side  bars.Side
	Ticks int // range bars of so many ticks; 0 for bars of time
}

// feeds are the providers as a ticker names them, and what the key of one of their assets looks like.
var feeds = []struct {
	provider, prefix string
	key              *regexp.Regexp
}{
	{Capital, "CAPITAL_", epicPattern},
	{Dukascopy, "DUKASCOPY_", labelPattern},
	{Saxo, "SAXO_", regexp.MustCompile(`^[1-9][0-9]{0,9}\n?$`)},
}

// These patterns, and the others of this package that end with \n?$, take a line break after what they describe, as
// Python's $ does.
var (
	epicPattern  = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_.]{0,63}\n?$`)
	labelPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}\n?$`)
	askEnding    = regexp.MustCompile(`(?i)\.ASK\n?$`)
	rangeEnding  = regexp.MustCompile(`(?i)\.R([0-9]{1,6})\n?$`)
)

func (t Ticker) String() string {
	var text strings.Builder
	for _, feed := range feeds {
		if feed.provider == t.Provider {
			text.WriteString(feed.prefix)
		}
	}
	key := t.Key
	if t.Provider == Dukascopy {
		key = upper(key)
	}
	text.WriteString(key)
	if t.Side == bars.AskSide {
		text.WriteString(".ASK")
	}
	if t.Ticks != 0 {
		text.WriteString(".R" + strconv.Itoa(t.Ticks))
	}
	return text.String()
}

// ParseTicker reads a ticker as a script writes it: after an exchange or not (CAPITAL:CAPITAL_US100), its .ASK and its
// .R60 in any order. It is false of a text that names no asset WATA could hold.
func ParseTicker(text string) (Ticker, bool) {
	rest := pytext.Strip(text)
	rest = rest[strings.LastIndexByte(rest, ':')+1:]
	ticker := Ticker{Side: bars.BidSide}
	for {
		if ask := askEnding.FindStringIndex(rest); ask != nil && ticker.Side == bars.BidSide {
			ticker.Side, rest = bars.AskSide, rest[:ask[0]]
			continue
		}
		ranged := rangeEnding.FindStringSubmatchIndex(rest)
		if ranged == nil || ticker.Ticks != 0 {
			break
		}
		if ticker.Ticks, _ = strconv.Atoi(rest[ranged[2]:ranged[3]]); ticker.Ticks == 0 {
			return Ticker{}, false
		}
		rest = rest[:ranged[0]]
	}
	for _, feed := range feeds {
		if !strings.HasPrefix(upper(rest), feed.prefix) {
			continue
		}
		ticker.Provider, ticker.Key = feed.provider, string([]rune(rest)[len(feed.prefix):])
		switch feed.provider {
		case Capital:
			ticker.Key = upper(ticker.Key)
		case Dukascopy:
			ticker.Key = cases.Lower(language.Und).String(ticker.Key)
		}
		return ticker, feed.key.MatchString(ticker.Key)
	}
	return Ticker{}, false
}

// upper is text.upper(): the capitals of every character, two of them for ß.
func upper(text string) string { return cases.Upper(language.Und).String(text) }
