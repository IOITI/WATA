package recorder

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/stream"
	"github.com/IOITI/wata/internal/turbo"
)

// What an instrument is recorded as.
const (
	aTurbo       = "turbo"
	anUnderlying = "underlying"
)

// section is where the configuration says how the prices are recorded.
const section = "trade.config.price_recorder"

// together is how many instruments a subscription holds. The watchlist manager has 20 in its own; Saxo's limit is not known.
const together = 100

type instrument = postgres.RecorderInstrument

// key is what names an instrument at Saxo's, where one UIC may be that of several types.
type key struct {
	uic       int64
	assetType string
}

func keyOf(i instrument) key { return key{i.UIC, i.AssetType} }

// search is where the turbos are looked for: a finder.Finder.
type search interface {
	Candidates(ctx context.Context, s finder.Search) (*finder.Candidates, error)
}

// turbosNow are the turbos the trader could buy now, both ways of each index, as its own search sees them. A search that
// finds none, or that Saxo does not answer, only means that this round adds nothing for it.
func turbosNow(ctx context.Context, from search, exchange string, indices *pyjson.Object, log *slog.Logger) ([]instrument, error) {
	var found []instrument
	for index, underlying := range indices.All() {
		for _, way := range turbo.Directions {
			candidates, err := from.Candidates(ctx, finder.Search{Exchange: exchange, Underlying: underlying, Direction: way})
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil {
				switch saxo.Kind(err) {
				case "NoMarketAvailableException", "NoTurbosAvailableException":
					log.Info(fmt.Sprintf("No turbo to record for %s %s right now: %v", index, way, err))
				case saxo.KindFailed:
					log.Warn(fmt.Sprintf("Turbo search failed for %s %s: %v", index, way, err))
				default:
					return nil, err
				}
				continue
			}
			for _, row := range candidates.Rows {
				if one, is := turboIn(row, candidates.Known, index, underlying, way); is {
					found = append(found, one)
				}
			}
		}
	}
	return found, nil
}

// turboIn is the turbo of a row of the search, false for a row that does not say which it is.
func turboIn(row *pyjson.Object, known finder.Known, index string, underlying any, way turbo.Direction) (instrument, bool) {
	uic, is := wholeOf(row.Get("Uic"))
	assetType, _ := row.Get("AssetType").(string)
	if !is || assetType == "" {
		return instrument{}, false
	}
	listed, is := finder.Listed{}, false
	if id, named := pyjson.Whole(row.Get("Identifier")); named {
		listed, is = known[id]
	}
	if !is {
		listed, is = known[uic]
	}
	shown, _ := row.Get("DisplayAndFormat").(*pyjson.Object)
	one := instrument{
		UIC: uic, AssetType: assetType, Role: aTurbo, Index: index, Direction: string(way),
		Symbol:      either(shown.Get("Symbol"), listed.Row.Get("Symbol")),
		Description: either(shown.Get("Description"), listed.Row.Get("Description")),
		Currency:    either(shown.Get("Currency"), listed.Row.Get("CurrencyCode")),
	}
	if of, is := wholeOf(underlying); is {
		one.UnderlyingUIC = &of
	}
	name := listed.Name
	if !is && one.Description != nil {
		name, is = message.ReadTurboName(*one.Description)
	}
	if is {
		one.Issuer = &name.Issuer
		if level, err := strconv.ParseFloat(name.Level, 64); err == nil {
			one.Barrier = &level
		}
	}
	return one, true
}

// either is the first of these texts that says something, nil for none.
func either(texts ...any) *string {
	for _, one := range texts {
		if text, is := one.(string); is && text != "" {
			return &text
		}
	}
	return nil
}

// wholeOf is the whole number of a UIC, which a configuration may write as a text, or with a point.
func wholeOf(value any) (int64, bool) {
	if text, is := value.(string); is {
		number, err := strconv.ParseInt(pytext.Strip(text), 10, 64)
		return number, err == nil
	}
	number, is := pyjson.Real(value)
	return int64(number), is
}

// details is where Saxo's description of an instrument is read: a saxo.Client.
type details interface {
	InstrumentsDetails(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error)
}

// underlyingsOf are the instruments recorded for the indices: the one the configuration names for an index, otherwise what
// Saxo lists under the UIC of its underlying; and whatever else the configuration names. Whether Saxo quotes them shows once
// they are followed.
func underlyingsOf(
	ctx context.Context, from details, account saxo.Account, indices *pyjson.Object, extras []history.Extra, log *slog.Logger,
) ([]instrument, error) {
	const (
		notRecorded = "Its index is not recorded; "
		nameIt      = "name the instrument to record in " + section + ".instruments."
		lookForIt   = "find one with `python -m src.price_recorder.probe --keywords ...` and name it in " + section + ".instruments."
	)
	var found []instrument
	for _, extra := range extras {
		description := extra.Label + " (from the configuration)"
		one := instrument{UIC: extra.UIC, AssetType: extra.AssetType, Role: anUnderlying, Index: extra.Label, Description: &description}
		if of, is := wholeOf(indices.Get(extra.Label)); is {
			one.UnderlyingUIC = &of
		}
		found = append(found, one)
	}
	for index, underlying := range indices.All() {
		if slices.ContainsFunc(extras, func(one history.Extra) bool { return one.Label == index }) {
			continue
		}
		uic, is := wholeOf(underlying)
		if !is {
			log.Warn(fmt.Sprintf("The underlying of %s (%s) is not a UIC: its index is not recorded.", index, pytext.ReprOf(underlying)))
			continue
		}
		listed, err := from.InstrumentsDetails(ctx, pyjson.Obj("Uics", strconv.FormatInt(uic, 10), "AccountKey", account.Key))
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			log.Warn(fmt.Sprintf("Could not look up the underlying of %s (UIC %d): %v. %s%s", index, uic, err, notRecorded, nameIt))
			continue
		}
		listed = slices.DeleteFunc(listed, func(row *pyjson.Object) bool { return !pyjson.Truthy(row.Get("AssetType")) })
		if len(listed) == 0 {
			log.Warn(fmt.Sprintf("Saxo lists no instrument for the underlying of %s (UIC %d). %s%s", index, uic, notRecorded, lookForIt))
			continue
		}
		chosen := slices.MinFunc(listed, func(a, b *pyjson.Object) int { return cmp.Compare(likely(a), likely(b)) })
		found = append(found, instrument{
			UIC: uic, AssetType: pytext.Str(chosen.Get("AssetType")), Role: anUnderlying, Index: index, UnderlyingUIC: &uic,
			Symbol: textOf(chosen, "Symbol"), Description: textOf(chosen, "Description"), Currency: textOf(chosen, "CurrencyCode"),
		})
	}
	return found, nil
}

