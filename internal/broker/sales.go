package broker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/saxo"
)

// AtOnce is how many positions are being sold at a time, at most.
const AtOnce = 3

// The waits before each look for a position just sold among those Saxo closed: a second and a half in all, and longer when
// nothing waits for it.
var (
	looksForClosure = []time.Duration{200 * time.Millisecond, 300 * time.Millisecond, 500 * time.Millisecond, 500 * time.Millisecond}
	looksAtLeisure  = append(slices.Clone(looksForClosure), time.Second, 2*time.Second, 3*time.Second)
)

// Tables are the rows of the positions, which Sales reads and completes (postgres.DB).
type Tables interface {
	OpenPositions(ctx context.Context) ([]postgres.OpenPosition, error)
	RecordClosure(ctx context.Context, positionID string, c postgres.Closure) error
	RecordLoss(ctx context.Context, at time.Time) error
	BestOf(ctx context.Context, positionID string) (float64, error)
	PercentToday(ctx context.Context) (float64, error)
}

// Sales sells the positions WATA manages, each once at a time whoever decides it, and writes down how each ended.
type Sales struct {
	Broker *Broker
	Tables Tables
	// Say sends a message to the operator.
	Say func(ctx context.Context, text string) error
	// Cooldown is how many minutes no position is opened for after a loss: it is only said here.
	Cooldown pynum.Number
	// Enough is the result of the day, in percent, from which its report is asked at once (Report), nil when it waits for
	// the evening. The day is Zone's.
	Enough *float64
	Report func(ctx context.Context) error
	Zone   *time.Location
	Log    *slog.Logger
	// Between keeps another service from selling the same position at the same moment, nil for one that sells alone.
	Between Claims

	mu       sync.Mutex
	underWay map[string]bool
	ended    map[string]bool // those Saxo lists among the closed ones
	reported pytime.Date     // the last day whose report was asked early
	booking  program.Background
}

// Claims are what the services that sell share (postgres.Claims).
type Claims interface {
	Take(ctx context.Context, positionID string) (mine bool)
	Give(positionID string)
}

// ErrElsewhere is a sale that was not sent, since another service is selling the position.
var ErrElsewhere = errors.New("another service of WATA is selling it")

func (s *Sales) log() *slog.Logger { return logging.Named(s.Log, "src.trade.async_services") }

// Claim takes a position to sell it: it says no when it is being sold already, or was. Its row says that it is open until its end
// is written down, so that only this keeps it from being sold twice. Who took it gives it back (Release) when the sale
// failed; once Saxo has the order, Book and BookLater do, when they have written how it ended.
func (s *Sales) Claim(positionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.underWay[positionID] || s.ended[positionID] {
		return false
	}
	if s.underWay == nil {
		s.underWay = map[string]bool{}
	}
	s.underWay[positionID] = true
	return true
}

// Ended says whether Saxo listed a position among the closed ones as its end was looked for: a list of before may hold it
// still.
func (s *Sales) Ended(positionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended[positionID]
}

func (s *Sales) hasEnded(positionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended == nil {
		s.ended = map[string]bool{}
	}
	s.ended[positionID] = true
}

// Release gives back a position that was taken to be sold.
func (s *Sales) Release(positionID string) {
	s.mu.Lock()
	delete(s.underWay, positionID)
	s.mu.Unlock()
	if s.Between != nil {
		s.Between.Give(positionID)
	}
}

// UnderWay says whether a position is being sold, or was and its end is not written down yet.
func (s *Sales) UnderWay(positionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.underWay[positionID]
}

// Sell sells a position at the market, once the orders that rest on it, such as its protective stop, are taken back: one
// left there would compete with the sale. It gives the trace of the sale, for its end to be marked in.
//
// Nothing but a sale that Saxo did not take is an error: anything else said as one would be read as a sale that failed, and
// the position would be sold a second time. A fault on the way to it is one, as nothing left; so is ErrElsewhere.
func (s *Sales) Sell(ctx context.Context, p saxo.Position, positionID, direction, reason string) (trace *Trace, err error) {
	err = fault.Try(func() error {
		trace, err = s.sell(ctx, p, positionID, direction, reason)
		return err
	})
	return trace, err
}

