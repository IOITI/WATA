package modelled

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/turbo"
)

// The rule the turbos of these tests are priced by: 0.0086 € a point, from 20 points under their knock-out level.
var known = Rule{Factor: 0.0086, Offset: -20}

var (
	paris = pytime.MustZone("Europe/Paris")
	today = pytime.NewDate(2026, 10, 14)
)

// at is a time of that day in UTC, two hours behind Paris.
func at(hour int) int64 { return time.Date(2026, 10, 14, hour, 0, 0, 0, time.UTC).Unix() }

// swinging are the index's bars from 08:00 to 22:00 in Paris: it goes 120 points up and down, about every five hours.
func swinging() bars.Rows {
	var rows bars.Rows
	for moment := at(6); moment < at(20); moment += recorded.Step {
		level := 25_000 + 120*math.Sin(float64((moment-at(6))/recorded.Step)/300)
		rows.Add(
			moment, bars.OHLC{Open: level, High: level + 1, Low: level - 1, Close: level},
			bars.OHLC{Open: level + 1, High: level + 2, Low: level, Close: level + 1}, 5,
		)
	}
	return rows
}

// priced is a turbo recorded beside the index, two cents of spread from 15:00 to 16:00 in Paris and one otherwise.
func priced(direction turbo.Direction, level float64) *recorded.Series {
	rule, issuer := known, "SG"
	rule.Direction = direction
	series := &recorded.Series{Turbo: recorded.Turbo{Issuer: &issuer, Level: level, Direction: direction}}
	index := swinging()
	for i, moment := range index.Start {
		bid, spread := rule.price(index.Bid.Close[i], level), 0.01
		if moment >= at(13) && moment < at(14) {
			spread = 0.02
		}
		series.Bars = append(series.Bars, recorded.Bar{At: moment, Open: bid, High: bid, Low: bid, Close: bid, AskOpen: bid + spread, AskClose: bid + spread})
	}
	return series
}

// recordings gives the days it has, none on the others.
type recordings map[pytime.Date][]*recorded.Series

func (r recordings) Day(_ context.Context, indice string, date pytime.Date, start, end int64) (*recorded.Day, error) {
	return recorded.NewDay(date, start, end, indice, r[date], nil), nil
}

func near(a, b, apart float64) bool { return math.Abs(a-b) <= apart }

func TestTurbosPricedByARuleGiveItBack(t *testing.T) {
	turbos := recordings{today: {priced(turbo.Long, 24_600), priced(turbo.Long, 24_500), priced(turbo.Short, 25_400), priced(turbo.Short, 25_500)}}
	var asked []string
	index := func(_ context.Context, provider, key string, start, end int64) (bars.Rows, error) {
		asked = append(asked, provider+"/"+key+" "+time.Unix(start, 0).In(paris).Format("Mon 15:04"))
		return swinging(), nil
	}
	found, err := Calibrate(t.Context(), turbos, index, Asked{First: today.Add(-2), Last: today.Add(1), Indice: "us100", Underlying: usual, Zone: paris})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"dukascopy/us100 Wed 00:00"}; !slices.Equal(asked, want) {
		t.Errorf("the index was asked for %q, not for the only day with turbos: %q", asked, want)
	}
	if len(found.Rules) != 2 {
		t.Fatalf("%d rules, not one for each direction", len(found.Rules))
	}
	for i, direction := range turbo.Directions {
		rule := found.Rules[i]
		if rule.Direction != direction || !near(rule.Factor, known.Factor, 1e-8) || !near(rule.Offset, known.Offset, 0.01) || rule.Spacing != 100 || rule.Turbos != 2 || *rule.R2 != 1 || *rule.ErrorEUR != 0 {
			t.Errorf("the %s turbos are said to be priced by %+v", direction, rule)
		}
	}
	for _, spread := range found.Spreads {
		if want := map[bool]float64{true: 0.02, false: 0.01}[spread.Hour == 15]; spread.Euros != want {
			t.Errorf("a spread of %v € at %d:00, not %v", spread.Euros, spread.Hour, want)
		}
	}
	if len(found.Spreads) != 14 || found.FirstMinute != 8*60 || found.LastMinute != 22*60 || *found.Issuer != "SG" {
		t.Errorf("quoted at %d hours, from minute %d to %d, by %s", len(found.Spreads), found.FirstMinute, found.LastMinute, *found.Issuer)
	}
	if !slices.Equal(found.Days, []string{"2026-10-14"}) || !found.FewDays || found.Indice != "us100" || found.Zone != "Europe/Paris" {
		t.Errorf("measured on %v of %s, by the hours of %s", found.Days, found.Indice, found.Zone)
	}
	if made, err := time.Parse(pytime.Zulu, found.MadeAt); err != nil || time.Since(made) > time.Minute {
		t.Errorf("made at %q", found.MadeAt)
	}
}

