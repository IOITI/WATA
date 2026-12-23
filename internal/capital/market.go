package capital

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// Tradeable is the status of a market that is open.
const Tradeable = "TRADEABLE"

// Market is an instrument as Capital.com describes it, whole or as one of a list. What it does not say is nil.
type Market struct {
	Epic                 string
	Status               *string // TRADEABLE, CLOSED...
	Name, Type, Currency *string
	Decimals             *int           // those of its prices
	OpeningHours         *pyjson.Object // as Capital.com gives them: ReadHours reads them
	Said                 *pyjson.Object // all that Capital.com said of it
}

// Market asks for an instrument's description: its name, its type, its opening hours, and the state of its market.
func (c *Client) Market(ctx context.Context, epic string) (Market, error) {
	answer, err := c.get(ctx, marketsPath+"/"+epic)
	if err != nil {
		return Market{}, err
	}
	said, _ := answer.(*pyjson.Object)
	return describe(said)
}

// Markets asks for the state of several markets at once, and gives those that Capital.com knows, by their epics.
func (c *Client) Markets(ctx context.Context, epics []string) (map[string]Market, error) {
	listed, err := c.list(ctx, "epics", strings.Join(epics, ","))
	if err != nil {
		return nil, err
	}
	markets := make(map[string]Market, len(epics))
	for _, epic := range epics {
		for _, market := range slices.Backward(listed) { // of one listed twice, the last counts
			if market.Epic != epic {
				continue
			}
			if market.Status, err = statusOf(market.Said); err != nil {
				return nil, err
			}
			markets[epic] = market
			break
		}
	}
	return markets, nil
}

// Search asks for the markets a term finds, such as "US Tech 100".
func (c *Client) Search(ctx context.Context, term string) ([]Market, error) {
	found, err := c.list(ctx, "searchTerm", term)
	if err != nil {
		return nil, err
	}
	for i := range found {
		if found[i].Status, err = statusOf(found[i].Said); err != nil {
			return nil, err
		}
	}
	return found, nil
}

// list gives the markets of an answer, whichever of two lists Capital.com puts them in, their states still to be read;
// those without an epic are left out.
func (c *Client) list(ctx context.Context, query ...string) ([]Market, error) {
	answer, err := c.get(ctx, marketsPath, query...)
	if err != nil {
		return nil, err
	}
	said, _ := answer.(*pyjson.Object)
	var markets []Market
	for _, name := range []string{"marketDetails", "markets"} {
		entries, err := listOf(said, name)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			epic, err := epicOf(entry)
			if err != nil {
				return nil, err
			}
			if epic != "" {
				markets = append(markets, Market{Epic: epic, Said: entry})
			}
		}
	}
	return markets, nil
}

// epicOf is what a market is called: beside the parts of its description in a list, and in one of them when it was asked
// for by itself. statusOf is the state of the market, found in the same way.
func epicOf(said *pyjson.Object) (string, error) {
	epic, err := eitherOf(said, "epic", "instrument")
	text, _ := epic.(string)
	return text, err
}

func statusOf(said *pyjson.Object) (*string, error) {
	status, err := eitherOf(said, "marketStatus", "snapshot")
	return textOf(status), err
}

// describe reads a whole description.
func describe(said *pyjson.Object) (Market, error) {
	instrument, err := partOf(said, "instrument")
	if err != nil {
		return Market{}, err
	}
	snapshot, err := partOf(said, "snapshot")
	if err != nil {
		return Market{}, err
	}
	m := Market{
		Name: textOf(instrument.Get("name")), Type: textOf(instrument.Get("type")), Currency: textOf(instrument.Get("currency")), Said: said,
	}
	m.Epic, _ = epicOf(said) // their one fault would be that of a part, which was read
	m.Status, _ = statusOf(said)
	m.OpeningHours = instrument.In("openingHours")
	if decimals, is := snapshot.Get("decimalPlacesFactor").(int64); is && decimals >= 0 && decimals <= 10 {
		m.Decimals = new(int(decimals))
	}
	return m, nil
}

