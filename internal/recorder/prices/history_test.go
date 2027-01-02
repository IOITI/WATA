package prices

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
)

// saturday is when the made-up turbos are asked about.
var saturday = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

// allOfThem is a Saxo that gives a bid and an ask of every turbo there ever was.
func allOfThem(_ *issue, set string) (string, error) {
	if set == bidAndAsk {
		return "both", nil
	}
	return "single", nil
}

// sparse is a Saxo that lacks all but three minutes of an hour, for the tests that do not look at each.
func sparse(minute time.Time) bool { return minute.Minute()%20 != 0 }

func (w *world) historian(kept *[]string) *historian {
	return &historian{
		saxo: w, wata: w, account: account, exchange: "CATS_SAXO", index: "us100", underlying: fmt.Sprint(indexUIC), least: 4, most: 15, now: saturday, every: 2 * time.Second,
		closed: func(time.Time) bool { return true }, tell: func(string, ...any) {},
		keep: func(line string) error { *kept = append(*kept, line); return nil },
	}
}

// looked is a whole run in a made-up world: what was found, and the answers that were kept.
func (w *world) looked(days ...string) (told *findings, kept []string) {
	w.t.Helper()
	synctest.Test(w.t, func(t *testing.T) {
		h, asked := w.historian(&kept), &lookback{others: []string{"DAX", "NVIDIA", "Nothing"}}
		for _, day := range days {
			asked.days = append(asked.days, dateOf(t, day))
		}
		told = &findings{index: h.index, underlying: h.underlying, writtenTo: "run.jsonl.gz"}
		var err error
		if told.all, told.fatesKnown, err = h.recorded(t.Context(), "US100"); err != nil {
			t.Fatal(err)
		}
		if err := h.look(t.Context(), asked, told); err != nil {
			t.Error(err)
		}
	})
	if told.questions != len(w.asked) || told.questions != len(kept) {
		w.t.Errorf("%d questions told, %d asked and %d answers kept", told.questions, len(w.asked), len(kept))
	}
	return told, kept
}

// says compares the lines of a part of the report, from its title to the next empty line.
func says(t *testing.T, told *findings, title, want string) {
	t.Helper()
	_, from, _ := strings.Cut(told.report(), "\n"+title+"\n")
	part, _, _ := strings.Cut(from, "\n\n")
	if want = strings.Trim(want, "\n"); part != want {
		t.Errorf("%s:\n%s\nand not\n%s", title, part, want)
	}
}

