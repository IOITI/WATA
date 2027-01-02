package prices

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
	turbos "github.com/IOITI/wata/internal/turbo"
)

const (
	// furthestBack is how many days back a turbo is looked for at most among those recorded.
	furthestBack = 800
	// stillQuoted is how long before the last quote of them all a turbo's own may have come, for it to be traded still.
	stillQuoted = 10 * time.Minute
)

// kept is what History reads of what WATA recorded. A *postgres.DB is one.
type kept interface {
	RecordedTurbos(ctx context.Context, index string, from, until time.Time) ([]postgres.PriceInstrument, error)
	EachPriceBar(ctx context.Context, from, until time.Time, take func(*postgres.PriceBar)) error
	RecorderBars(ctx context.Context, instrument int64, from, until time.Time) (bars.Rows, error)
	CapitalAsset(ctx context.Context, epic string) (postgres.CapitalAsset, bool, error)
	CapitalBars(ctx context.Context, instrument int64, from, until time.Time) (bars.Rows, error)
}

// fate is what became of a turbo that WATA recorded.
type fate string

const (
	stillFollowed fate = "still followed"
	knockedOut    fate = "knocked out"
	noLonger      fate = "no longer followed" // it was recorded no more, and the index never reached its level
)

// followed is a turbo that WATA recorded.
type followed struct {
	postgres.PriceInstrument

	first, last pytime.Date // the days between which it was recorded
	fate        fate
	alive       time.Time   // a moment it was traded at: what the index did before says nothing
	out         pytime.Date // the day it was knocked out
}

func (f *followed) name() string {
	return cmp.Or(known(f.Description), fmt.Sprintf("UIC %d", f.UIC))
}

// recorded are all the turbos of the index that WATA recorded, with their days and their fates. fatesKnown says whether WATA
// recorded the index too, without which nobody knows which were knocked out.
func (h *historian) recorded(ctx context.Context, epic string) (all []*followed, fatesKnown bool, err error) {
	every, err := postgres.IfMade(h.wata.RecordedTurbos(ctx, h.index, time.Unix(0, 0), h.now))
	if err != nil || len(every) == 0 {
		return nil, false, err
	}
	today, byID := pytime.DateOf(h.now.In(paris)), map[int64]*followed{}
	for back := range furthestBack {
		day := today.Add(-back)
		named, err := h.wata.RecordedTurbos(ctx, h.index, day.At(0, 0, 0, paris), day.Add(1).At(0, 0, 0, paris))
		if err != nil {
			return nil, false, err
		}
		for _, one := range named {
			if byID[one.ID] == nil {
				byID[one.ID] = &followed{PriceInstrument: one, last: day}
				all = append(all, byID[one.ID])
			}
			byID[one.ID].first = day
		}
		if len(named) == 0 && len(all) >= len(every) {
			break // it had named none of them yet
		}
	}
	if len(all) == 0 {
		return nil, false, nil
	}
	if err := h.traded(ctx, all); err != nil {
		return nil, false, err
	}
	fatesKnown, err = h.knockOuts(ctx, epic, all, today)
	return all, fatesKnown, err
}

// traded finds the turbos that are traded still: of the last day, those whose quotes came until its end. The recorder names
// those of a day until that day is over, even once knocked out. On a day without quotes, which are those its search gave.
func (h *historian) traded(ctx context.Context, all []*followed) error {
	newest := slices.MaxFunc(all, func(a, b *followed) int { return a.last.Compare(b.last) }).last
	end := time.Time{}
	for _, one := range all {
		one.fate, one.alive = noLonger, one.last.At(0, 0, 0, paris)
		if one.last != newest {
			continue
		}
		one.fate = stillFollowed
		rows, err := h.wata.RecorderBars(ctx, one.ID, one.alive, newest.Add(1).At(0, 0, 0, paris))
		if err != nil {
			return err
		}
		for i, start := range rows.Start {
			if rows.Updates[i] > 0 {
				one.alive = time.Unix(start, 0)
			}
		}
		if one.alive.After(end) {
			end = one.alive
		}
	}
	for _, one := range all {
		if one.fate == stillFollowed && end.Sub(one.alive) > stillQuoted {
			one.fate, one.alive = noLonger, newest.At(0, 0, 0, paris)
		}
	}
	return nil
}