func (s *Sales) sell(ctx context.Context, p saxo.Position, positionID, direction, reason string) (*Trace, error) {
	if s.Between != nil && !s.Between.Take(ctx, positionID) {
		return nil, ErrElsewhere
	}
	why := Why{Purpose: ToClose, PositionID: positionID, Direction: direction, Reason: reason, Instrument: p.Instrument}
	if p.Bid.Known {
		bid := p.Bid.Float()
		why.PriceSeen = &bid
	}
	if len(p.Resting) > 0 {
		if err := s.Broker.Cancel(ctx, joined(p.Resting), why); err != nil && ctx.Err() != nil {
			return nil, err
		}
	}
	sale, err := p.Sale()
	if err != nil {
		return nil, err
	}
	trace := NewTrace(ToClose, positionID)
	trace.Sent()
	id, err := s.Broker.Order(ctx, sale, why)
	if err != nil {
		return nil, err
	}
	trace.Accepted(id)
	fault.Guard(s.log(), "Could not keep the sell order of position "+positionID, func() { // Saxo has it: no failure from here on
		amount := int(math.Abs(math.Trunc(sale.Amount.Float())))
		s.Broker.records.Keep(trace, &postgres.Order{
			ID: id, Direction: direction, Side: string(sale.Side), Kind: "close", Type: "Market", Amount: &amount, SentAt: trace.SentAt(),
			PositionID: positionID, Price: why.PriceSeen,
			Instrument: postgres.Instrument{Name: p.Name, Symbol: p.Symbol, Currency: p.Currency, UIC: p.UIC},
		})
	})
	return trace, nil
}

// Book writes down how a position whose sale Saxo took ended, once Saxo lists it among the closed ones, and says it to the
// operator. It gives the position back, found or not.
func (s *Sales) Book(ctx context.Context, positionID, reason string, trace *Trace) {
	s.book(ctx, positionID, reason, trace, looksForClosure)
}

// BookLater does it beside what follows, and looks for longer.
func (s *Sales) BookLater(positionID, reason string, trace *Trace) {
	s.booking.Go(s.log(), "Error updating closed position "+positionID, func() { s.book(context.Background(), positionID, reason, trace, looksAtLeisure) })
}

// Beside does something nothing waits for but the stop of the service: a message sent while other positions are to be sold.
func (s *Sales) Beside(failed string, work func()) { s.booking.Go(s.log(), failed, work) }

// Wait gives what goes on beside a time to end in, at a stop.
func (s *Sales) Wait(within time.Duration) { s.booking.Wait(within) }

func (s *Sales) book(ctx context.Context, positionID, reason string, trace *Trace, looks []time.Duration) {
	defer s.Release(positionID)
	if err := fault.Try(func() error { return s.booked(ctx, positionID, reason, trace, looks) }); err != nil {
		s.log().Error(fmt.Sprintf("Error updating closed position %s: %s", positionID, fault.Told(err)))
		trace.Failed(Words(err), nil) // which counts only when the looking itself failed
		s.Broker.records.Keep(trace, nil)
	}
}

func (s *Sales) booked(ctx context.Context, positionID, reason string, trace *Trace, looks []time.Duration) error {
	closed, found, err := s.closure(ctx, positionID, trace, looks)
	if err != nil {
		return err
	}
	if !found {
		s.log().Warn(fmt.Sprintf("Closed position %s not found in API.", positionID))
		trace.GaveUp("Not among Saxo's closed positions", nil)
		s.Broker.records.Keep(trace, nil)
		return nil
	}
	s.hasEnded(positionID)
	trace.Confirmed("")
	s.Broker.records.Keep(trace, nil)

	end, err := ClosureOf(closed, reason)
	if err != nil {
		return err
	}
	if err := s.Tables.RecordClosure(ctx, positionID, end); err != nil {
		return err
	}
	if end.Percent != nil && *end.Percent < 0 {
		s.Lost(ctx)
	}
	best, err := s.Tables.BestOf(ctx, positionID)
	if err != nil {
		return err
	}
	today, err := s.Tables.PercentToday(ctx)
	if err != nil {
		return err
	}
	name, percent := "N/A", "None"
	if closed.Raw.In("DisplayAndFormat").Has("Description") {
		name = cmp.Or(closed.Raw.In("DisplayAndFormat").Text("Description"), "None")
	}
	if end.Percent != nil {
		percent = pynum.Repr(*end.Percent)
	}
	err = s.Say(ctx, fmt.Sprintf(`--- CLOSED POSITION ---
Instrument: %s
Open: %s → Close: %s
Amount: %s | P/L: %s
Perf: %s%% | Max during trade: %s%%
Reason: %s
Today realized: %s%%`, name, closed.OpenPrice, closed.ClosePrice, closed.Amount, closed.Profit, percent, pynum.Repr(best), reason, pynum.Repr(today)))
	if err != nil {
		return err
	}
	s.reportEarly(ctx, today)
	return nil
}

