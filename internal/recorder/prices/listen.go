package prices

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/stream"
)

const (
	infoFeed     = "info"     // the InfoPrice, which WATA reads
	tradableFeed = "tradable" // Saxo's price for trading, which it does not
)

// tokenLookedAtEvery is how often the login's token is looked at while the stream goes on: one that was renewed is handed to
// Saxo, or the stream would end with the one it was opened with. The requests take it by themselves.
const tokenLookedAtEvery = time.Minute

// connection is an open stream of Saxo's. A stream.Conn is one.
type connection interface {
	Next(ctx context.Context) (stream.Frame, error)
	Close() *stream.Closed
}

// listener hears the two prices of some turbos together, over a stream of its own.
type listener struct {
	saxo    gateway
	connect func(ctx context.Context, token, contextID string) (connection, error)
	account string
	turbos  []*turbo
	// How often Saxo is to say what changed, in milliseconds. The InfoPrice is asked as the services ask it, to be read as WATA
	// reads it.
	infoRefresh, tradableRefresh int
	amount                       *float64 // the size of the order the tradable price is asked for, Saxo's own when nil
	contextID                    string

	began      time.Time
	info       []*infoPrices
	tradable   []*tradablePrice
	quotes     []quote
	heartbeats int
	over       bool // Saxo ended the subscriptions

	mu    sync.Mutex
	notes []string
}

// infoPrices is a subscription to the InfoPrices of turbos of one type, with what it told of each so far.
type infoPrices struct {
	reference string
	rows      map[int]*pyjson.Object
}

// tradablePrice is a subscription to the tradable price of a turbo, with what it told of it so far.
type tradablePrice struct {
	reference string
	uic       int
	row       *pyjson.Object
}

func (l *listener) note(form string, values ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.notes = append(l.notes, fmt.Sprintf(form, values...))
}

// at is how many seconds ago the stream opened.
func (l *listener) at() float64 { return time.Since(l.began).Seconds() }

// listen hears the prices for some seconds, and says for how many it did: Saxo may end it sooner. Its subscriptions are
// removed whatever ends it.
func (l *listener) listen(ctx context.Context, seconds float64) (heard float64, err error) {
	token, _, err := l.saxo.Token(ctx)
	if err != nil {
		return 0, err
	}
	from, err := l.connect(ctx, token, l.contextID)
	if err != nil {
		return 0, err
	}
	defer from.Close()
	l.began = time.Now()
	beside, stop := context.WithCancel(ctx)
	var authorising sync.WaitGroup
	authorising.Go(func() { l.keepAuthorised(beside, token) })
	defer func() {
		stop()
		authorising.Wait()
		l.unsubscribe(context.WithoutCancel(ctx))
	}()
	if err := l.subscribe(ctx); err != nil {
		return 0, err
	}
	if err := l.read(ctx, from, seconds); err != nil {
		return 0, err
	}
	return pynum.Round(min(l.at(), seconds), 3), nil
}

func (l *listener) subscribe(ctx context.Context) error {
	byType := map[string][]string{}
	for _, one := range l.turbos {
		byType[one.assetType] = append(byType[one.assetType], strconv.Itoa(one.uic))
	}
	for i, assetType := range slices.Sorted(maps.Keys(byType)) {
		of := &infoPrices{fmt.Sprintf("info-%d", i+1), map[int]*pyjson.Object{}}
		answered, err := l.saxo.Subscribe(ctx, saxo.InfoPriceFeed, l.asked(of.reference, l.infoRefresh, pyjson.Obj(
			"AccountKey", l.account, "AssetType", assetType,
			// As the watchlist manager asks for it.
			"FieldGroups", []string{"Quote", "DisplayAndFormat", "InstrumentPriceDetails", "Commissions"},
			"Uics", strings.Join(byType[assetType], ","),
		)))
		if err != nil {
			if ends(ctx, err) {
				if ctx.Err() != nil {
					l.info = append(l.info, of) // cut short before its answer: Saxo may have taken it, so it is removed too
				}
				return err
			}
			l.note("Saxo refused the InfoPrice subscription of %s [%s]: %s", assetType, strings.Join(byType[assetType], ", "), err)
			continue
		}
		l.info = append(l.info, of)
		var told []int
		for _, row := range answered.In("Snapshot").Objects("Data") {
			if uic, is := pyjson.Number(row.Get("Uic")); is {
				if _, again := of.rows[int(uic)]; !again {
					told = append(told, int(uic))
				}
				of.rows[int(uic)] = row
			}
		}
		for _, uic := range told {
			l.quotes = append(l.quotes, quoteIn(of.rows[uic], infoFeed, uic, l.at()))
		}
	}
	for _, one := range l.turbos {
		if err := l.subscribeTradable(ctx, one); err != nil {
			return err
		}
	}
	return nil
}