// knockOuts finds the turbos that were knocked out, by the prices of the index that WATA recorded: each on the first day that
// reached its level since it was last traded.
func (h *historian) knockOuts(ctx context.Context, epic string, all []*followed, today pytime.Date) (fatesKnown bool, err error) {
	if epic == "" {
		return false, nil
	}
	asset, there, err := h.wata.CapitalAsset(ctx, epic)
	if err != nil || !there {
		if postgres.NotMade(err) {
			err = nil
		}
		return false, err
	}
	first := slices.MinFunc(all, func(a, b *followed) int { return a.last.Compare(b.last) }).last
	for day := first; !day.After(today); day = day.Add(1) {
		rows, err := h.wata.CapitalBars(ctx, asset.ID, day.At(0, 0, 0, paris), day.Add(1).At(0, 0, 0, paris))
		if err != nil {
			return false, err
		}
		for i, start := range rows.Start {
			for _, one := range all {
				if one.fate == knockedOut || start < one.alive.Unix() {
					continue
				}
				if one.Direction == string(turbos.Long) && rows.Bid.Low[i] <= one.Level || one.Direction == string(turbos.Short) && rows.Bid.High[i] >= one.Level {
					one.fate, one.out = knockedOut, day
				}
			}
		}
	}
	return true, nil
}

// Why a turbo is asked about, beside its fate.
const (
	nearTheMoney = "near the money"
	farFromIt    = "far from the money"
	issuedLast   = "issued last"
	theOldest    = "the oldest"
)

// subject is a turbo whose past prices are asked for, why, and what came.
type subject struct {
	*followed

	why       string
	newest    *chart // its last minutes; nil until they are asked for
	oldest    *chart // those from its first one on; nil when they are not
	described bool   // Saxo still says how it is traded
}

// priced says whether Saxo gives past prices of it, with a bid and an ask.
func (s *subject) priced() bool {
	return s.newest != nil && s.newest.both > 0 || s.oldest != nil && s.oldest.both > 0
}

// pick chooses the turbos to ask about, some of each kind: first those nearest to the money, which are the highest levels of
// the longs still followed, and the lowest of the shorts.
func pick(all []*followed) []*subject {
	var chosen []*subject
	taken := map[int64]bool{}
	take := func(why string, most int, from []*followed) {
		for _, one := range from {
			if most > 0 && !taken[one.ID] {
				taken[one.ID] = true
				chosen = append(chosen, &subject{followed: one, why: why})
				most--
			}
		}
	}
	live, out, gone := withFate(all, stillFollowed), withFate(all, knockedOut), withFate(all, noLonger)
	nearest := map[turbos.Direction][]*followed{}
	for _, direction := range turbos.Directions {
		mine := slices.DeleteFunc(slices.Clone(live), func(one *followed) bool { return one.Direction != string(direction) })
		slices.SortStableFunc(mine, func(a, b *followed) int { return turbos.ByLevel(direction, a.Level, b.Level) })
		nearest[direction] = mine
		take(nearTheMoney, 2, mine)
	}
	for _, direction := range turbos.Directions {
		slices.Reverse(nearest[direction])
		take(farFromIt, 2, nearest[direction])
	}
	slices.SortStableFunc(live, func(a, b *followed) int { return b.first.Compare(a.first) })
	take(issuedLast, 3, live)
	slices.Reverse(live)
	take(theOldest, 3, live)
	// Of the last month, the last ones: whether Saxo still answers the evening after decides what a download of each day can hold.
	slices.SortStableFunc(out, func(a, b *followed) int { return b.out.Compare(a.out) })
	for months := 0; months < 4 && len(out) > 0; months++ {
		month := out[0].out.Format("January 2006")
		end := slices.IndexFunc(out, func(one *followed) bool { return one.out.Format("January 2006") != month })
		if end < 0 {
			end = len(out)
		}
		mine := out[:end]
		if months > 0 {
			mine = spaced(mine, 4)
		}
		take(string(knockedOut)+" in "+month, 4, mine)
		out = out[end:]
	}
	slices.SortStableFunc(gone, func(a, b *followed) int { return b.last.Compare(a.last) })
	take(string(noLonger), 4, spaced(gone, 4))
	for _, one := range all {
		if !slices.ContainsFunc(chosen, func(s *subject) bool { return s.AssetType == one.AssetType }) {
			take("the only "+one.AssetType, 1, []*followed{one})
		}
	}
	return chosen
}

func withFate(all []*followed, became fate) []*followed {
	return slices.DeleteFunc(slices.Clone(all), func(one *followed) bool { return one.fate != became })
}

// spaced are so many of a list, from its first to its last, as evenly as can be.
func spaced[T any](all []T, most int) []T {
	if len(all) <= most {
		return all
	}
	chosen := make([]T, most)
	for i := range chosen {
		chosen[i] = all[i*(len(all)-1)/(most-1)]
	}
	return chosen
}