// closure looks for a position among those Saxo closed.
func (s *Sales) closure(ctx context.Context, positionID string, trace *Trace, looks []time.Duration) (closed saxo.ClosedPosition, found bool, err error) {
	for _, wait := range looks {
		if err := pause.For(ctx, wait); err != nil {
			return closed, false, err
		}
		last, err := s.Broker.ClosedPositions(ctx, 50)
		if err != nil {
			return closed, false, err
		}
		trace.Looked()
		if at := slices.IndexFunc(last, func(one saxo.ClosedPosition) bool { return one.PositionID == positionID }); at >= 0 {
			return last[at], true, nil
		}
	}
	return closed, false, nil
}

// ClosureOf is the end of a position that Saxo closed, as its row takes it.
func ClosureOf(closed saxo.ClosedPosition, reason string) (postgres.Closure, error) {
	end := postgres.Closure{Reason: reason}
	price, opened, amount := closed.ClosePrice.Float(), closed.OpenPrice.Float(), closed.Amount.Float()
	if closed.ClosePrice.Known {
		end.Price = &price
	}
	if closed.Profit.Known {
		profit := closed.Profit.Float()
		end.Profit = &profit
	}
	if price != 0 && opened != 0 {
		percent := rules.Result(opened, price)
		end.Percent = &percent
	}
	if price != 0 && amount != 0 {
		total := price * amount
		end.Total = &total
	}
	var err error
	end.At, err = postgres.Moment(closed.ClosedAt, "execution_time_close")
	return end, err
}

// Lost notes that a position was sold at a loss now, from which no other is opened for a while. A row that cannot be
// written holds nothing back.
func (s *Sales) Lost(ctx context.Context) {
	now := pytime.Now()
	if s.Tables.RecordLoss(ctx, now) == nil {
		s.Log.Info(fmt.Sprintf("Loss recorded at %s. Cooldown of %s minutes activated.", pytime.Text(now), s.Cooldown))
	}
}

// reportEarly asks for the report of a day whose result has reached what is enough, once a day.
func (s *Sales) reportEarly(ctx context.Context, result float64) {
	if s.Report == nil || s.Enough == nil || result < *s.Enough {
		return
	}
	day := pytime.DateOf(time.Now().In(s.Zone))
	s.mu.Lock()
	already := s.reported == day
	s.reported = day
	s.mu.Unlock()
	if already {
		return
	}
	s.log().Info(fmt.Sprintf("Daily profit %.2f%% reached target (%.2f%%) — triggering early daily stats.", result, *s.Enough))
	if err := s.Report(ctx); err != nil {
		s.log().Error(fmt.Sprintf("Failed to trigger early daily stats: %s", err))
	}
}

// Which says the positions to sell, all of them when it says nothing.
type Which struct {
	Direction string // long or short: those alone
	But       string // the position to keep: the one just opened
}

func (w Which) names(one postgres.OpenPosition) bool {
	return (w.Direction == "" || one.Direction == w.Direction) && (w.But == "" || one.ID != w.But)
}

// Closing is what came of selling the positions held, in the order it was known.
type Closing struct {
	Sold      []string // those whose order Saxo took
	Failed    int      // the sales that went wrong
	Unsold    []Unsold // what is still to be sold: the position monitor takes it over
	NotListed []string // open in WATA's rows and not at Saxo, which the reconciliation settles
	Elsewhere []string // those another service is selling
	Unread    error    // why Saxo's positions could not be read: none was sold, and all are Unsold
}

// Unsold is a position that was to be sold and is still held.
type Unsold struct{ PositionID, Direction, Reason, Why string }