func TestTheWholeRunIsTold(t *testing.T) {
	w := &world{t: t, past: allOfThem, page: 9, lacks: func(minute time.Time) bool { return minute.Minute() == 7 }}
	told, _ := w.looked("2026-10-26", "2026-12-18", "2026-12-16")
	if first, _, _ := strings.Cut(told.report(), "\n"); first != "The past prices that Saxo still gives of the turbos of us100: 82 questions in 2m42s. Times are those of Paris." {
		t.Error(first)
	}
	says(t, told, "In short", `
    Past prices: a bid and an ask each minute, not late (MiniFuture, WarrantOpenEndKnockOut).
    Turbos near the money: 4 of 4 have them, back to 2026-11-23 for the longest and 2026-12-18 for the shortest.
    Turbos far from the money: 4 of 4 have them, back to 2026-10-23 for the longest and 2026-11-10 for the shortest.
    Turbos issued last: 3 of 3 have them, back to 2026-10-23 for the longest and 2026-12-15 for the shortest.
    Turbos knocked out in December 2026: 3 of 3 have them, back to 2026-12-15 for the longest and 2026-12-18 for the shortest.
    Turbos knocked out in November 2026: 3 of 3 have them, back to 2026-10-26 for the longest and 2026-11-10 for the shortest.
    Turbos knocked out in October 2026: 2 of 2 have them, back to 2026-10-23.
    Turbos no longer followed: 2 of 2 have them, back to 2026-10-23.
    Beside what WATA recorded (8 turbos compared of 8): the bids are 0% apart at the median, and 0% for the worst.
    The spread there: 0.386% by Saxo's past prices, and 0.386% by WATA's.
    Missing there: 112 of the 6720 minutes in which WATA had a new quote. The two clocks agree for 8 of 8.
    A search of the turbos of us100 lists 7 long and 4 short, and 10 and 7 with those that cannot be traded: 5 of the 8 knocked out, 1 of the 2 no longer followed.
    A search that names no underlying lists every turbo: 20, of 3 underlyings.
    DAX: 3 long and 3 short turbos of Germany 40; past prices: a bid and an ask each minute.
    NVIDIA: 1 long and 1 short turbos of NVIDIA; past prices: a bid and an ask each minute.
    Nothing: no turbo found.`)
	says(t, told, "What Saxo says of a turbo", `
    In a search: CurrencyCode = EUR; Description = NASDAQ 100 TurboXL Long 24800.0 Saxo
        and AssetType, ExchangeId, Identifier, SummaryType
    In its details: CurrencyCode = EUR; Description = NASDAQ 100 TurboXL Long 24800.0 Saxo; RelatedInstruments.AssetType = StockIndex; RelatedInstruments.Uic = 1909050
        and AssetType, Uic, TickSize
    In its quote: InstrumentPriceDetails.StrikePrice = 24800.0; InstrumentPriceDetails.Ratio = 0.01
        and AssetType, Uic, Quote.Bid, Quote.Ask, Quote.MarketState`)
	says(t, told, "The turbos of a search that names no underlying", `
    20 turbos in 3 pages, 1 with a name of another form
    NASDAQ 100: 7 long and 4 short, levels from 20000.0 to 28000.0, in EUR, by Saxo, MiniFuture and WarrantOpenEndKnockOut
    Germany 40: 3 long and 3 short, levels from 180.5 to 202.5, in EUR, by Saxo, WarrantOpenEndKnockOut
    NVIDIA: 1 long and 1 short, levels from 180.5 to 200.5, in EUR, by Saxo, WarrantOpenEndKnockOut`)
	says(t, told, "Other underlyings", `
    DAX: 0 turbos found by this name
        Germany 40: 3 long and 3 short, levels from 180.5 to 202.5, in EUR, by Saxo, WarrantOpenEndKnockOut
        CfdOnIndex 4910, Germany 40 (DAX) (CFD, in EUR): 6 turbos by this number; no price for this account (NoAccess, market Closed)
        past prices of Germany 40 TurboXL Long 182.5 Saxo: a bid and an ask, not late, up to 2026-12-18 21:59, and Saxo says from 2026-12-15 08:00
    NVIDIA: 2 turbos found by this name
        NVIDIA: 1 long and 1 short, levels from 180.5 to 200.5, in EUR, by Saxo, WarrantOpenEndKnockOut
        Stock 211, NVIDIA Corp. (NASDAQ, in USD): 2 turbos by this number; a price for this account (OldIndicative, market Closed)
        past prices of NVIDIA TurboXL Long 180.5 Saxo: a bid and an ask, not late, up to 2026-12-18 21:59, and Saxo says from 2026-12-15 08:00
    Nothing: 0 turbos found by this name`)
	whole := told.report()
	for _, line := range []string{
		`
    near the money: NASDAQ 100 TurboXL Long 24800.0 Saxo (UIC 6, WarrantOpenEndKnockOut), recorded from 2026-12-18 to 2026-12-18
        a bid and an ask, not late, from 2026-12-18 14:00 to 2026-12-18 21:59, version 1006
        fields BidAsk: CloseAsk, CloseBid, HighAsk, HighBid, LowAsk, LowBid, OpenAsk, OpenBid, Time
        fields Default: Close, High, Low, Open, Time, Volume
        fields LastTraded: Close, High, Low, Open, Time, Volume
`, `
    knocked out in November 2026: NASDAQ 100 TurboXL Long 24350.0 Saxo (UIC 15, WarrantOpenEndKnockOut), recorded from 2026-11-10 to 2026-11-23, out on 2026-11-23
        a bid and an ask, not late, from 2026-11-10 20:00 to 2026-11-23 09:39, version 1015; Saxo no longer says how it is traded
`, `
    2026-12-16: of the turbos whose past prices Saxo gives, WATA recorded none at a price the trader buys at.
`, `
    2026-12-18  NASDAQ 100 TurboXL Long 24650.0 Saxo: 826 minutes from Saxo and 840 from WATA, 826 in common; WATA alone had a new quote in 14, and an old one in 0
        apart, at the median, at p90 and at most: the bid at a minute's end 0%, 0%, 0% (0 cents), its highest 0%, 0%, 0%, its lowest 0%, 0%, 0%, the ask at a minute's start 0%, 0%, 0%
        from the bid to the ask: 0.44%, 1.575%, 3.795% for Saxo, 0.44%, 1.575%, 3.795% for WATA
        clocks: the nearest at the same minute, 0% apart on average
`, "\n\nEvery answer: run.jsonl.gz",
	} {
		if !strings.Contains(whole, line) {
			t.Errorf("no such lines: %s", line)
		}
	}
}

