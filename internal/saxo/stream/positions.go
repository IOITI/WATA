package stream

import (
	"context"
	"fmt"
	"slices"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
)

// deleted marks a thing that left the list a subscription tells of, a position sold: the change holds its id and this, true,
// as Saxo's own client library names it (openapi-clientlib-js, OPENAPI_DELETE_PROPERTY). Until v0.99.1 it was merged as any
// other field: a position sold stayed there with its last values, and its sale was tried again 100 times (2026-11-23).
const deleted = "__meta_deleted"

// askPositions asks for the positions the account holds, and to be told what becomes of them.
func (s *Stream) askPositions(ctx context.Context) error {
	answer, err := s.ask(ctx, saxo.PositionFeed, s.positionsAs, pyjson.Obj(
		"AccountKey", s.Account.Key,
		"ClientKey", s.Account.ClientKey,
		"FieldGroups", []string{"PositionBase", "PositionView", "DisplayAndFormat", "ExchangeInfo"},
	))
	if err != nil {
		return err
	}
	now, err := heldIn(answer)
	if err != nil {
		return err
	}
	s.mu.Lock()
	// An empty list says something once others were held: they were sold meanwhile.
	some := len(now.keys) > 0 || len(s.held.keys) > 0
	if s.held = now; some {
		s.changes++
	}
	s.mu.Unlock()
	s.log.Info(fmt.Sprintf("Position subscription created (refId=%s). Snapshot: %d positions.", s.positionsAs, len(now.keys)))
	s.moved = s.moved || some
	s.subscribed = true
	return nil
}

// heldIn are the positions of a snapshot, which take the place of those held before.
func heldIn(answer *pyjson.Object) (held told, err error) {
	positions, err := snapshotOf(answer)
	if err != nil {
		return held, err
	}
	for position, err := range objectsIn(positions) {
		if err != nil {
			return held, err
		}
		if id := position.Get("PositionId"); pyjson.Truthy(id) {
			key, err := keyOf(id)
			if err != nil {
				return held, err
			}
			held.put(key, position)
		}
	}
	return held, nil
}

// snapshotOf is the list of what a subscription is about, as it is when it begins.
func snapshotOf(answer *pyjson.Object) (any, error) {
	snapshot, err := partOf(answer, "Snapshot")
	if err != nil || !snapshot.Has("Data") {
		return []any(nil), err
	}
	return snapshot.Get("Data"), nil
}

// changesIn are what a message says changed: a list of things, one alone, or either under Data. It says what the message is
// when it is none of these.
func changesIn(payload any) (changes any, unexpected string) {
	switch payload := payload.(type) {
	case *pyjson.Object:
		if payload.Has("Data") {
			return payload.Get("Data"), ""
		}
		return []any{payload}, ""
	case []any:
		return payload, ""
	case []byte:
		return nil, "<class 'bytes'>"
	}
	return nil, "<class '" + pyjson.TypeName(payload) + "'>"
}

// leavePositions ends the positions' subscription, and gives the next one another name: what Saxo still says of the one
// before is no longer listened to.
func (s *Stream) leavePositions(ctx context.Context) error {
	if _, err := s.token(ctx); err != nil {
		return err
	}
	before := s.positionsAs
	s.positionsAs = s.name("pos")
	s.subscribed = false
	return s.Client.Unsubscribe(ctx, saxo.PositionFeed, s.contextID, before)
}

// takePositions takes what changed of the positions.
func (s *Stream) takePositions(payload any) error {
	changes, unexpected := changesIn(payload)
	if unexpected != "" {
		s.log.Warn("Unexpected position payload type: " + unexpected)
		return nil
	}
	s.mu.Lock() // whoever is told the positions meanwhile is told none of this, or all of it
	defer s.mu.Unlock()
	moved := false
	for change, err := range objectsIn(changes) {
		if err != nil {
			return err
		}
		changed, err := s.takePosition(change)
		if err != nil {
			return err
		}
		moved = moved || changed
	}
	if moved {
		s.changes++
		s.moved = true
	}
	return nil
}

// takePosition takes what changed of a position, and says whether it changed what is held. mu is held.
func (s *Stream) takePosition(change *pyjson.Object) (bool, error) {
	id := change.Get("PositionId")
	if !pyjson.Truthy(id) {
		return false, nil
	}
	key, err := keyOf(id)
	if err != nil {
		return false, err
	}
	held, is := s.held.get(key)
	if pyjson.Truthy(change.Get(deleted)) { // Saxo no longer lists it: sold, by WATA or by anyone else
		if is {
			s.log.Info(fmt.Sprintf("Position %s removed from the stream: Saxo deleted it.", pytext.Str(id)))
		}
		return s.held.drop(key), nil
	}
	status, err := statusOf(change, held)
	if err != nil {
		return false, err
	}
	if status == "Closed" || status == "Closing" {
		if is {
			s.log.Info(fmt.Sprintf("Position %s removed from stream cache (status=%s).", pytext.Str(id), status))
		}
		return s.held.drop(key), nil
	}
	if is {
		change = Merged(held, change)
	}
	s.held.put(key, change)
	return true, nil
}

// statusOf is a position's status, that of the change when it says one.
func statusOf(change, held *pyjson.Object) (any, error) {
	for _, said := range [...]*pyjson.Object{change, held} {
		base, err := partOf(said, "PositionBase")
		if err != nil {
			return nil, err
		}
		if status := base.Get("Status"); pyjson.Truthy(status) {
			return status, nil
		}
	}
	return nil, nil
}

// Forget drops positions that Saxo sold although the stream never said so, as the service found out another way, and tells
// those held without them. It gives those it dropped, in order.
func (s *Stream) Forget(positions ...string) []string {
	gone := []string{}
	s.mu.Lock()
	for _, id := range positions {
		if s.held.drop(id) {
			gone = append(gone, id)
			s.changes++
		}
	}
	s.mu.Unlock()
	if len(gone) > 0 {
		slices.Sort(gone)
		s.log.Info(fmt.Sprintf("Positions %s dropped from the stream: Saxo sold them.", pytext.ReprOf(gone)))
		s.sayChanged()
	}
	return gone
}

// sayMoved has the positions told if what was read since the last time changed them.
func (s *Stream) sayMoved() {
	if s.moved {
		s.moved = false
		s.sayChanged()
	}
}

// sayChanged has the positions told, once those that are being told have been.
func (s *Stream) sayChanged() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// tellPositions tells the service the positions held, each time they changed.
func (s *Stream) tellPositions(ctx context.Context) {
	for known := 0; ctx.Err() == nil; {
		select {
		case <-s.changed:
		case <-ctx.Done():
			return
		}
		s.mu.Lock()
		rows, changes := s.held.values(), s.changes
		s.mu.Unlock()
		if changes == known {
			continue // told already, with a change before
		}
		known = changes
		err := fault.Try(func() error {
			held := make([]saxo.Position, len(rows))
			for i, row := range rows {
				held[i] = saxo.PositionOf(row)
			}
			return s.Positions(ctx, held)
		})
		if err != nil && ctx.Err() == nil {
			s.log.Error("Error in positions-update callback: " + fault.Told(err))
		}
	}
}