// subscribeTradable asks for the tradable price of a turbo as often as wanted, then as often as the services ask for theirs
// when Saxo refuses that.
func (l *listener) subscribeTradable(ctx context.Context, of *turbo) error {
	reference := fmt.Sprintf("px-%d", of.uic)
	arguments := pyjson.Obj("AccountKey", l.account, "Uic", of.uic, "AssetType", of.assetType, "FieldGroups", []string{"Quote"})
	if l.amount != nil {
		arguments.Set("Amount", *l.amount)
	}
	for i, refresh := range slices.Compact([]int{l.tradableRefresh, l.infoRefresh}) {
		answered, err := l.saxo.Subscribe(ctx, saxo.PriceFeed, l.asked(reference, refresh, arguments))
		if err != nil {
			if ends(ctx, err) {
				if ctx.Err() != nil {
					l.tradable = append(l.tradable, &tradablePrice{reference: reference, uic: of.uic}) // as above
				}
				return err
			}
			l.note("Saxo refused the tradable price of %d at %d ms: %s", of.uic, refresh, err)
			continue
		}
		if i > 0 {
			l.note("The tradable price of %d was taken at %d ms.", of.uic, refresh)
		}
		price := &tradablePrice{reference, of.uic, answered.In("Snapshot")}
		if at := slices.IndexFunc(l.tradable, func(before *tradablePrice) bool { return before.reference == reference }); at >= 0 {
			l.tradable[at] = price
		} else {
			l.tradable = append(l.tradable, price)
		}
		l.quotes = append(l.quotes, quoteIn(price.row, tradableFeed, of.uic, l.at()))
		return nil
	}
	return nil
}

func (l *listener) asked(reference string, refresh int, arguments *pyjson.Object) *pyjson.Object {
	return pyjson.Obj(
		"Arguments", arguments, "ContextId", l.contextID, "ReferenceId", reference, "RefreshRate", refresh, "Format", "application/json",
	)
}

// words are what an error says: nothing, when all there is to say is that no answer came.
func words(err error) string {
	if silence, is := err.(*ask.Unanswered); is { //nolint:errorlint // one under another error is said by that one
		return silence.Words
	}
	return err.Error()
}

// ends says whether an error ends the run, and is no answer of Saxo's to be told of.
func ends(ctx context.Context, err error) bool {
	refused := (*notAllowed)(nil)
	return ctx.Err() != nil || errors.As(err, &refused)
}

// read takes what Saxo says until the time is over, or Saxo ends it.
func (l *listener) read(ctx context.Context, from connection, seconds float64) error {
	listening, over := context.WithDeadline(ctx, l.began.Add(time.Duration(seconds*float64(time.Second))))
	defer over()
	for !l.over {
		frame, err := from.Next(listening)
		switch closed := (*stream.Closed)(nil); {
		case errors.As(err, &closed):
			said := ""
			if *closed != (stream.Closed{Code: 1006}) { // which it is without a word from Saxo
				said = fmt.Sprintf(" (%d %s)", closed.Code, closed.Reason)
			}
			l.note("Saxo closed the connection after %s s%s", pynum.Fixed(l.at(), 0), said)
			return nil
		case err != nil:
			return ctx.Err() // nil once the time is over
		case frame.Text:
			continue
		}
		for message, err := range stream.Messages(frame.Data) {
			if err != nil {
				return err
			}
			l.take(message)
		}
	}
	return nil
}

// take takes one of Saxo's messages: put in what was told so far of the price it is about, whose quote is kept as it stands
// then.
func (l *listener) take(m stream.Message) {
	switch m.Reference {
	case "_heartbeat":
		l.heartbeats++
	case "_resetsubscriptions", "_disconnect":
		l.note("Saxo sent %s after %s s: the run ended there.", m.Reference, pynum.Fixed(l.at(), 0))
		l.over = true
	}
	for _, of := range l.info {
		if of.reference == m.Reference {
			l.takeInfo(of, m.Payload)
		}
	}
	for _, of := range l.tradable {
		if change, is := m.Payload.(*pyjson.Object); is && of.reference == m.Reference {
			of.row = stream.Merged(of.row, change)
			l.quotes = append(l.quotes, quoteIn(of.row, tradableFeed, of.uic, l.at()))
		}
	}
}

func (l *listener) takeInfo(of *infoPrices, payload any) {
	changes, _ := payload.([]any)
	if one, is := payload.(*pyjson.Object); is {
		changes = []any{one}
		if one.Has("Data") {
			changes = one.List("Data")
		}
	}
	for _, change := range changes {
		told, _ := change.(*pyjson.Object)
		number, is := pyjson.Number(told.Get("Uic"))
		if !is {
			continue
		}
		uic := int(number)
		of.rows[uic] = stream.Merged(of.rows[uic], told)
		l.quotes = append(l.quotes, quoteIn(of.rows[uic], infoFeed, uic, l.at()))
	}
}

// keepAuthorised hands Saxo each token the login renews meanwhile, until ctx ends.
func (l *listener) keepAuthorised(ctx context.Context, token string) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(tokenLookedAtEvery):
		}
		renewed, _, err := l.saxo.Token(ctx)
		if err == nil && renewed != token {
			if err = l.saxo.Authorise(ctx, l.contextID, renewed); err == nil {
				token = renewed
			}
		}
		switch refused := (*saxo.Refusal)(nil); {
		case err == nil:
		case ctx.Err() != nil:
			return
		case errors.As(err, &refused):
			l.note("The streaming connection's authorisation was refused (%d).", refused.Status)
		default:
			l.note("The streaming connection could not be authorised again: %s", words(err))
		}
	}
}

func (l *listener) unsubscribe(ctx context.Context) {
	remove := func(feed saxo.Feed, path, reference string) {
		if err := l.saxo.Unsubscribe(ctx, feed, l.contextID, reference); err != nil {
			l.note("A subscription could not be removed (openapi/trade/v1/%s/subscriptions/%s/%s): %s", path, l.contextID, reference, err)
		}
	}
	for _, of := range l.info {
		remove(saxo.InfoPriceFeed, "infoprices", of.reference)
	}
	for _, of := range l.tradable {
		remove(saxo.PriceFeed, "prices", of.reference)
	}
}
