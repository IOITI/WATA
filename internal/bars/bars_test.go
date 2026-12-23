package bars

import (
	"math"
	"slices"
	"testing"
	"time"
)

// t0 is 12 October 2026, 08:00:00 UTC: the start of ten seconds.
const t0 = 1_791_792_000

func after(seconds float64) time.Time {
	return time.Unix(t0, 0).Add(time.Duration(seconds * float64(time.Second)))
}

// barOf is the bar of an instrument in a bucket, nil when it has none.
func barOf(bucket Bucket[string], key string) *Bar[string] {
	if i := slices.IndexFunc(bucket.Bars, func(bar Bar[string]) bool { return bar.Key == key }); i >= 0 {
		return &bucket.Bars[i]
	}
	return nil
}

func TestABarHoldsTheFirstHighestLowestAndLastOfItsTenSeconds(t *testing.T) {
	var b Builder[string]
	b.Quoted("a", Quote{Bid: 10, Ask: 10.1}, after(1))
	b.Quoted("a", Quote{Bid: 10.4, Ask: 10.5}, after(3))
	b.Quoted("a", Quote{Bid: 9.8, Ask: 9.9}, after(6))
	b.Quoted("a", Quote{Bid: 10.1, Ask: 10.2}, after(9))
	closed := b.CloseUntil(after(10))
	if len(closed) != 1 || closed[0].Start != t0 || !closed[0].FeedOK || closed[0].Instruments != 1 {
		t.Fatalf("closed %+v", closed)
	}
	want := Bar[string]{Key: "a", Start: t0, Bid: OHLC{10, 10.4, 9.8, 10.1}, Ask: OHLC{10.1, 10.5, 9.9, 10.2}, Updates: 4}
	if bar := barOf(closed[0], "a"); bar == nil || *bar != want {
		t.Errorf("the bar is %+v, not %+v", bar, want)
	}
}

func TestABarOpensOnTheQuoteThatWasStandingWhenItBegan(t *testing.T) {
	var b Builder[string]
	b.Quoted("a", Quote{Bid: 10, Ask: 10.1}, after(8))
	b.Quoted("a", Quote{Bid: 10.6, Ask: 10.7}, after(14))
	closed := b.CloseUntil(after(20))
	// It was at 10 from :10 to :14.
	if bar := barOf(closed[1], "a"); bar.Bid != (OHLC{10, 10.6, 10, 10.6}) || bar.Updates != 1 {
		t.Errorf("the second bar is %+v", bar)
	}
}

func TestAKnockedOutTurboKeepsItsLastBarAndGetsNoMore(t *testing.T) {
	var b Builder[string]
	b.Quoted("a", Quote{Bid: 1.2, Ask: 1.25}, after(1))
	b.Quoted("a", Quote{Bid: 0.4, Ask: 0.45}, after(4))
	b.Unquoted("a", after(6))
	b.Quoted("b", Quote{Bid: 5, Ask: 5.1}, after(7))
	closed := b.CloseUntil(after(20))
	if bar := barOf(closed[0], "a"); bar.Bid != (OHLC{1.2, 1.2, 0.4, 0.4}) {
		t.Errorf("its last bar is %+v", bar)
	}
	if barOf(closed[1], "a") != nil || closed[1].Instruments != 1 {
		t.Errorf("it still has a bar: %+v", closed[1])
	}
}

func TestNothingIsCarriedForwardOnceTheFeedHasBeenSilentTooLong(t *testing.T) {
	var b Builder[string]
	b.Quoted("a", Quote{Bid: 10, Ask: 10.1}, after(1))
	var bars []int
	var heard []bool
	for _, bucket := range b.CloseUntil(after(60)) {
		bars, heard = append(bars, len(bucket.Bars)), append(heard, bucket.FeedOK)
	}
	// The quote came at :01 and is believed for thirty seconds: through the bucket that ends at :30.
	if !slices.Equal(bars, []int{1, 1, 1, 0, 0, 0}) || !slices.Equal(heard, []bool{true, true, true, false, false, false}) {
		t.Errorf("%v bars, the feed heard %v", bars, heard)
	}
}

func TestALateWriterDoesNotMixTheNextTenSecondsIntoThoseItCloses(t *testing.T) {
	var b Builder[string]
	b.Quoted("a", Quote{Bid: 10, Ask: 10.1}, after(1))
	// The writer runs a moment after the boundary, and a quote of the new bucket got in first.
	b.Quoted("a", Quote{Bid: 11, Ask: 11.1}, after(10.01))
	closed := b.CloseUntil(after(10.05))
	if len(closed) != 1 || barOf(closed[0], "a").Bid != flat(10) {
		t.Fatalf("closed %+v", closed)
	}
	if next := b.CloseUntil(after(20)); barOf(next[0], "a").Bid != (OHLC{10, 11, 10, 11}) {
		t.Errorf("then %+v", next)
	}
	if again := b.CloseUntil(after(20)); len(again) != 0 {
		t.Errorf("handed over twice: %+v", again)
	}
}

func TestALongStallIsLeftOutInsteadOfBeingClosedTenSecondsAtATime(t *testing.T) {
	var b Builder[string]
	b.Quoted("a", Quote{Bid: 10, Ask: 10.1}, after(1))
	closed := b.CloseUntil(after((mostToCatchUp+50)*Seconds + 1))
	if len(closed) != 1 || closed[0].Start != t0 || b.Skipped() != mostToCatchUp+49 {
		t.Errorf("closed %+v, and %d left out", closed, b.Skipped())
	}
}

func TestAPriceThatIsNoNumberIsNotOneThatIsMissing(t *testing.T) {
	if !IsMissing(Missing()) || IsMissing(math.NaN()) || IsMissing(0) {
		t.Error("a price is missing when it is Missing, and then only")
	}
	nobody := Quote{Bid: 8, Ask: Missing()}
	if !nobody.Equal(Quote{Bid: 8, Ask: Missing()}) || nobody.Equal(Quote{Bid: 8, Ask: math.NaN()}) {
		t.Error("two quotes without an ask are the same one")
	}
}

func TestRowsAreCutByTheirTimes(t *testing.T) {
	var rows Rows
	rows.Grow(6)
	for i := range 6 {
		rows.Add(t0+int64(i)*Seconds, flat(float64(i)), flat(float64(i)+0.5), int64(i))
	}
	if rows.From(t0-1) != 0 || rows.From(t0+10) != 1 || rows.From(t0+11) != 2 || rows.From(t0+60) != 6 {
		t.Error("the first row at or after a moment is not found")
	}
	cut := rows.Between(t0+10, t0+30)
	if cut.Len() != 2 || cut.Bid.Close[0] != 1 || cut.Of(AskSide).Open[1] != 2.5 || cut.Updates[1] != 2 {
		t.Errorf("between :10 and :30 there is %+v", cut)
	}
	if nothing := rows.Between(t0+30, t0+10); nothing.Len() != 0 {
		t.Errorf("a time that ends before it begins holds %+v", nothing)
	}
	// What is added to a cut never reaches the rows it was cut from.
	cut.Append(rows.Slice(5, 6))
	if cut.Len() != 3 || cut.Start[2] != t0+50 || rows.Start[3] != t0+30 || rows.Ask.Low[3] != 3.5 {
		t.Errorf("the rows are %+v once %+v was added to", rows, cut)
	}
}
