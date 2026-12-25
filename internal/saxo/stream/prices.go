package stream

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

// Subscription is a group of instruments whose prices Saxo tells together.
type Subscription struct {
	Reference   string // its name, that no other of the stream has
	AssetType   string // of all of them
	UICs        []int
	FieldGroups []string // what is told of each, as Saxo calls it: Quote, Commissions...
}

func (s Subscription) equal(other Subscription) bool {
	return s.Reference == other.Reference && s.AssetType == other.AssetType && slices.Equal(s.UICs, other.UICs) && slices.Equal(s.FieldGroups, other.FieldGroups)
}

// Prices are those of a subscription's instruments, as they are now.
type Prices struct {
	Of        Subscription
	ContextID string // of the stream
	// Rows are what Saxo tells of each, in the order it first told them (saxo.PricesOf reads one). They are not to be changed.
	Rows []*pyjson.Object
}

// followed is a subscription Saxo has, with what it told of it.
type followed struct {
	Subscription
	prices told // under the stream's mu once it is one of those that are there
}

// Follow says which prices are wanted from now on, instead of those that were. They are asked for at once when the stream is
// open, and told before it returns; otherwise once it opens. Its error is that of the first subscription Saxo refuses, those
// after it being left for later: until the next Follow, or until the stream comes back.
func (s *Stream) Follow(ctx context.Context, wanted []Subscription) error {
	named := ordered[string, Subscription]{}
	for _, one := range wanted {
		named.put(one.Reference, one)
	}
	s.mu.Lock()
	s.wanted = named
	s.mu.Unlock()
	if !s.Connected() {
		return nil
	}
	return s.askPrices(ctx)
}

// Subscriptions says how many subscriptions to prices Saxo has, and how many are wanted.
func (s *Stream) Subscriptions() (active, wanted int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.active.keys), len(s.wanted.keys)
}

// Follows says whether Saxo tells the prices of a subscription, by its reference, or is about to: one that is being replaced
// by another list of instruments, or made again as Saxo asked, has ended for as long as Saxo takes to answer. It goes on doing
// so when the connection is lost: they are said again by the next one.
func (s *Stream) Follows(reference string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, active := s.active.get(reference)
	of, wanted := s.wanted.get(reference)
	return active || s.asking > 0 && wanted && len(of.UICs) > 0 || s.resets.now.is(reference) || slices.Contains(s.resets.asked, reference)
}

// lacksPrices says whether the subscriptions that are there are not those that are wanted.
func (s *Stream) lacksPrices() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	wanted := s.wanted.values()
	for _, of := range s.active.values() {
		if !slices.ContainsFunc(wanted, of.equal) {
			return true
		}
	}
	return slices.ContainsFunc(wanted, func(one Subscription) bool {
		_, there := s.active.get(one.Reference)
		return !there && len(one.UICs) > 0
	})
}

// askPrices asks for the subscriptions that are wanted and not there, once those that are there and not wanted have been
// ended.
func (s *Stream) askPrices(ctx context.Context) error {
	s.mu.Lock()
	wanted := s.wanted.values()
	active := slices.Clone(s.active.keys)
	s.asking++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.asking--
		s.mu.Unlock()
	}()
	for _, reference := range active {
		if of := s.following(reference); of == nil || !slices.ContainsFunc(wanted, of.equal) {
			if err := s.leavePrices(ctx, reference); err != nil {
				return err
			}
		}
	}
	for _, one := range wanted {
		s.mu.Lock()
		_, there := s.active.get(one.Reference)
		// The one being made again as Saxo asked is made by that task, from what is wanted then: made here too, Saxo would be asked
		// for one name twice.
		there = there || s.resets.now.is(one.Reference)
		s.mu.Unlock()
		if there {
			continue
		}
		if err := s.askPrice(ctx, one); err != nil {
			return err
		}
	}
	return nil
}