func TestWhatBecameOfEachTurboIsKnown(t *testing.T) {
	fates := func(w *world, epic string, now time.Time) (map[int64]string, bool) {
		h := w.historian(nil)
		h.now = now
		all, known, err := h.recorded(t.Context(), epic)
		if err != nil {
			t.Fatal(err)
		}
		became := map[int64]string{}
		for _, one := range all {
			if want := issues[one.UIC-1]; one.first.String() != want.first || one.last.String() != want.last {
				t.Errorf("%s: recorded from %s to %s", want.what, one.first, one.last)
			}
			became[one.UIC] = string(one.fate)
			if one.fate == knockedOut {
				became[one.UIC] += " " + one.out.String()
			}
		}
		return became, known
	}
	became, known := fates(&world{t: t}, "US100", saturday)
	if !known || len(became) != len(issues) {
		t.Errorf("%d turbos of %d, their index known: %t", len(became), len(issues), known)
	}
	for _, one := range issues {
		want := "still followed"
		switch one.what {
		case "out on the last day", "out after the last quote":
			want = "knocked out 2026-12-18"
		case "out in November":
			want = "knocked out 2026-11-23"
		case "out on a later day":
			want = "knocked out 2026-11-10"
		case "out in October":
			want = "knocked out 2026-10-26"
		case "let go":
			want = "no longer followed"
		}
		if became[one.uic] != want {
			t.Errorf("%d, %s: %s", one.uic, one.what, became[one.uic])
		}
	}
	// That of the last evening's knock-out came after the turbos' last quotes: it is not known at 22:00.
	if evening, _ := fates(&world{t: t}, "US100", time.Date(2026, 12, 18, 21, 5, 0, 0, time.UTC)); evening[6] != "still followed" || evening[12] != "knocked out 2026-12-18" {
		t.Errorf("that evening: %v", evening)
	}
	for name, unheard := range map[string]func() (map[int64]string, bool){
		"no index recorded": func() (map[int64]string, bool) { return fates(&world{t: t, deaf: true}, "US100", saturday) },
		"no feed":           func() (map[int64]string, bool) { return fates(&world{t: t}, "", saturday) },
	} {
		became, known := unheard()
		if known || became[6] != "still followed" || became[12] != "no longer followed" || became[15] != "no longer followed" {
			t.Errorf("%s: known %t, %v", name, known, became)
		}
	}
}

// TestADayWithoutQuotesKeepsWhatItsSearchGave: on a weekend the recorder names the turbos that Saxo still lists, and has no quote
// of theirs.
func TestADayWithoutQuotesKeepsWhatItsSearchGave(t *testing.T) {
	last := issues[0].last
	t.Cleanup(func() { issues[0].last = last })
	issues[0].last = "2026-12-19"
	h := (&world{t: t}).historian(nil)
	all, _, err := h.recorded(t.Context(), "US100")
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range all {
		if live := one.UIC == 1; live != (one.fate == stillFollowed) {
			t.Errorf("%d: %s", one.UIC, one.fate)
		}
	}
}

