package shadow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/login"
	"github.com/IOITI/wata/internal/vault"
)

// NotSent is what the journal of a shadow says of an order that would have left: a purchase ends there.
const NotSent = "wata-shadow: the order is written down, not sent"

// saleID begins the id of a sale that was not sent.
const saleID = "shadow-"

// Exchange is Saxo as a service beside the live one is given it: what is read and what is followed goes to Saxo, within a
// share of the requests of the login; an order, a cancellation and a change of the session go nowhere.
//
// It holds the client's methods that it uses, one by one, and never the client: nothing can reach the others, and the
// linker leaves them out of the program (the test of its symbols holds it).
type Exchange struct {
	budget *Budget
	// Note keeps what was not done.
	note func(kind, detail string)

	token       func(context.Context) (string, bool, error)
	subscribe   func(context.Context, saxo.Feed, *pyjson.Object) (*pyjson.Object, error)
	unsubscribe func(context.Context, saxo.Feed, string, string) error
	authorise   func(context.Context, string, string) error
	account     func(context.Context) (saxo.Account, error)
	balance     func(context.Context, saxo.Account) (saxo.Balance, error)
	session     func(context.Context) (saxo.Session, error)
	positions   func(context.Context, saxo.Account) ([]saxo.Position, error)
	closed      func(context.Context, saxo.Account, int, int) ([]saxo.ClosedPosition, error)
	openOrders  func(context.Context, saxo.Account) ([]saxo.OpenOrder, error)
	instruments func(context.Context, *pyjson.Object) ([]*pyjson.Object, error)
	infoPrices  func(context.Context, *pyjson.Object) ([]*pyjson.Object, error)
	details     func(context.Context, saxo.Account, int, string) (*pyjson.Object, error)
	listed      func(context.Context, *pyjson.Object) ([]*pyjson.Object, error)
	close       func()

	mu    sync.Mutex
	sales int
	sold  map[int]string // the sales not sent, by the instrument, while Saxo lists a position of it
}

// NewExchange makes one. Nothing is asked before the first request.
func NewExchange(environment saxo.Environment, tokens saxo.Tokens, budget *Budget, note func(kind, detail string), log *slog.Logger) *Exchange {
	c := saxo.NewClient(saxo.Options{Environment: environment, Tokens: tokens, Log: log, Allowed: budget.allowed})
	return &Exchange{
		budget: budget, note: note, sold: map[int]string{},
		token: c.Token, subscribe: c.Subscribe, unsubscribe: c.Unsubscribe, authorise: c.Authorise, account: c.Account,
		balance: c.Balance, session: c.Session, positions: c.Positions, closed: c.ClosedPositions, openOrders: c.OpenOrders,
		instruments: c.Instruments, infoPrices: c.InfoPrices, details: c.InstrumentDetails, listed: c.InstrumentsDetails, close: c.Close,
	}
}

// allowed lets a request leave only when it reads, or keeps a subscription of the shadow's own. It is the second net under
// Place and Cancel: the client asks it of every request.
func (b *Budget) allowed(method, path string) error {
	reads := method == http.MethodGet && slices.ContainsFunc([]string{
		"openapi/port/v1/", "openapi/ref/v1/", "openapi/trade/v1/infoprices/", "openapi/root/v1/sessions/capabilities/",
	}, func(under string) bool { return strings.HasPrefix(path, under) })
	follows := (method == http.MethodPost || method == http.MethodDelete) && slices.ContainsFunc([]string{
		"openapi/port/v1/positions/subscriptions", "openapi/trade/v1/infoprices/subscriptions",
	}, func(under string) bool { return path == under || strings.HasPrefix(path, under+"/") })
	if (reads || follows) && !strings.Contains(path, "..") {
		return nil
	}
	b.mu.Lock()
	b.refused++
	b.mu.Unlock()
	return fmt.Errorf("wata-shadow sends no %s to %s", method, path)
}