// askPrice asks for a subscription, and tells its first prices.
func (s *Stream) askPrice(ctx context.Context, of Subscription) error {
	if len(of.UICs) == 0 {
		return nil
	}
	uics := make([]string, len(of.UICs))
	for i, uic := range of.UICs {
		uics[i] = strconv.Itoa(uic)
	}
	answer, err := s.ask(ctx, saxo.InfoPriceFeed, of.Reference, pyjson.Obj(
		"AccountKey", s.Account.Key,
		"AssetType", of.AssetType,
		"FieldGroups", of.FieldGroups,
		"Uics", strings.Join(uics, ","),
	))
	if err != nil {
		return err
	}
	one := &followed{Subscription: of}
	rows, err := snapshotOf(answer)
	if err != nil {
		return err
	}
	if pyjson.Truthy(rows) {
		for row, err := range objectsIn(rows) {
			if err != nil {
				return err
			}
			if uic := row.Get("Uic"); uic != nil {
				key, err := keyOf(uic)
				if err != nil {
					return err
				}
				one.prices.put(key, row)
			}
		}
	}
	some := len(one.prices.keys) > 0
	s.mu.Lock()
	s.active.put(of.Reference, one) // now, whatever ends the wait to tell them: it is there to be ended
	s.mu.Unlock()
	if !some {
		return nil
	}
	return s.tellPrices(ctx, one)
}