func TestTurbosOfEachKindAreChosen(t *testing.T) {
	var kept []string
	all, _, err := (&world{t: t}).historian(&kept).recorded(t.Context(), "US100")
	if err != nil {
		t.Fatal(err)
	}
	why := map[string][]int64{}
	for _, one := range pick(all) {
		why[one.why] = append(why[one.why], one.UIC)
	}
	want := map[string][]int64{
		"near the money": {6, 1, 7, 8}, "far from the money": {11, 5, 10, 9}, "issued last": {2, 3, 4}, "knocked out in December 2026": {12, 13, 14},
		"knocked out in November 2026": {15, 16, 19}, "knocked out in October 2026": {17, 18}, "no longer followed": {20, 21},
	}
	if !maps.EqualFunc(why, want, slices.Equal) {
		t.Errorf("%v\nand not\n%v", why, want)
	}
	if none := pick(nil); none != nil {
		t.Errorf("of none: %v", none)
	}
	if got := fmt.Sprint(spaced([]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, 4), spaced([]int{1, 2}, 4)); got != "[0 3 6 9] [1 2]" {
		t.Error(got)
	}
}

// TestWithoutABidAndAnAskLittleMoreIsAsked: there would be nothing to test a strategy on.
func TestWithoutABidAndAnAskLittleMoreIsAsked(t *testing.T) {
	for name, c := range map[string]struct {
		past func(one *issue, set string) (string, error)
		says string
		each string // what is said of the first
	}{
		"nothing":        {func(*issue, string) (string, error) { return "", nil }, "none.", "no minute, version 1006"},
		"refused":        {func(*issue, string) (string, error) { return "", refusal(404) }, `none, refused with 404 {"ErrorCode":"NotFound","Message":"No data for this instrument"}.`, `refused: 404 {"ErrorCode":"NotFound","Message":"No data for this instrument"}`},
		"one price":      {func(*issue, string) (string, error) { return "single", nil }, "one price each minute, without a bid and an ask.", "one price alone, not late, from 2026-12-18 14:00"},
		"prices of zero": {func(*issue, string) (string, error) { return "zero", nil }, "none.", "without a price, not late, from 2026-12-18 14:00"},
	} {
		t.Run(name, func(t *testing.T) {
			w := &world{t: t, past: c.past, lacks: sparse}
			told, _ := w.looked("2026-12-18")
			asked := map[string]bool{}
			for _, one := range w.asked {
				if what, query, _ := strings.Cut(one, " "); what == "chart" {
					asked[objectOf(t, query).Text("AssetType")+" "+fmt.Sprint(objectOf(t, query).Get("Uic"))] = true
				}
			}
			// The four near the money, the only MiniFuture, and one of each of the two other underlyings.
			if want := []string{"MiniFuture 11", "WarrantOpenEndKnockOut 1", "WarrantOpenEndKnockOut 502", "WarrantOpenEndKnockOut 510", "WarrantOpenEndKnockOut 6", "WarrantOpenEndKnockOut 7",
				"WarrantOpenEndKnockOut 8"}; !slices.Equal(slices.Sorted(maps.Keys(asked)), want) {
				t.Errorf("asked about %v", slices.Sorted(maps.Keys(asked)))
			}
			report := told.report()
			if !strings.Contains(report, "\n    Past prices: "+c.says+"\n    Turbos near the money: 0 of 4 have them.\n    Turbos far from the money: 0 of 1 have them.\n    A search of the turbos of us100 lists 7 long") ||
				!strings.Contains(report, "\n        "+c.each) || strings.Contains(report, "Beside what WATA recorded") {
				t.Error(report)
			}
		})
	}
}

func TestTurbosThatSaxoForgotAreNotCompared(t *testing.T) {
	w := &world{t: t, lacks: sparse, past: func(one *issue, set string) (string, error) {
		if !strings.HasPrefix(one.what, "live") {
			return "", refusal(404)
		}
		return allOfThem(one, set)
	}}
	told, _ := w.looked("2026-10-26", "2026-11-23")
	var compared []string
	for _, one := range told.beside {
		compared = append(compared, fmt.Sprintf("%s %d", one.day, one.UIC))
	}
	if got := strings.Join(compared, ", "); got != "2026-10-26 4, 2026-11-23 3, 2026-11-23 4, 2026-11-23 8, 2026-11-23 9" {
		t.Errorf("compared: %s", got)
	}
	report := told.report()
	for _, line := range []string{"Turbos near the money: 4 of 4 have them", "Turbos knocked out in December 2026: 0 of 3 have them.", "Turbos knocked out in October 2026: 0 of 2 have them.",
		"Turbos no longer followed: 0 of 2 have them.", "out on 2026-11-23\n        refused: 404 {"} {
		if !strings.Contains(report, line) {
			t.Errorf("not said: %s\n%s", line, report)
		}
	}
}