// Two prices apart by 0.0001 are apart by 0.00009999999999998899 once subtracted: kept so, the middle of these two spreads
// would be written 0.0001.
func TestASpreadIsThatOfThePricesAsTheyAreWritten(t *testing.T) {
	measure := NewMeasure(paris)
	measure.countSpreads(&recorded.Series{Bars: []recorded.Bar{{At: at(9), Close: 0.5001, AskClose: 0.5002}, {At: at(9), Close: 0.5001, AskClose: 0.5003}}})
	if spread := pynum.Round(measure.spreads[11].median(), 4); spread != 0.0002 {
		t.Errorf("a spread of %v", spread)
	}
}

func TestNothingIsMeasuredOfADayThatCannotBeRead(t *testing.T) {
	broken := errors.New("broken")
	turbos := recordings{today: {priced(turbo.Long, 24_600)}}
	asked := Asked{First: today, Last: today, Indice: "us100", Underlying: usual, Zone: paris}
	_, err := Calibrate(t.Context(), turbos, func(context.Context, string, string, int64, int64) (bars.Rows, error) { return bars.Rows{}, broken }, asked)
	if !errors.Is(err, broken) {
		t.Errorf("without the index: %v", err)
	}
	if _, err := Calibrate(t.Context(), failing{broken}, nil, asked); !errors.Is(err, broken) {
		t.Errorf("without the turbos: %v", err)
	}
	const none = "No recorded long turbo could be measured against the index on those days"
	if _, err := Calibrate(t.Context(), recordings{}, nil, asked); err == nil || err.Error() != none {
		t.Errorf("without a turbo: %v", err)
	}
}

type failing struct{ err error }

func (f failing) Day(context.Context, string, pytime.Date, int64, int64) (*recorded.Day, error) {
	return nil, f.err
}

// measuredByRule is a measure of such turbos, quoted from 09:00 to 21:00 in Paris.
func measuredByRule() *Calibration {
	long, short := known, known
	long.Direction, long.Spacing, short.Direction, short.Spacing = turbo.Long, 100, turbo.Short, 100
	return &Calibration{
		MadeAt: "2026-10-20T01:00:00Z", Indice: "us100", Underlying: Underlying{"capital", "US100", bars.BidSide}, Days: []string{"2026-10-13", "2026-10-14"},
		Rules: []Rule{long, short}, Spreads: []Spread{{9, 0.01}, {15, 0.02}}, FirstMinute: 9 * 60, LastMinute: 21 * 60, Decimals: 2, FewDays: true,
	}
}

func TestADayOfMadeUpTurbosFollowsTheIndexAndEndsWhereItCrossesALevel(t *testing.T) {
	rows := swinging()
	// The index swings between 24,880 and 25,120. At 12:00 it touches 24,800, at 14:00 25,200, and comes back within ten seconds.
	rows.Bid.Low[slices.Index(rows.Start, at(12))], rows.Bid.High[slices.Index(rows.Start, at(14))] = 24_800, 25_200
	start, end := recorded.Bounds(today, paris)
	day, err := NewData(measuredByRule(), func(context.Context, string, string, int64, int64) (bars.Rows, error) { return rows, nil }, paris).Day(t.Context(), "us100", today, start, end)
	if err != nil {
		t.Fatal(err)
	}
	if len(day.Long) != 40 || len(day.Short) != 40 {
		t.Fatalf("%d and %d turbos", len(day.Long), len(day.Short))
	}
	// Quoted from 09:00 to 21:00 in Paris.
	if first, last, _ := day.Span(); first != at(7) || last != at(19) || !day.Listened(at(7)) || day.Listened(at(7)-10) || day.Listened(at(19)) {
		t.Errorf("quoted from %v to %v", time.Unix(first, 0).UTC(), time.Unix(last, 0).UTC())
	}
	of := func(direction turbo.Direction, level float64) *recorded.Series {
		place := slices.IndexFunc(day.Of(direction), func(one *recorded.Series) bool { return one.Turbo.Level == level })
		if place < 0 {
			t.Fatalf("no %s turbo at %v", direction, level)
		}
		return day.Of(direction)[place]
	}
	for direction, knocked := range map[turbo.Direction]struct {
		level float64
		at    int64
	}{turbo.Long: {24_800, at(12)}, turbo.Short: {25_200, at(14)}} {
		crossed := of(direction, knocked.level).Bars
		if last := crossed[len(crossed)-1]; last.At != knocked.at || last.Close != 0.01 || !math.IsNaN(last.AskClose) {
			t.Errorf("the %s one is knocked out on %+v", direction, last)
		}
	}
	standing := of(turbo.Long, 24_700)
	if last := standing.Bars[len(standing.Bars)-1]; last.At != at(19)-10 {
		t.Errorf("one the index never reached ends at %v", time.Unix(last.At, 0).UTC())
	}
	// 15:00 in Paris, the spread of that hour. At 11:00 it is that of 09:00, the nearest measured; at 12:00 the first of two as near.
	for hour, spread := range map[int]float64{13: 0.02, 9: 0.01, 10: 0.01, 11: 0.02} {
		place, _ := standing.At(at(hour))
		bar := standing.Bars[place]
		if !near(bar.AskClose-bar.Close, spread, 1e-9) || !near(bar.Close, 0.0086*(rows.Bid.Close[slices.Index(rows.Start, at(hour))]-24_680), 0.005) {
			t.Errorf("at %d:00 UTC, %+v", hour, bar)
		}
	}
}