// likely ranks what Saxo lists under the UIC of an index: the index itself, a CFD on it, and the rest.
func likely(row *pyjson.Object) int {
	types := []string{"StockIndex", "CfdOnIndex"}
	if at := slices.Index(types, pytext.Str(row.Get("AssetType"))); at >= 0 {
		return at
	}
	return len(types)
}

func textOf(row *pyjson.Object, name string) *string {
	text, is := row.Get(name).(string)
	if !is {
		return nil
	}
	return &text
}

// recorded are the instruments recorded now: the underlyings always, and the turbos seen today. The candidates of a search
// change as the index moves, and one that left them may have been bought an hour ago: it stays until the day ends.
type recorded struct {
	most        int
	underlyings []instrument
	turbos      map[key]*seen
	places      int // given to turbos so far
	day         pytime.Date
}

// seen is a turbo, when a search last found it, and its place among those that were added.
type seen struct {
	instrument
	at    time.Time
	place int
}

func newRecorded(most int, underlyings []instrument, today pytime.Date) *recorded {
	r := &recorded{most: most, turbos: map[key]*seen{}, day: today}
	for _, one := range underlyings { // the last of those named twice, in the place of the first
		if at := slices.IndexFunc(r.underlyings, func(other instrument) bool { return keyOf(other) == keyOf(one) }); at >= 0 {
			r.underlyings[at] = one
		} else {
			r.underlyings = append(r.underlyings, one)
		}
	}
	return r
}

// begins says whether a day other than the last one has begun; the turbos of the day before are then let go.
func (r *recorded) begins(today pytime.Date) bool {
	if today == r.day {
		return false
	}
	r.day = today
	clear(r.turbos)
	return true
}

// add takes the turbos a search found at a moment. It says how many were not recorded yet and are now, and how many it had
// to let go of for the limit: those seen longest ago, the least likely to be bought now, or held.
func (r *recorded) add(found []instrument, at time.Time) (added, removed int) {
	var fresh []key
	for _, one := range found {
		of := keyOf(one)
		if r.follows(of) {
			continue
		}
		turbo, known := r.turbos[of]
		if !known {
			fresh = append(fresh, of)
			turbo = &seen{place: r.places}
			r.places++
			r.turbos[of] = turbo
		}
		turbo.instrument, turbo.at = one, at
	}
	if removed = max(len(r.turbos)-max(r.most-len(r.underlyings), 0), 0); removed > 0 {
		oldest := slices.SortedFunc(maps.Values(r.turbos), func(a, b *seen) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.place, b.place)) })
		for _, one := range oldest[:removed] {
			delete(r.turbos, keyOf(one.instrument))
		}
	}
	for _, of := range fresh {
		if _, is := r.turbos[of]; is {
			added++
		}
	}
	return added, removed
}

// follows says whether an instrument is one of the underlyings, which is then no turbo.
func (r *recorded) follows(of key) bool {
	return slices.ContainsFunc(r.underlyings, func(one instrument) bool { return keyOf(one) == of })
}

func (r *recorded) len() int { return len(r.underlyings) + len(r.turbos) }

// all are the underlyings, then the turbos in the order they were added.
func (r *recorded) all() []instrument {
	all := slices.Clone(r.underlyings)
	for _, one := range slices.SortedFunc(maps.Values(r.turbos), func(a, b *seen) int { return cmp.Compare(a.place, b.place) }) {
		all = append(all, one.instrument)
	}
	return all
}

func (r *recorded) get(of key) (instrument, bool) {
	if one, is := r.turbos[of]; is {
		return one.instrument, true
	}
	if at := slices.IndexFunc(r.underlyings, func(one instrument) bool { return keyOf(one) == of }); at >= 0 {
		return r.underlyings[at], true
	}
	return instrument{}, false
}

func (r *recorded) has(of key) bool {
	_, is := r.turbos[of]
	return is || r.follows(of)
}

// subscriptions are those that follow them all, so many together, each of one type: Saxo takes no other. The same
// instruments give the same ones, whatever their order, which Saxo is then not asked for again.
func (r *recorded) subscriptions(fields []string) []stream.Subscription {
	byType := map[string][]int{}
	for _, one := range r.all() {
		byType[one.AssetType] = append(byType[one.AssetType], int(one.UIC))
	}
	var wanted []stream.Subscription
	for _, assetType := range slices.Sorted(maps.Keys(byType)) {
		uics := byType[assetType]
		slices.Sort(uics)
		part := 0
		for some := range slices.Chunk(uics, together) {
			wanted = append(wanted, stream.Subscription{
				Reference: fmt.Sprintf("pr-%s-%d", assetType, part), AssetType: assetType, UICs: some, FieldGroups: fields,
			})
			part++
		}
	}
	return wanted
}