func TestClocksApartAreSeen(t *testing.T) {
	for late, line := range map[int]string{
		1:  "clocks: the nearest when Saxo's minutes are read 1 min later, 0% apart on average and not ",
		-2: "clocks: the nearest when Saxo's minutes are read -2 min later, 0% apart on average and not ",
	} {
		told, _ := (&world{t: t, past: allOfThem, late: late}).looked("2026-12-18")
		if report := told.report(); strings.Count(report, line) != len(told.beside) || len(told.beside) != 6 || !strings.Contains(report, "The two clocks agree for 0 of 6.") {
			t.Errorf("%d minutes late: %s", late, report)
		}
	}
}

// TestADayBeginsAtEightInParis: on both sides of the end of the summer time.
func TestADayBeginsAtEightInParis(t *testing.T) {
	w := &world{t: t, past: allOfThem, lacks: sparse}
	w.looked("2026-10-23", "2026-10-26")
	var from []string
	for _, one := range w.asked {
		if _, query, _ := strings.Cut(one, " "); objectOf(t, query).Get("Count") == int64(840) {
			from = append(from, objectOf(t, query).Text("Time"))
		}
	}
	if got := slices.Compact(from); !slices.Equal(got, []string{"2026-10-23T06:00:00Z", "2026-10-26T07:00:00Z"}) {
		t.Errorf("asked from %v", got)
	}
}

// TestEveryTurboIsLookedFor: how many rows Saxo gives at most, and whether a search needs a word, is written nowhere.
func TestEveryTurboIsLookedFor(t *testing.T) {
	names := []string{"DAX TurboXL Long 1.0 Saxo", "DAX TurboXL Short 2.0 Saxo", "DAX TurboXL Long 3.0 Saxo", "Gold TurboXL Short 4.0 Saxo", "Gold TurboXL Long 5.0 Saxo"}
	const refused = `400 {"ErrorCode":"NotFound","Message":"No data for this instrument"}`
	for name, c := range map[string]struct {
		has          int    // turbos
		gives, takes int    // rows at most: in an answer, and that may be asked for; 0 for any number
		wants, stuck bool   // a word; to give its first page, whatever is skipped
		shut         bool   // refuses everything
		asked        string // the rows, those skipped and the word of each search
		says         string
	}{
		"all at once": {has: 5, asked: "1000+0 1000+5", says: "A search that names no underlying lists every turbo: 5, of 2 underlyings."},
		"two at a time, without a word of it": {has: 5, gives: 2, asked: "1000+0 1000+2 1000+4 1000+5",
			says: "A search that names no underlying lists every turbo: 5, of 2 underlyings."},
		"the same page again": {has: 5, gives: 2, stuck: true, asked: "1000+0 1000+2", says: "A search that names no underlying lists 2 turbos of 1 underlying, and there may be others."},
		"none":                {asked: "1000+0", says: "A search that names no underlying lists every turbo: 0, of 0 underlyings."},
		"two hundred asked for at most": {has: 5, takes: 200, asked: "1000+0 200+0 200+5",
			says: "A search that names no underlying lists every turbo: 5, of 2 underlyings."},
		"a word is wanted": {has: 5, wants: true, asked: "1000+0 200+0 1000+0long 1000+3long 1000+0short 1000+2short",
			says: "A search without a word is refused: " + refused + "\n" + `A search for "long", then for "short", lists every turbo: 5, of 2 underlyings.`},
		"a word is wanted, and the first page comes again": {has: 5, wants: true, stuck: true, asked: "1000+0 200+0 1000+0long 1000+3long 1000+0short 1000+2short",
			says: "A search without a word is refused: " + refused + "\n" + `A search for "long", then for "short", lists 5 turbos of 2 underlyings, and there may be others.`},
		"nothing is taken": {has: 5, shut: true, asked: "1000+0 200+0 1000+0long 200+0long",
			says: "A search without a word is refused: " + refused + "\n" + `A search for "long", then for "short", was refused after 0 turbos: ` + refused},
	} {
		t.Run(name, func(t *testing.T) {
			var asked, kept, said []string
			h, told := (&world{t: t}).historian(&kept), &findings{}
			h.every = 0
			h.saxo = answering(func(query *pyjson.Object) (*pyjson.Object, error) {
				most, _ := pyjson.Whole(query.Get("$top"))
				skip, _ := pyjson.Whole(query.Get("$skip"))
				word := query.Text("Keywords")
				asked = append(asked, fmt.Sprintf("%d+%d%s", most, skip, word))
				if c.shut || c.wants && word == "" || c.takes > 0 && int(most) > c.takes {
					return nil, refusal(http.StatusBadRequest)
				}
				rows := []*pyjson.Object{}
				for i, one := range names[:c.has] {
					if strings.Contains(strings.ToLower(one), word) {
						rows = append(rows, pyjson.Obj("Identifier", int64(i), "Description", one))
					}
				}
				if !c.stuck {
					rows = rows[min(int(skip), len(rows)):]
				}
				if c.gives > 0 {
					rows = rows[:min(c.gives, len(rows))]
				}
				return pyjson.Obj("Data", rows), nil
			})
			if err := h.everyTurbo(t.Context(), told); err != nil {
				t.Fatal(err)
			}
			told.searchInShort(func(form string, values ...any) { said = append(said, fmt.Sprintf(form, values...)) })
			if got := strings.Join(asked, " "); got != c.asked {
				t.Errorf("asked %s", got)
			}
			if got := strings.Join(said, "\n"); got != c.says {
				t.Errorf("says %s", got)
			}
		})
	}
}

