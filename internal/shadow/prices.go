package shadow

import (
	"context"
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/postgres"
)

// The two price recorders follow Saxo each on a stream of its own: their bars are compared ten seconds by ten seconds,
// where both lived through them. Saxo tells each stream when it likes, so that inside ten seconds the two may be told
// other prices on the way to the same one.

type priceKey struct {
	asset string
	uic   int64
	start int64
}

func pricesOf(rows []postgres.RecorderBar) map[priceKey]postgres.RecorderBar {
	found := make(map[priceKey]postgres.RecorderBar, len(rows))
	for _, row := range rows {
		found[priceKey{row.AssetType, row.UIC, row.Start.Unix()}] = row
	}
	return found
}

func ofPriceBar(b postgres.RecorderBar) (bid, ask [4]float64) {
	return [4]float64{b.BidOpen, b.BidHigh, b.BidLow, b.BidClose}, [4]float64{kept(b.AskOpen), kept(b.AskHigh), kept(b.AskLow), kept(b.AskClose)}
}

// closes are where a bar's prices stood at its end, in words so that no ask compares as itself.
func closes(b postgres.RecorderBar) string { return fmt.Sprint(b.BidClose, kept(b.AskClose)) }

func wordsOf(b postgres.RecorderBar) string {
	bid, ask := ofPriceBar(b)
	side := func(p [4]float64) string {
		if bars.IsMissing(p[0]) {
			return "none"
		}
		return fmt.Sprintf("%v %v %v %v", p[0], p[1], p[2], p[3])
	}
	return "bid " + side(bid) + ", ask " + side(ask)
}

// atTheEdge says that two closes differ because a new price fell in these ten seconds for one and in the next for the
// other: one has already what both have next, and the other still what it had before.
func atTheEdge(live, mine map[priceKey]postgres.RecorderBar, key priceKey) bool {
	at := func(side map[priceKey]postgres.RecorderBar, start int64) string {
		bar, is := side[priceKey{key.asset, key.uic, start}]
		if !is {
			return ""
		}
		return closes(bar)
	}
	next := at(live, key.start+bars.Seconds)
	if next == "" || next != at(mine, key.start+bars.Seconds) {
		return false
	}
	before := key.start - bars.Seconds
	return at(live, key.start) == next && at(mine, key.start) == at(mine, before) ||
		at(mine, key.start) == next && at(live, key.start) == at(live, before)
}

func comparePrices(ctx context.Context, records Records, role Role, from, to time.Time) (Comparison, error) {
	var none Comparison
	read := func(schema string) (map[priceKey]postgres.RecorderBar, map[int64]bool, []postgres.RecorderBar, error) {
		rows, err := records.ShadowPriceBars(ctx, schema, from, to)
		if err != nil {
			return nil, nil, nil, err
		}
		times, err := records.ShadowPriceTimes(ctx, schema, from, to)
		if err != nil {
			return nil, nil, nil, err
		}
		lived := make(map[int64]bool, len(times))
		for _, at := range times {
			lived[at.Unix()] = true
		}
		return pricesOf(rows), lived, rows, nil
	}
	live, liveLived, liveRows, err := read("public")
	if err != nil {
		return none, err
	}
	mine, mineLived, mineRows, err := read(role.Schema())
	if err != nil {
		return none, err
	}
	followed := map[priceKey]bool{} // the instruments the shadow recorded at all
	for _, row := range mineRows {
		followed[priceKey{asset: row.AssetType, uic: row.UIC}] = true
	}
	livesBoth := func(start int64) bool { return liveLived[start] && mineLived[start] }
	var c Comparison
	for _, row := range liveRows {
		key := priceKey{row.AssetType, row.UIC, row.Start.Unix()}
		if !livesBoth(key.start) {
			continue
		}
		other, is := mine[key]
		what := fmt.Sprintf("%s %d bar", key.asset, key.uic)
		at := time.Unix(key.start, 0).UTC()
		switch {
		case !followed[priceKey{asset: key.asset, uic: key.uic}]:
			c.not("an instrument the live recorder alone recorded")
		case !is:
			c.differ(at, what, wordsOf(row), "no bar")
		case wordsOf(row) == wordsOf(other):
			c.same()
		case closes(row) == closes(other):
			c.not("Saxo told each stream another way to the same closing prices inside the ten seconds")
		default:
			if atTheEdge(live, mine, key) {
				c.not("a price that came at the edge of ten seconds, the two agreeing in the next")
				continue
			}
			c.differ(at, what, wordsOf(row), wordsOf(other))
		}
	}
	liveFollowed := map[priceKey]bool{}
	for _, row := range liveRows {
		liveFollowed[priceKey{asset: row.AssetType, uic: row.UIC}] = true
	}
	for _, row := range mineRows {
		key := priceKey{row.AssetType, row.UIC, row.Start.Unix()}
		if _, is := live[key]; is || !livesBoth(key.start) {
			continue
		}
		if !liveFollowed[priceKey{asset: key.asset, uic: key.uic}] {
			c.not("an instrument the shadow alone recorded")
			continue
		}
		c.differ(time.Unix(key.start, 0).UTC(), fmt.Sprintf("%s %d bar", key.asset, key.uic), "no bar", wordsOf(row))
	}
	return c, nil
}
