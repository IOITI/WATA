package saxo

import (
	"context"
	"net/http"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// Account is one of the accounts of WATA's login at Saxo. Its two keys are secrets: a service that reads them keeps them
// out of its logs (logging.Secrets).
type Account struct {
	ID, Key             string
	ClientID, ClientKey string
}

func whichAccounts() request {
	return request{name: "AccountsMe", method: http.MethodGet, path: "openapi/port/v1/accounts/me", want: http.StatusOK}
}

// Accounts are those of the login, what Saxo does not say of one left empty.
func (c *Client) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := c.list(ctx, whichAccounts())
	return each(rows, accountOf), err
}

// Account is the one WATA trades on: the first of the login's. Its error says what Saxo left out of its answer, in the words
// the services stop with when they start.
func (c *Client) Account(ctx context.Context) (Account, error) {
	answered, err := c.ask(ctx, whichAccounts())
	if err != nil {
		return Account{}, err
	}
	return firstAccount(answered)
}

// ErrNoAccount is a login that Saxo gives no account for.
var ErrNoAccount error = &odd{"IndexError", "list index out of range"}

func firstAccount(answered any) (Account, error) {
	data, err := item(answered, "Data")
	if err != nil {
		return Account{}, err
	}
	all, is := data.([]any)
	if !is {
		return Account{}, noParts(data)
	}
	if len(all) == 0 {
		return Account{}, ErrNoAccount
	}
	for _, name := range [...]string{"ClientId", "ClientKey", "AccountId", "AccountKey"} {
		if _, err := item(all[0], name); err != nil {
			return Account{}, err
		}
	}
	return accountOf(all[0].(*pyjson.Object)), nil
}

func accountOf(raw *pyjson.Object) Account {
	return Account{
		ID: text(raw.Get("AccountId")), Key: text(raw.Get("AccountKey")),
		ClientID: text(raw.Get("ClientId")), ClientKey: text(raw.Get("ClientKey")),
	}
}

// Balance is the cash that can be spent, and what the account is worth: cash and positions.
type Balance struct {
	SpendingPower, TotalValue Figure
}

// What a balance is worth nothing without, by who asked for it: the trader sizes an order on the spending power, the day's
// report keeps the total value.
var (
	ErrNoSpendingPower error = &odd{KindRefused, "Invalid balance response, missing SpendingPower."}
	ErrNoTotalValue    error = &odd{KindRefused, "Invalid balance response, missing TotalValue."}
)

// Balance is the account's now.
func (c *Client) Balance(ctx context.Context, account Account) (Balance, error) {
	balance, err := c.one(ctx, request{
		name: "AccountBalances", method: http.MethodGet, path: "openapi/port/v1/balances",
		query: pyjson.Obj("ClientKey", account.ClientKey), want: http.StatusOK,
	})
	return balanceOf(balance), err
}

func balanceOf(balance *pyjson.Object) Balance {
	return Balance{figure(balance.Get("SpendingPower")), figure(balance.Get("TotalValue"))}
}

// FullTrading is the level of a session whose prices are live. Below it they are delayed. One session of an account holds
// it, the last to ask: SaxoTraderGO takes it when the operator opens it.
const FullTrading = "FullTradingAndChat"

// Session is what Saxo serves the login's session, "" for what it does not say.
type Session struct {
	TradeLevel, DataLevel string
}

const sessionPath = "openapi/root/v1/sessions/capabilities/"

// Session reads the levels of the login's session. The services share one.
func (c *Client) Session(ctx context.Context) (Session, error) {
	session, err := c.one(ctx, request{name: "GetSessionCapabilities", method: http.MethodGet, path: sessionPath, want: http.StatusOK})
	return Session{text(session.Get("TradeLevel")), text(session.Get("DataLevel"))}, err
}

// TakeFullTrading asks Saxo for the FullTrading level, which it gives shortly after it has answered.
func (c *Client) TakeFullTrading(ctx context.Context) error {
	_, err := c.ask(ctx, request{
		name: "PatchSessionCapabilities", method: http.MethodPatch, path: sessionPath,
		body: pyjson.Obj("TradeLevel", FullTrading), want: http.StatusAccepted, silent: true,
	})
	return err
}

// Trip is a small request to Saxo's gateway and back: how far it is.
type Trip struct {
	Took    time.Duration
	Version string // of HTTP: "HTTP/2" or "HTTP/1.1"
	Status  int
}

// Trips makes n of them in a row on a connection of their own, which the first opens.
func (c *Client) Trips(ctx context.Context, n int) ([]Trip, error) {
	r := request{method: http.MethodGet, path: sessionPath}
	if err := c.guard(r); err != nil {
		return nil, err
	}
	if err := c.Ready(ctx); err != nil {
		return nil, err
	}
	own := c.wire.another()
	defer own.close()
	trips := make([]Trip, 0, n)
	for range n {
		started := time.Now()
		answer, err := c.send(ctx, own, r)
		if err != nil {
			return trips, err
		}
		trips = append(trips, Trip{time.Since(started), answer.version, answer.status})
	}
	return trips, nil
}