// TestASearchWithoutEndIsLeft: a turbo a page, and more turbos than pages asked for.
func TestASearchWithoutEndIsLeft(t *testing.T) {
	w := &world{t: t, past: allOfThem, lacks: sparse, page: 1}
	told, _ := w.looked()
	if told.every.pages != mostPages || len(told.every.rows) != mostPages {
		t.Errorf("%d pages, %d turbos", told.every.pages, len(told.every.rows))
	}
	if line := "A search that names no underlying lists 10 turbos of 1 underlying, and there may be others."; !strings.Contains(told.report(), line) {
		t.Error(told.report())
	}
	for many, l := range map[string]listing{"at least 1 turbo": {rows: make([]*pyjson.Object, 1), more: true}, "at least 2 turbos": {rows: make([]*pyjson.Object, 2), more: true},
		"1 turbo": {rows: make([]*pyjson.Object, 1)}, "0 turbos": {}} {
		if got := l.turbos(); got != many {
			t.Errorf("%s, not %s", got, many)
		}
	}
}

// answering is a Saxo that answers every question in one way.
type answering func(query *pyjson.Object) (*pyjson.Object, error)

func (a answering) Charts(_ context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return a(query)
}
func (a answering) Instruments(_ context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return a(query)
}
func (a answering) InstrumentsDetails(_ context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return a(query)
}
func (a answering) InfoPrices(_ context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return a(query)
}