func TestADayTheIndexSaysNothingOfHasNoTurbos(t *testing.T) {
	start, end := recorded.Bounds(today, paris)
	var said error
	data := NewData(measuredByRule(), func(context.Context, string, string, int64, int64) (bars.Rows, error) { return bars.Rows{}, said }, paris)
	day, err := data.Day(t.Context(), "us100", today, start, end)
	if err != nil || !day.Empty() || day.Listened(at(12)) || day.Date != today || day.Indice != "us100" {
		t.Errorf("%+v, %v", day, err)
	}
	said = errors.New("broken")
	if _, err := data.Day(t.Context(), "us100", today, start, end); !errors.Is(err, said) {
		t.Errorf("an error of the index is lost: %v", err)
	}
}

func TestARunSaysWhatItsTurbosWereMadeUpBy(t *testing.T) {
	calibration := measuredByRule()
	calibration.Rules[1].ErrorPercent = new(1.52)
	const want = `{"kind":"modelled","made_at":"2026-10-20T01:00:00Z","underlying":{"provider":"capital","key":"US100","side":"bid"},` +
		`"days":2,"few_days":true,"error_percent":{"long":null,"short":1.52}}`
	if got := string(pyjson.MustMarshal(calibration.MadeWith(), compact)); got != want {
		t.Errorf("\n%s, not\n%s", got, want)
	}
}

func TestAFileThatLacksWhatTurbosAreMadeUpByIsRefused(t *testing.T) {
	whole := measuredByRule().Object()
	if _, err := calibrationOf(whole); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(file, long, quoting *pyjson.Object){
		"no hours":      func(file, _, _ *pyjson.Object) { file.Delete("quoting") },
		"no factor":     func(_, long, _ *pyjson.Object) { long.Delete("factor") },
		"no offset":     func(_, long, _ *pyjson.Object) { long.Set("offset", nil) },
		"no spacing":    func(_, long, _ *pyjson.Object) { long.Set("spacing", "50") },
		"no such hour":  func(file, _, _ *pyjson.Object) { file.Set("spread_by_hour", pyjson.Obj("noon", 0.01)) },
		"not a spread":  func(file, _, _ *pyjson.Object) { file.Set("spread_by_hour", pyjson.Obj("12", nil)) },
		"not an object": func(file, _, _ *pyjson.Object) { file.Set("directions", pyjson.Obj("long", nil)) },
	} {
		kept, err := pyjson.Unmarshal(pyjson.MustMarshal(whole, compact))
		if err != nil {
			t.Fatal(err)
		}
		file := kept.(*pyjson.Object)
		change(file, file.Get("directions").(*pyjson.Object).Get("long").(*pyjson.Object), file.Get("quoting").(*pyjson.Object))
		if _, err := calibrationOf(file); !errors.Is(err, errOther) {
			t.Errorf("%s: %v", name, err)
		}
	}
	path := filepath.Join(t.TempDir(), "calibration.json")
	if err := os.WriteFile(path, []byte("{\"made_at\": \"\xff\"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path); err == nil || err.Error() != "No measure of the turbos at "+path+": measure them first" {
		t.Errorf("not UTF-8: %v", err)
	}
}

func TestAMeasureNamesWhatItsFileLeavesOut(t *testing.T) {
	file := measuredByRule().Object()
	for _, name := range []string{"underlying", "timezone", "decimals", "spread_by_hour", "issuer", "made_at", "days"} {
		file.Delete(name)
	}
	found, err := calibrationOf(file)
	if err != nil {
		t.Fatal(err)
	}
	if found.Underlying != usual || found.Zone != "Europe/Paris" || found.Decimals != 2 || found.Issuer != nil {
		t.Errorf("%+v", found)
	}
	if spread := found.spreadAt(9); spread != 0.01 {
		t.Errorf("a spread of %v", spread)
	}
}

// A day of the index makes eighty turbos of five thousand bars each.
func BenchmarkDay(b *testing.B) {
	rows := swinging()
	start, end := recorded.Bounds(today, paris)
	data := NewData(measuredByRule(), func(context.Context, string, string, int64, int64) (bars.Rows, error) { return rows, nil }, paris)
	for b.Loop() {
		if _, err := data.Day(b.Context(), "us100", today, start, end); err != nil {
			b.Fatal(err)
		}
	}
}