// Close sells the positions held, for a signal. later returns as soon as Saxo has the orders: how each ended is then
// written down beside, and does not hold back the order that follows. Its error is that nobody knows what WATA manages.
func (s *Sales) Close(ctx context.Context, which Which, later bool) (*Closing, error) {
	shown := func(text string) string { return cmp.Or(text, "None") }
	s.log().Info(fmt.Sprintf("--- Closing positions (filter=%s, exclude=%s, only=None) ---", shown(which.Direction), shown(which.But)))
	reason := fmt.Sprintf("Explicit Close (%s)", cmp.Or(which.Direction, "All"))
	managed, err := s.Tables.OpenPositions(ctx)
	if err != nil || len(managed) == 0 {
		return &Closing{}, err
	}
	at, err := s.Broker.Positions(ctx)
	if err != nil {
		s.log().Error(fmt.Sprintf("Failed to get API positions for closure: %s", err))
		return s.unread(managed, which, reason, err), nil
	}
	held := map[string]saxo.Position{}
	for _, one := range at {
		held[one.ID] = one
	}
	all, noting := &Closing{}, sync.Mutex{}
	note := func(what func(c *Closing)) {
		noting.Lock()
		defer noting.Unlock()
		what(all)
	}
	program.InTurn(managed, AtOnce, func(_ int, one postgres.OpenPosition, onItsWay func()) {
		if !which.names(one) {
			return
		}
		position, there := held[one.ID]
		if !there {
			note(func(c *Closing) { c.NotListed = append(c.NotListed, one.ID) })
			return
		}
		s.closeOne(ctx, position, Unsold{PositionID: one.ID, Direction: one.Direction, Reason: reason}, later, onItsWay, note)
	})
	s.log().Info(fmt.Sprintf("Closure done. Initiated=%d, Errors=%d, Not closed=%d, Not listed=%d", len(all.Sold), all.Failed, len(all.Unsold), len(all.NotListed)))
	return all, nil
}

// unread is a closing that could not see what Saxo holds: what it was to sell is still to be sold, by whoever tries again.
func (s *Sales) unread(managed []postgres.OpenPosition, which Which, reason string, err error) *Closing {
	all := &Closing{Unread: err}
	for _, one := range managed {
		if which.names(one) && !s.UnderWay(one.ID) {
			all.Unsold = append(all.Unsold, Unsold{one.ID, one.Direction, reason, "Saxo's positions could not be read: " + Words(err)})
		}
	}
	return all
}

// closeOne sells a position that WATA manages and Saxo holds, and notes what came of it.
func (s *Sales) closeOne(ctx context.Context, held saxo.Position, one Unsold, later bool, onItsWay func(), note func(func(c *Closing))) {
	if s.UnderWay(one.PositionID) {
		return
	}
	if !held.CanBeClosed {
		one.Why = "Saxo says it cannot be closed now"
		note(func(c *Closing) { c.Unsold = append(c.Unsold, one) })
		return
	}
	if !s.Claim(one.PositionID) {
		return
	}
	trace, err := s.Sell(saxo.WhenInLine(ctx, onItsWay), held, one.PositionID, one.Direction, one.Reason)
	onItsWay()
	if errors.Is(err, ErrElsewhere) {
		s.Release(one.PositionID)
		s.log().Info(fmt.Sprintf("Position %s is being sold by another service.", one.PositionID))
		note(func(c *Closing) { c.Elsewhere = append(c.Elsewhere, one.PositionID) })
		return
	}
	if err != nil {
		s.Release(one.PositionID)
		s.log().Error(fmt.Sprintf("Failed closing %s: %s", one.PositionID, err))
		if told := s.Say(ctx, fmt.Sprintf("ERROR closing %s: %s", one.PositionID, err)); told != nil {
			// The position is handed over all the same: what could not be said must not lose it.
			s.log().Error(fmt.Sprintf("Could not say that %s is not sold: %s", one.PositionID, told))
		}
		one.Why = Words(err)
		note(func(c *Closing) {
			c.Failed++
			c.Unsold = append(c.Unsold, one)
		})
		return
	}
	note(func(c *Closing) { c.Sold = append(c.Sold, one.PositionID) })
	if later {
		s.BookLater(one.PositionID, one.Reason, trace)
	} else {
		s.Book(ctx, one.PositionID, one.Reason, trace)
	}
}

func sorted(ids map[string]bool) []any {
	all := make([]any, 0, len(ids))
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		all = append(all, id)
	}
	return all
}

func joined(ids []string) string {
	all := ids[0]
	for _, id := range ids[1:] {
		all += "," + id
	}
	return all
}