func TestQuestionsAreAskedOneByOneAndStopWhenTheyMust(t *testing.T) {
	silence := saxo.Unread("openapi/chart/v3/charts", io.ErrUnexpectedEOF)
	for name, c := range map[string]struct {
		answers []error // one after the other, then no error
		opens   int     // the market, after so many seconds
		leaves  int     // the operator, after so many seconds
		asked   int     // how many questions leave of ten
		ends    string
	}{
		"all is well":             {nil, 0, 0, 10, ""},
		"what Saxo does not know": {[]error{refusal(404), refusal(400), refusal(404), refusal(503)}, 0, 0, 10, ""},
		"a limit":                 {[]error{nil, refusal(http.StatusTooManyRequests)}, 0, 0, 2, "Saxo refused a question because of its limits (429). Nothing more was asked."},
		"the login":               {[]error{nil, nil, refusal(http.StatusUnauthorized)}, 0, 0, 3, "Saxo refused the login (401). Nothing more was asked."},
		"silence":                 {[]error{nil, silence, silence, silence}, 0, 0, 4, "Saxo left 3 questions in a row without an answer. Nothing more was asked."},
		"silences apart":          {[]error{silence, silence, nil, silence, silence, refusal(404), silence}, 0, 0, 10, ""},
		"the market opens":        {nil, 5, 0, 3, "The market opens. Nothing more was asked."},
		"what may not be asked":   {[]error{nil, &notAllowed{"POST", "openapi/trade/v2/orders"}}, 0, 0, 2, (&notAllowed{"POST", "openapi/trade/v2/orders"}).Error()},
		"the operator leaves":     {nil, 0, 3, 2, context.Canceled.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, leave := context.WithCancel(t.Context())
				defer leave()
				began, left, kept := time.Now(), []time.Duration(nil), []string(nil)
				if c.leaves > 0 {
					time.AfterFunc(time.Duration(c.leaves)*time.Second, leave)
				}
				h := (&world{t: t}).historian(&kept)
				h.closed = func(at time.Time) bool { return c.opens == 0 || at.Sub(began) < time.Duration(c.opens)*time.Second }
				h.saxo = answering(func(query *pyjson.Object) (*pyjson.Object, error) {
					left = append(left, time.Since(began))
					if query.Text("AccountKey") != account {
						t.Error("asked without the account")
					}
					time.Sleep(300 * time.Millisecond) // an answer takes its time, within that from one question to the next
					if n := len(left); n <= len(c.answers) && c.answers[n-1] != nil {
						return nil, c.answers[n-1]
					}
					return objectOf(t, `{"Data": [{"Uic": 1, "TradableOn": ["12345INET"]}]}`), nil
				})
				var err error
				for range 10 {
					if _, _, err = h.ask(ctx, h.saxo.Charts, pyjson.Obj("Uic", 1)); err != nil {
						break
					}
				}
				if got := fmt.Sprint(err); err == nil && c.ends != "" || err != nil && got != c.ends {
					t.Errorf("ended with %s", got)
				}
				if len(left) != c.asked || h.asked != c.asked {
					t.Errorf("%d questions left, %d counted", len(left), h.asked)
				}
				for i, at := range left {
					if at != time.Duration(i)*2*time.Second {
						t.Errorf("question %d left after %s", i+1, at)
					}
				}
				if over := errors.As(err, new(*stopped)) || err == nil; over && len(kept) != c.asked {
					t.Errorf("%d answers kept of %d", len(kept), c.asked)
				}
				for _, line := range kept {
					if strings.Contains(line, account) || strings.Contains(line, "TradableOn") || !strings.HasPrefix(line, `{"at": "2000-01-01T00:00:`) {
						t.Errorf("kept: %s", line)
					}
				}
			})
		})
	}
}

// TestTheReportTellsAsFarAsTheRunWent: wherever a limit runs out, what was found before is not lost.
func TestTheReportTellsAsFarAsTheRunWent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, kept := &world{t: t, past: allOfThem, lacks: sparse}, []string(nil)
		h, asked := w.historian(&kept), &lookback{others: []string{"DAX", "NVIDIA"}, days: []pytime.Date{dateOf(t, "2026-12-18")}}
		all, fatesKnown, err := h.recorded(t.Context(), "US100")
		if err != nil {
			t.Fatal(err)
		}
		lines := 0
		for most := 0; most < 100; most++ {
			n := 0
			h.saxo, h.asked = limited{w, &n, most}, 0
			told := &findings{index: h.index, underlying: h.underlying, all: all, fatesKnown: fatesKnown}
			err := h.look(t.Context(), asked, told)
			report := told.report()
			if now := strings.Count(report, "\n"); now < lines {
				t.Errorf("after %d answers less is told than after one fewer: %s", most, report)
			} else {
				lines = now
			}
			if err == nil {
				if most != 75 {
					t.Errorf("%d questions are all of them", most)
				}
				return
			}
			if want := fmt.Sprintf(": %d questions in", most+1); !errors.As(err, new(*stopped)) || !strings.Contains(report, want) {
				t.Fatalf("after %d answers: %v\n%s", most, err, report)
			}
		}
		t.Error("the run never ends")
	})
}

// limited is a Saxo whose limit runs out after so many answers.
type limited struct {
	past
	n    *int
	most int
}

func (l limited) ran(answer *pyjson.Object, err error) (*pyjson.Object, error) {
	if *l.n++; *l.n > l.most {
		return nil, refusal(http.StatusTooManyRequests)
	}
	return answer, err
}