// eitherOf is what is said of something beside the parts of a description, or else in one of them.
func eitherOf(said *pyjson.Object, name, part string) (any, error) {
	if value := said.Get(name); pyjson.Truthy(value) {
		return value, nil
	}
	within, err := partOf(said, part)
	return within.Get(name), err
}

func textOf(value any) *string {
	if text, is := value.(string); is {
		return &text
	}
	return nil
}

// partOf is a part of an answer that holds others, nil when it is not there. Anything else in its place is a fault, said in
// Python's words.
func partOf(said *pyjson.Object, name string) (*pyjson.Object, error) {
	value := said.Get(name)
	if !pyjson.Truthy(value) {
		return nil, nil
	}
	part, is := value.(*pyjson.Object)
	if !is {
		return nil, &config.Crash{Kind: "AttributeError", Said: "'" + pyjson.TypeName(value) + "' object has no attribute 'get'"}
	}
	return part, nil
}

// listOf are the objects of a list in an answer, none when it is not there.
func listOf(said *pyjson.Object, name string) ([]*pyjson.Object, error) {
	value := said.Get(name)
	if _, is := pyjson.Number(value); is && pyjson.Truthy(value) || value == true {
		return nil, errors.New("'" + pyjson.TypeName(value) + "' object is not iterable")
	}
	items, _ := value.([]any)
	var objects []*pyjson.Object
	for _, item := range items {
		if object, is := item.(*pyjson.Object); is {
			objects = append(objects, object)
		}
	}
	return objects, nil
}

// Candle is a minute of an instrument as Capital.com gives it, with the volume it counts. What it does not give is
// bars.Missing.
type Candle struct {
	At       time.Time
	Bid, Ask bars.OHLC
	Volume   float64
}

// mostPrices is how many past values one request gives at most.
const mostPrices = 1000

// Minutes asks for the candles of the minutes from one moment to another, both of them in, and gives them oldest first:
// so many at most.
func (c *Client) Minutes(ctx context.Context, epic string, from, to time.Time, most int) ([]Candle, error) {
	const inUTC = "2006-01-02T15:04:05"
	answer, err := c.get(ctx, pricesPath+"/"+epic, "resolution", "MINUTE",
		"from", from.UTC().Format(inUTC), "to", to.UTC().Format(inUTC), "max", strconv.Itoa(min(most, mostPrices)))
	if err != nil {
		return nil, err
	}
	said, _ := answer.(*pyjson.Object)
	items, err := listOf(said, "prices")
	if err != nil {
		return nil, err
	}
	var candles []Candle
	for _, item := range items {
		if candle, is := readCandle(item); is {
			candles = append(candles, candle)
		}
	}
	slices.SortStableFunc(candles, func(a, b Candle) int { return a.At.Compare(b.At) })
	return candles, nil
}

// readCandle reads one, which must say its time in UTC.
func readCandle(item *pyjson.Object) (Candle, bool) {
	stamp, is := item.Get("snapshotTimeUTC").(string)
	if !is {
		return Candle{}, false
	}
	at, _, err := pytime.Parse(strings.TrimSuffix(stamp, "Z"))
	if err != nil {
		return Candle{}, false
	}
	price := func(name, side string) float64 {
		return numberOr(item.In(name).Get(side), bars.Missing())
	}
	side := func(name string) bars.OHLC {
		return bars.OHLC{
			Open: price("openPrice", name), High: price("highPrice", name), Low: price("lowPrice", name), Close: price("closePrice", name),
		}
	}
	return Candle{
		At:  time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), at.Nanosecond(), time.UTC),
		Bid: side("bid"), Ask: side("ask"), Volume: numberOr(item.Get("lastTradedVolume"), bars.Missing()),
	}, true
}

// numberOr is a value that is a number, or another in its place.
func numberOr(value any, otherwise float64) float64 {
	x, is := pyjson.Number(value)
	if !is || math.IsInf(x, 0) || math.IsNaN(x) {
		return otherwise
	}
	return x
}
