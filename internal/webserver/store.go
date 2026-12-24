package webserver

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

const closing = "close-position"

// signal is one as it is kept, and as the trader is given it.
type signal struct {
	action, index string
	uuid          string
	dated         string    // its signal_timestamp, as it came
	at            time.Time // the moment that says: what the signals of an index are compared by
	alerted       string
	received      string
	confidence    any   // a number as it came, nil without one
	seq           int64 // how many signals had been stored with this one: a poll asks for what is after the last it saw
}

func (s *signal) object() *pyjson.Object {
	o := pyjson.Obj("action", s.action, "indice", s.index, "signal_uuid", s.uuid,
		"signal_timestamp", s.dated, "alert_timestamp", s.alerted, "received_timestamp", s.received)
	if s.confidence != nil {
		o.Set("confidence", s.confidence)
	}
	o.Set("seq", s.seq)
	return o
}

// stays says why a signal stays when another of its index comes, "" when the other takes its place.
//
// One moment, one trade: a close does not replace an entry of the same moment. The entry sells the other side before it
// buys, and a close after it would sell the position just opened. The other way round, the entry replaces the close.
func (s *signal) stays(other *signal) string {
	switch by := other.at.Compare(s.at); {
	case by < 0:
		return fmt.Sprintf("Ignoring older signal for indice=%s (new=%s < existing=%s)", s.index, other.dated, s.dated)
	case by == 0 && other.action == closing && (s.action == "long" || s.action == "short"):
		return fmt.Sprintf("Ignoring close-position for indice=%s at %s: the %s of the same moment is kept", s.index, other.dated, s.action)
	}
	return ""
}

// store keeps the newest signal of each index, by the moment a signal is dated and not by when it came, and wakes the
// polls that wait for one.
type store struct {
	mu      sync.Mutex
	kept    []*signal // in the order their indices were first seen; none is changed once it is here
	last    int64     // the seq of the last one stored
	changed chan struct{}
}

// newStore counts from what it is given: the moment the service starts, in milliseconds. A trader's place is then always before
// what this start stores. Counted from 0 each time, as Python did, the first signals of a start may have the very numbers that
// a trader has seen already, and it was never given them.
func newStore(from int64) *store { return &store{last: from, changed: make(chan struct{})} }

// put stores a signal as the newest of its index, or gives why it does not. One of the moment of the signal kept is
// stored too: sent again, it is the one that counts.
func (s *store) put(one *signal) (why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.of(one.index)
	if at >= 0 {
		if why = s.kept[at].stays(one); why != "" {
			return why
		}
	}
	s.last++
	one.seq = s.last
	if at >= 0 {
		s.kept[at] = one
	} else {
		s.kept = append(s.kept, one)
	}
	s.tell()
	return ""
}

// rehearse takes the steps of put, but keeps and counts nothing: a poll that it wakes finds nothing newer than it had, and
// waits on. A signal that comes after a quiet hour then finds its way still warm.
func (s *store) rehearse(one *signal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at := s.of(one.index); at >= 0 {
		_ = s.kept[at].stays(one)
	}
	s.tell()
}

func (s *store) of(index string) int {
	return slices.IndexFunc(s.kept, func(kept *signal) bool { return kept.index == index })
}

func (s *store) tell() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// all is the newest signal of each index.
func (s *store) all() []*signal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.kept)
}

// newer gives the signals stored after a seq, and waits up to a time for one while there is none. A seq that the store has
// not reached yet was read of another start, before the machine's clock was set back: everything is new then.
//
// It gives nothing only once that time has passed: the trader takes an empty answer that comes sooner for that of a server
// that cannot wait, and asks at intervals from then on.
func (s *store) newer(ctx context.Context, after int64, wait time.Duration) ([]*signal, error) {
	over := time.After(wait)
	for first := true; ; first = false {
		s.mu.Lock()
		if first && after > s.last {
			after = 0
		}
		changed := s.changed
		var found []*signal
		for _, one := range s.kept {
			if one.seq > after {
				found = append(found, one)
			}
		}
		s.mu.Unlock()
		if len(found) > 0 || wait <= 0 {
			return found, nil
		}
		select {
		case <-changed:
		case <-over:
			wait = 0
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

const (
	keysKept   = 256
	longestKey = 200
)

// keys are those of the signals taken lately, each with the signal_uuid it was stored under. A sender that got no answer
// cannot tell whether its signal was taken, and sends it again under the same key: it is told of the first. Stored twice,
// one signal would have two uuids, and the trader would take it twice.
//
// They are kept in memory as the signals are: a program that starts again has forgotten both.
type keys struct {
	mu    sync.Mutex
	most  int
	taken []taken // the one asked for last at the end
}

type taken struct{ key, uuid string }

// claim gives the uuid that a key stands for: the one given with it when the key is new. It is kept from then on, and
// before its signal is stored, so that a second request that comes meanwhile is told the same.
func (k *keys) claim(key, uuid string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if at := slices.IndexFunc(k.taken, func(one taken) bool { return one.key == key }); at >= 0 {
		known := k.taken[at]
		k.taken = append(slices.Delete(k.taken, at, at+1), known)
		return known.uuid
	}
	k.taken = append(k.taken, taken{key, uuid})
	if len(k.taken) > k.most {
		k.taken = slices.Delete(k.taken, 0, 1)
	}
	return uuid
}

// passedOver counts the alerts of TradingView that were answered and not stored, their index taking the TA engine's
// signals: one left on in TradingView is seen on the console's Signals page.
type passedOver struct {
	mu sync.Mutex
	of []*alerts // in the order their indices were first seen
}

type alerts struct {
	index       string
	count       int64
	first, last string // when one came
	action      string // the last one's
}

func (p *passedOver) note(index, received, action string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	at := slices.IndexFunc(p.of, func(one *alerts) bool { return one.index == index })
	if at < 0 {
		at = len(p.of)
		p.of = append(p.of, &alerts{index: index, first: received})
	}
	one := p.of[at]
	one.count++
	one.last, one.action = received, action
}

func (p *passedOver) object() *pyjson.Object {
	p.mu.Lock()
	defer p.mu.Unlock()
	all := &pyjson.Object{}
	for _, one := range p.of {
		all.Set(one.index, pyjson.Obj("count", one.count, "first_at", one.first, "last_at", one.last, "last_action", one.action))
	}
	return all
}