func (l limited) Charts(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return l.ran(l.past.Charts(ctx, query))
}
func (l limited) Instruments(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return l.ran(l.past.Instruments(ctx, query))
}
func (l limited) InstrumentsDetails(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return l.ran(l.past.InstrumentsDetails(ctx, query))
}
func (l limited) InfoPrices(ctx context.Context, query *pyjson.Object) (*pyjson.Object, error) {
	return l.ran(l.past.InfoPrices(ctx, query))
}

func TestAChartIsReadAsItIs(t *testing.T) {
	for name, c := range map[string]struct{ answer, said string }{
		"nothing":      {`null`, "no minute"},
		"no data":      {`{"ChartInfo": {"Horizon": 1}, "Data": []}`, "no minute"},
		"both":         {`{"Data": [{"Time": "2026-12-18T09:00:00.0000000Z", "CloseBid": 5, "CloseAsk": 5.02}]}`, "a bid and an ask, not late"},
		"late":         {`{"ChartInfo": {"DelayedByMinutes": 15}, "Data": [{"Time": "2026-12-18T09:00:00Z", "CloseBid": 5, "CloseAsk": 5.02}]}`, "a bid and an ask, 15 min late"},
		"a bid alone":  {`{"Data": [{"Time": "2026-12-18T09:00:00Z", "CloseBid": 5}]}`, "without a price, not late"},
		"some of them": {`{"Data": [{"Time": "2026-12-18T09:00:00Z", "CloseBid": 5, "CloseAsk": 5.02}, {"Time": "2026-12-18T09:01:00Z", "CloseBid": 0, "CloseAsk": 5.02}]}`, "a bid and an ask in 1 of 2 minutes, not late"},
		"upside down":  {`{"Data": [{"Time": "2026-12-18T09:00:00Z", "CloseBid": 5, "CloseAsk": 4.9}]}`, "a bid and an ask (the ask under the bid in 1), not late"},
		"last traded":  {`{"Data": [{"Time": "2026-12-18T09:00:00Z", "Close": 5}]}`, "one price alone, not late"},
		"no time":      {`{"Data": [{"CloseBid": 5, "CloseAsk": 5.02}, {"Time": "yesterday", "CloseBid": 5, "CloseAsk": 5.02}, {"Time": 5}, 7]}`, "no minute"},
	} {
		if got := chartIn(objectOf(t, c.answer), "").said(); got != c.said {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestTheLineOfHistoryIsRead(t *testing.T) {
	for line, want := range map[string]string{
		"":                                       "the following arguments are required: --days",
		"--days":                                 "argument --days: expected one argument",
		"--days 2026-11-31":                      "argument --days: invalid fromisoformat value: '2026-11-31'",
		"--days ,":                               "--days takes 1 to 5 days",
		"--days 2026-11-24 --every 0.5":          "--every must be between 1 and 60",
		"--days 2026-11-24 --every nan":          "--every must be between 1 and 60",
		"--days 2026-11-24 --others a,b,c,d,e,f": "--others takes 5 names at most",
		"--days 2026-11-24,2026-11-25,2026-11-26,2026-11-27,2026-11-30,2026-12-01": "--days takes 1 to 5 days",
		"--days 2026-11-24 --pace 2": "unrecognized arguments: --pace 2",
	} {
		var out, wrong bytes.Buffer
		if code := History(t.Context(), strings.Fields(line), &out, &wrong); code != misused || !strings.Contains(wrong.String(), want) || out.Len() > 0 {
			t.Errorf("%q: %d, %s%s", line, code, out.String(), wrong.String())
		}
	}
	asked, out, wrong := lookback{every: 2}, bytes.Buffer{}, bytes.Buffer{}
	if code, ends := asked.form().read([]string{"--days", " 2026-11-24, 2026-12-09", "--others", "DAX, NVIDIA,", "--every", "3", "--out", "a file"}, asked.check, &out, &wrong); ends {
		t.Fatal(code, wrong.String())
	}
	if got := fmt.Sprintf("%v %v %v %s", asked.days, asked.others, asked.every, asked.path); got != "[2026-11-24 2026-12-09] [DAX NVIDIA] 3 a file" {
		t.Error(got)
	}
	if code := History(t.Context(), []string{"--help"}, &out, &wrong); code != done || out.String() != historyUsage+historyHelp {
		t.Errorf("%d: %s", code, out.String())
	}
}