// Place writes the order down and sends nothing. A purchase fails with NotSent: what follows it cannot be doubled. A sale
// is answered as taken, so that what follows it (the purchase, the wait for its end) goes as the live one's does.
func (e *Exchange) Place(_ context.Context, _ string, order *pyjson.Object) (*pyjson.Object, error) {
	side := order.Text("BuySell")
	e.note("order", fmt.Sprintf("%s %s of %s", side, pytext.Str(order.Get("Amount")), pytext.Str(order.Get("Uic"))))
	if side != string(saxo.Sell) {
		return nil, errors.New(NotSent)
	}
	uic, _ := pyjson.Whole(order.Get("Uic"))
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sales++
	id := saleID + strconv.Itoa(e.sales)
	e.sold[int(uic)] = id
	return pyjson.Obj("OrderId", id), nil
}

// Cancel writes down what would have been cancelled.
func (e *Exchange) Cancel(_ context.Context, _ string, _ saxo.Account, orderIDs string) (*pyjson.Object, error) {
	e.note("cancel", "orders "+orderIDs)
	return &pyjson.Object{}, nil
}

// TakeFullTrading writes down that the full level would have been asked for.
func (e *Exchange) TakeFullTrading(context.Context) error {
	e.note("session", "the full trading level would be asked for")
	return nil
}

// Close closes the connections that carry no request.
func (e *Exchange) Close() { e.close() }

// ask takes a request from the share, then makes it.
func ask[T any](ctx context.Context, e *Exchange, request func() (T, error)) (T, error) {
	if err := e.budget.Take(ctx); err != nil {
		var none T
		return none, err
	}
	return request()
}

// Token is the login's token as the live services keep it: it costs Saxo nothing.
func (e *Exchange) Token(ctx context.Context) (string, bool, error) { return e.token(ctx) }

// Account is the one WATA trades on.
func (e *Exchange) Account(ctx context.Context) (saxo.Account, error) {
	return ask(ctx, e, func() (saxo.Account, error) { return e.account(ctx) })
}

// Balance reads it.
func (e *Exchange) Balance(ctx context.Context, account saxo.Account) (saxo.Balance, error) {
	return ask(ctx, e, func() (saxo.Balance, error) { return e.balance(ctx, account) })
}

// Session reads the level Saxo serves it at.
func (e *Exchange) Session(ctx context.Context) (saxo.Session, error) {
	return ask(ctx, e, func() (saxo.Session, error) { return e.session(ctx) })
}

// Positions reads what Saxo holds. The sale of an instrument no position is left of is forgotten.
func (e *Exchange) Positions(ctx context.Context, account saxo.Account) ([]saxo.Position, error) {
	held, err := ask(ctx, e, func() ([]saxo.Position, error) { return e.positions(ctx, account) })
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for uic := range e.sold {
		if !slices.ContainsFunc(held, func(p saxo.Position) bool { return p.UIC != nil && *p.UIC == uic }) {
			delete(e.sold, uic)
		}
	}
	return held, nil
}

// ClosedPositions reads the positions Saxo closed.
func (e *Exchange) ClosedPositions(ctx context.Context, account saxo.Account, top, skip int) ([]saxo.ClosedPosition, error) {
	return ask(ctx, e, func() ([]saxo.ClosedPosition, error) { return e.closed(ctx, account, top, skip) })
}

// OpenOrders are those working at Saxo, and the sales not sent, so that a position whose sale was decided is held as
// claimed until Saxo lists it no longer: the live one is not decided again every second.
func (e *Exchange) OpenOrders(ctx context.Context, account saxo.Account) ([]saxo.OpenOrder, error) {
	orders, err := ask(ctx, e, func() ([]saxo.OpenOrder, error) { return e.openOrders(ctx, account) })
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for uic, id := range e.sold {
		orders = append(orders, saxo.OpenOrder{ID: id, Side: saxo.Sell, UIC: uic})
	}
	return orders, nil
}

// Instruments, InfoPrices and InstrumentDetails are what a turbo is searched with.
func (e *Exchange) Instruments(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	return ask(ctx, e, func() ([]*pyjson.Object, error) { return e.instruments(ctx, query) })
}

// InfoPrices reads their prices.
func (e *Exchange) InfoPrices(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	return ask(ctx, e, func() ([]*pyjson.Object, error) { return e.infoPrices(ctx, query) })
}