// leavePrices ends a subscription, as far as Saxo lets it. Its error is that of a context that ended meanwhile.
func (s *Stream) leavePrices(ctx context.Context, reference string) error {
	if err := s.Client.Unsubscribe(ctx, saxo.InfoPriceFeed, s.contextID, reference); err != nil && ctx.Err() == nil {
		s.log.Warn(fmt.Sprintf("Failed to remove info price subscription %s: %v", reference, err))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active.drop(reference)
	return ctx.Err()
}

// takePrices takes a message about a subscription to prices, or about none the stream knows.
func (s *Stream) takePrices(ctx context.Context, m Message) error {
	s.mu.Lock()
	if now := s.resets.now; now.is(m.Reference) {
		// Being made again: what comes once the one before has ended is the new one's, kept for after its snapshot; until then, the
		// last words of the one before, which the snapshot is newer than.
		if now.ended {
			now.kept = append(now.kept, m.Payload)
		}
		s.mu.Unlock()
		return nil
	}
	of, is := s.active.get(m.Reference)
	s.mu.Unlock()
	if !is {
		s.log.Debug("Ignoring message with unknown refId=" + m.Reference)
		return nil
	}
	return s.changePrices(ctx, of, m.Payload)
}

// following is the subscription Saxo has under this name, nil for none.
func (s *Stream) following(reference string) *followed {
	s.mu.Lock()
	defer s.mu.Unlock()
	of, _ := s.active.get(reference)
	return of
}

// changePrices takes what changed of a subscription's prices, and tells them. What changes nothing waits for nobody: the
// messages after it are read at once, however long the service takes with prices it is being told.
func (s *Stream) changePrices(ctx context.Context, of *followed, payload any) error {
	changes, unexpected := changesIn(payload)
	if unexpected != "" {
		s.log.Warn("Unexpected info price payload type: " + unexpected)
		return nil
	}
	changed, err := s.changeOf(of, changes)
	if err != nil || !changed {
		return err
	}
	return s.tellPrices(ctx, of)
}

func (s *Stream) changeOf(of *followed, changes any) (changed bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return of.change(changes)
}

// change puts changes in the prices of a subscription, up to one that is no change, and says whether any was put.
func (f *followed) change(changes any) (changed bool, err error) {
	for change, err := range objectsIn(changes) {
		if err != nil {
			return changed, err
		}
		uic := change.Get("Uic")
		if uic == nil {
			continue
		}
		key, err := keyOf(uic)
		if err != nil {
			return changed, err
		}
		if row, is := f.prices.get(key); is {
			change = Merged(row, change)
		}
		f.prices.put(key, change)
		changed = true
	}
	return changed, nil
}

// tellPrices tells the service the prices of a subscription as they are once its turn comes, one telling at a time. Its error
// is that of a context that ended meanwhile: the service's own is said.
func (s *Stream) tellPrices(ctx context.Context, of *followed) error {
	if s.Prices == nil {
		return nil
	}
	if err := s.telling.take(ctx); err != nil {
		return err
	}
	defer s.telling.give()
	s.mu.Lock()
	there, _ := s.active.get(of.Reference)
	rows := of.prices.values()
	s.mu.Unlock()
	if there != of {
		return nil // it was ended while others were told
	}
	err := fault.Try(func() error { return s.Prices(ctx, Prices{of.Subscription, s.contextID, rows}) })
	if ctx.Err() == nil && err != nil {
		s.log.Error("Error in info-price subscription callback: " + fault.Told(err))
	}
	return ctx.Err()
}

// resets are the subscriptions to prices that Saxo asked to have made again.
type resets struct {
	asked   []string // those that wait for their turn, in the order Saxo asked
	running bool     // a task makes them
	now     *replacement
}

// replacement is a subscription being made again.
type replacement struct {
	reference string
	ended     bool  // the one before is
	kept      []any // what Saxo told of the new one before its snapshot was read
}

func (r *replacement) is(reference string) bool { return r != nil && r.reference == reference }

// resetPrices notes the subscriptions Saxo asks to have made again, those named or all of them, and has a task make them.
//
// Saxo often asks twice in a row. One that waits for its turn is made again once. For the one being made again now, what is
// asked before the one before it has ended can only be about that one, which is being replaced already; asked later, it may
// be about the new one, which is then made once more.
func (s *Stream) resetPrices(ctx context.Context, named any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	there := slices.Clone(s.active.keys)
	now := s.resets.now
	if now != nil && !slices.Contains(there, now.reference) {
		there = append(there, now.reference)
	}
	about := there[:0]
	for _, reference := range there {
		meant, err := isAbout(named, reference)
		if err != nil {
			return err
		}
		if meant {
			about = append(about, reference)
		}
	}
	added := 0
	for _, reference := range about {
		if slices.Contains(s.resets.asked, reference) || now.is(reference) && !now.ended {
			continue
		}
		s.resets.asked = append(s.resets.asked, reference)
		added++
	}
	if added > 0 {
		s.log.Warn(fmt.Sprintf("Resetting %d info-price subscription(s).", added))
	}
	if already := len(about) - added; already > 0 {
		s.log.Info(fmt.Sprintf("%d info-price subscription(s) asked again are being reset already.", already))
	}
	if len(s.resets.asked) > 0 && !s.resets.running {
		s.resets.running = true
		s.tasks.Go(func() { s.makeAgain(ctx) })
	}
	return nil
}

// makeAgain makes again the subscriptions Saxo asked for, one after the other. One that cannot be is said, and left until the
// stream next looks at what is wanted; the others are still made.
func (s *Stream) makeAgain(ctx context.Context) {
	for {
		s.mu.Lock()
		s.resets.now = nil
		if len(s.resets.asked) == 0 || ctx.Err() != nil {
			s.resets.running = false
			s.mu.Unlock()
			return
		}
		now := &replacement{reference: s.resets.asked[0]}
		s.resets.now, s.resets.asked = now, s.resets.asked[1:]
		s.mu.Unlock()
		if err := fault.Try(func() error { return s.replace(ctx, now) }); err != nil && ctx.Err() == nil {
			s.log.Error(fmt.Sprintf("Info-price subscription %s could not be made again: %s", now.reference, fault.Told(err)))
		}
	}
}

// replace ends a subscription and asks for the one of its name that is wanted now, if one is.
func (s *Stream) replace(ctx context.Context, now *replacement) error {
	if err := s.leavePrices(ctx, now.reference); err != nil {
		return err
	}
	s.mu.Lock()
	now.ended = true
	of, wanted := s.wanted.get(now.reference)
	s.mu.Unlock()
	if !wanted {
		return nil
	}
	if err := s.askPrice(ctx, of); err != nil {
		return err
	}
	for {
		s.mu.Lock()
		if len(now.kept) == 0 {
			s.resets.now = nil // from here on, what comes goes the usual way
			s.mu.Unlock()
			return nil
		}
		next := now.kept[0]
		now.kept = now.kept[1:]
		there, is := s.active.get(now.reference)
		s.mu.Unlock()
		if !is {
			continue
		}
		if err := s.changePrices(ctx, there, next); err != nil {
			return err
		}
	}
}
