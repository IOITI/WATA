package bars

import (
	"slices"
	"time"
)

const (
	// Without a quote for any instrument for this long, those known are no longer taken for the prices of now.
	silence = 30 * time.Second
	// After a stall of more buckets than this (the process was suspended), those between are left out rather than closed
	// one by one as heard nothing.
	mostToCatchUp = 360
)

// Bucket is ten seconds that are over, and the bars of the instruments in them.
type Bucket[K comparable] struct {
	Start int64
	// FeedOK says that a quote had come recently enough for those standing to be believed.
	FeedOK bool
	// Instruments counts those that had a quote when the ten seconds ended.
	Instruments int
	Bars        []Bar[K]
}

// Builder makes the ten-second bars of many instruments from their quotes, as they come.
//
// An instrument whose quote did not move still gets its bar, of the same price four times and no update. What it never
// makes is a bar for a time when nothing was being received: once the whole feed has been silent for a while no bar is
// carried forward, and the bucket says so.
//
// It is driven by the moments it is given, and by one goroutine. Its zero value is ready to use.
type Builder[K comparable] struct {
	// The quote standing for each instrument, and their order since each was first quoted: that of the bars that did
	// not move.
	standing map[K]Quote
	quoted   []K
	// The bars of what moved in the bucket being filled, and where each instrument's is.
	bars   []Bar[K]
	moving map[K]int

	started bool
	current int64 // the start of the bucket being filled: all before it are closed
	heardAt time.Time
	closed  []Bucket[K]
	skipped int
}

// HasQuote says whether a quote is standing for an instrument: it is being priced.
func (b *Builder[K]) HasQuote(key K) bool {
	_, has := b.standing[key]
	return has
}

// Skipped counts the buckets left out after a stall, of which nothing is known.
func (b *Builder[K]) Skipped() int { return b.skipped }

// Quoted takes the quote of an instrument received at a moment.
func (b *Builder[K]) Quoted(key K, quote Quote, at time.Time) {
	b.hear(at)
	before, known := b.standing[key]
	if known && before.Equal(quote) {
		return
	}
	place, moved := b.moving[key]
	switch {
	case moved:
		b.bars[place].Take(quote)
	case known:
		b.open(key, before).Take(quote)
	default:
		// The first quote ever seen of it: its bar opens on it, and it is one update.
		b.open(key, quote).Updates = 1
	}
	if !known {
		b.quoted = append(b.quoted, key)
	}
	if b.standing == nil {
		b.standing = map[K]Quote{}
	}
	b.standing[key] = quote
}

// Unquoted takes that an instrument stopped being priced: knocked out, or its market closed. The bucket keeps the bar of
// what was quoted until now, often the part worth having, and no later one gets any.
func (b *Builder[K]) Unquoted(key K, at time.Time) {
	b.hear(at)
	before, known := b.standing[key]
	if !known {
		return
	}
	if _, moved := b.moving[key]; !moved {
		b.open(key, before)
	}
	b.Forget(key)
}

// open begins the bar of an instrument in the bucket being filled.
func (b *Builder[K]) open(key K, standing Quote) *Bar[K] {
	if b.moving == nil {
		b.moving = map[K]int{}
	}
	b.moving[key] = len(b.bars)
	b.bars = append(b.bars, OpenOn(key, b.current, standing))
	return &b.bars[len(b.bars)-1]
}

// Forget lets go of an instrument that is no longer recorded. What it did in the bucket being filled stays.
func (b *Builder[K]) Forget(key K) {
	if !b.HasQuote(key) {
		return
	}
	delete(b.standing, key)
	b.quoted = slices.DeleteFunc(b.quoted, func(one K) bool { return one == key })
}

// Retain forgets every instrument but those kept.
func (b *Builder[K]) Retain(kept func(K) bool) {
	b.quoted = slices.DeleteFunc(b.quoted, func(key K) bool {
		if kept(key) {
			return false
		}
		delete(b.standing, key)
		return true
	})
}

// CloseUntil hands over, once, every bucket that ended at or before now, oldest first.
func (b *Builder[K]) CloseUntil(now time.Time) []Bucket[K] {
	b.advance(StartOf(now))
	closed := b.closed
	b.closed = nil
	return closed
}

func (b *Builder[K]) hear(at time.Time) {
	b.advance(StartOf(at))
	b.heardAt = at
}

// advance closes the buckets before the one that begins at start. A clock set back closes none.
func (b *Builder[K]) advance(start int64) {
	if !b.started {
		b.started, b.current = true, start
		return
	}
	if behind := (start - b.current) / Seconds; behind > mostToCatchUp {
		b.close()
		b.skipped += int(behind) - 1
		b.current = start
		return
	}
	for ; b.current < start; b.current += Seconds {
		b.close()
	}
}

// close ends the bucket being filled: the bars of what moved in it, then of what stood still.
func (b *Builder[K]) close() {
	bucket := Bucket[K]{Start: b.current, Instruments: len(b.quoted), Bars: b.bars}
	bucket.FeedOK = !b.heardAt.Before(time.Unix(b.current+Seconds, 0).Add(-silence))
	if bucket.FeedOK {
		bucket.Bars = slices.Grow(bucket.Bars, len(b.quoted))
		for _, key := range b.quoted {
			if _, moved := b.moving[key]; !moved {
				bucket.Bars = append(bucket.Bars, OpenOn(key, b.current, b.standing[key]))
			}
		}
	}
	b.closed = append(b.closed, bucket)
	b.bars = nil
	clear(b.moving)
}