// InstrumentDetails reads one's.
func (e *Exchange) InstrumentDetails(ctx context.Context, account saxo.Account, uic int, assetType string) (*pyjson.Object, error) {
	return ask(ctx, e, func() (*pyjson.Object, error) { return e.details(ctx, account, uic, assetType) })
}

// InstrumentsDetails reads those of a list.
func (e *Exchange) InstrumentsDetails(ctx context.Context, query *pyjson.Object) ([]*pyjson.Object, error) {
	return ask(ctx, e, func() ([]*pyjson.Object, error) { return e.listed(ctx, query) })
}

// Subscribe, Unsubscribe and Authorise keep the shadow's own stream.
func (e *Exchange) Subscribe(ctx context.Context, feed saxo.Feed, asked *pyjson.Object) (*pyjson.Object, error) {
	return ask(ctx, e, func() (*pyjson.Object, error) { return e.subscribe(ctx, feed, asked) })
}

// Unsubscribe ends one.
func (e *Exchange) Unsubscribe(ctx context.Context, feed saxo.Feed, contextID, reference string) error {
	_, err := ask(ctx, e, func() (struct{}, error) { return struct{}{}, e.unsubscribe(ctx, feed, contextID, reference) })
	return err
}

// Authorise gives the stream the token.
func (e *Exchange) Authorise(ctx context.Context, contextID, token string) error {
	_, err := ask(ctx, e, func() (struct{}, error) { return struct{}{}, e.authorise(ctx, contextID, token) })
	return err
}

// Budget is the share of the login's requests a shadow may make: Saxo counts them with the live services', 120 a minute.
type Budget struct {
	per int

	mu                   sync.Mutex
	made                 []time.Time // those of the last minute
	asked, refused, held int64
	waited               time.Duration
}

// The share of a shadow, and the most one may be given.
const (
	RequestsAMinute = 20
	mostRequests    = 40
)

// NewBudget makes one of so many requests a minute, from 1 to 40.
func NewBudget(per int) (*Budget, error) {
	if per < 1 || per > mostRequests {
		return nil, fmt.Errorf("%d requests a minute: a shadow is given from 1 to %d", per, mostRequests)
	}
	return &Budget{per: per}, nil
}

// Take waits until a request may be made.
func (b *Budget) Take(ctx context.Context) error {
	began := time.Now()
	for {
		b.mu.Lock()
		now := time.Now()
		for len(b.made) > 0 && now.Sub(b.made[0]) >= time.Minute {
			b.made = b.made[1:]
		}
		if len(b.made) < b.per {
			b.made = append(b.made, now)
			b.asked++
			b.waited += now.Sub(began)
			b.mu.Unlock()
			return nil
		}
		wait := time.Minute - now.Sub(b.made[0])
		b.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// Used gives how many requests were made, how long they waited for their turn, and how many were refused.
func (b *Budget) Used() (asked int64, waited time.Duration, refused int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.asked, b.waited, b.refused
}

const (
	// tokenMargin is how long before its end a borrowed token is still used: the live services renew theirs two minutes
	// before, once one of them asks.
	tokenMargin = 15 * time.Second
	tokenLooked = 2 * time.Second
	tokenWaited = 10 * time.Minute
)

// Tokens gives the token the live services keep in their row, and renews none.
type Tokens struct {
	Rows interface {
		SaxoTokens(ctx context.Context, environment string) (postgres.SaxoTokens, error)
	}
	Environment, Role string
	Keys              vault.Keys
}

// Token waits for the live services to have renewed when the one in the row has ended.
func (t Tokens) Token(ctx context.Context) (string, error) {
	for began := time.Now(); ; {
		token, _, err := login.Borrowed(ctx, t.Rows, t.Environment, t.Role, t.Keys, tokenMargin)
		if token != "" {
			return token, nil
		}
		if time.Since(began) >= tokenWaited {
			return "", errors.Join(errors.New("the services' login holds no token that is good, and wata-shadow renews none"), err)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(tokenLooked):
		}
	}
}
