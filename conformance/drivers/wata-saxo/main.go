//go:build conformance

// Command wata-saxo is what WATA's services do with Saxo, asked for over HTTP, one thing at a time: the login, the client
// and the stream put together as the trader and the position monitor put them. saxo.py, beside, is the same in Python, and
// says what is asked and answered. It exists for the tests alone, and in no program that can reach Saxo.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/login"
	"github.com/IOITI/wata/internal/saxo/stream"
	"github.com/IOITI/wata/internal/telegram"
	"github.com/IOITI/wata/internal/vault"
	"github.com/IOITI/wata/internal/web"
)

func main() {
	listen := flag.String("listen", "", "where it answers")
	flag.Parse()
	os.Exit(program.Run("wata-saxo", func(ctx context.Context, c *config.Config, log *logging.Log) error {
		return run(ctx, *listen, c, log)
	}))
}

func run(ctx context.Context, listen string, c *config.Config, log *logging.Log) error {
	db, err := postgres.FromConfig(c, log.Logger)
	if err != nil {
		return err
	}
	defer db.Close()
	role := os.Getenv("WATA_APP_ROLE")
	environment, err := saxo.EnvironmentOf(c)
	if err != nil {
		return err
	}
	queue := rabbit.FromConfig(c, log.Logger)
	in, err := login.New(c, login.Options{
		Role: role, Credentials: program.Credentials(role, db, c, log).ReadWaiting(ctx, 0), Keys: vault.Keys{Folder: os.Getenv("WATA_KEYS_DIR")}, Rows: db, Log: log,
		Say: func(ctx context.Context, text string) error {
			publisher := queue.Publisher(rabbit.Telegram)
			defer publisher.Close()
			return publisher.Publish(ctx, telegram.Message(text))
		},
	})
	if err != nil {
		return err
	}
	defer in.Close()
	client := saxo.NewClient(saxo.Options{Environment: environment, Tokens: in, Log: log.Logger})
	defer client.Close()

	d := &driver{login: in, client: client, environment: environment, log: log, prices: pyjson.Obj()}
	answers := http.NewServeMux()
	answers.HandleFunc("POST /do", d.do)
	answers.HandleFunc("GET /told", d.told)
	return web.Serve(ctx, answers, web.Serving{Address: listen, Log: log.Logger, Grace: time.Second})
}

type driver struct {
	login       *login.Login
	client      *saxo.Client
	environment saxo.Environment
	log         *logging.Log

	mu        sync.Mutex
	account   saxo.Account
	stream    *stream.Stream
	ended     chan struct{} // closed once the stream's run is over
	slow      time.Duration // how long it takes to be told positions
	positions []*pyjson.Object
	prices    *pyjson.Object
	tells     int
}

func (d *driver) do(w http.ResponseWriter, r *http.Request) {
	asked, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	of, err := pyjson.Unmarshal(asked)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// What is asked goes on whatever becomes of who asked, as in a service.
	gave, err := d.done(context.WithoutCancel(r.Context()), arguments{of.(*pyjson.Object)})
	if err != nil {
		answer(w, pyjson.Obj("raised", saxo.Kind(err)+": "+err.Error()))
		return
	}
	answer(w, pyjson.Obj("gave", gave))
}

func answer(w http.ResponseWriter, of *pyjson.Object) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(pyjson.MustMarshal(of, pyjson.Style{}))
}

type arguments struct{ *pyjson.Object }

func (a arguments) text(name string) string { return a.Get(name).(string) }
func (a arguments) whole(name string) int   { return int(a.Get(name).(int64)) }

func (d *driver) done(ctx context.Context, asked arguments) (any, error) {
	d.mu.Lock()
	account, following := d.account, d.stream
	d.mu.Unlock()
	switch do := asked.text("do"); do {
	case "token":
		return d.login.Token(ctx)
	case "login":
		lapses, err := d.login.Lapses(ctx)
		said := ""
		if !lapses.IsZero() {
			said = pytime.ISO(lapses.UTC())
		}
		return pyjson.Obj("refused", orNone(d.login.Refused()), "lapses", orNone(said)), err
	case "account":
		accounts, err := d.client.Accounts(ctx)
		if err != nil {
			return nil, err
		}
		d.log.Secrets.Register("saxo.account_key", accounts[0].Key)
		d.log.Secrets.Register("saxo.client_key", accounts[0].ClientKey)
		d.mu.Lock()
		defer d.mu.Unlock()
		d.account = accounts[0]
		return []string{d.account.Key, d.account.ClientKey}, nil
	case "spending", "worth":
		balance, err := d.client.Balance(ctx, account)
		figure, missing := balance.SpendingPower, saxo.ErrNoSpendingPower
		if do == "worth" {
			figure, missing = balance.TotalValue, saxo.ErrNoTotalValue
		}
		if err == nil && !figure.Known {
			err = missing
		}
		return figure.Float(), err
	case "positions":
		held, err := d.client.Positions(ctx, account)
		return raws(held), err
	case "closed":
		closed, err := d.client.ClosedPositions(ctx, account, asked.whole("top"), asked.whole("skip"))
		rows := []any{}
		for _, one := range closed {
			rows = append(rows, []any{one.PositionID, one.Amount.Number, one.OpenPrice.Number, one.ClosePrice.Number, one.Profit.Number})
		}
		return rows, err
	case "working":
		orders, err := d.client.OpenOrders(ctx, account)
		rows := []any{}
		for _, one := range orders {
			rows = append(rows, []any{one.ID, string(one.Side), one.UIC})
		}
		return rows, err
	case "order":
		amount, _ := pyjson.Kept(asked.Get("amount"))
		order := saxo.Market{Side: saxo.Side(asked.text("side")), Amount: amount, UIC: asked.whole("uic"), AssetType: "MiniFuture"}.Order(account)
		gave, err := d.client.Place(ctx, saxo.RequestID(), order)
		if err != nil {
			return nil, saxo.OrderRefused(order, err)
		}
		if saxo.OrderID(gave) == "" {
			return nil, saxo.OrderUnnamed(order, gave)
		}
		return saxo.OrderID(gave), nil
	case "stop":
		amount, _ := pyjson.Kept(asked.Get("amount"))
		gave, err := d.client.Place(ctx, saxo.RequestID(), saxo.Stop{
			PositionID: asked.text("position"), Amount: amount, UIC: asked.whole("uic"), AssetType: "MiniFuture", Type: "StopIfTraded", Price: asked.Get("price").(float64),
		}.Order(account))
		return saxo.StopID(gave), err
	case "cancel":
		if _, err := d.client.Cancel(ctx, saxo.RequestID(), account, asked.text("orders")); err != nil {
			return "not cancelled: " + saxo.Kind(err) + ": " + err.Error(), nil
		}
		return nil, nil
	case "level":
		session, err := d.client.Session(ctx)
		return session.TradeLevel, err
	case "full":
		return nil, d.client.TakeFullTrading(ctx)
	case "instruments":
		return d.client.Instruments(ctx, pyjson.Obj("$top", 60, "AccountKey", account.Key, "Keywords", asked.text("keywords"), "UnderlyingUics", "4910"))
	case "quotes":
		return d.client.InfoPrices(ctx, pyjson.Obj("AccountKey", account.Key, "Uics", asked.text("uics"), "AssetType", "MiniFuture"))
	case "stream":
		d.follow(asked, account)
		return nil, nil
	case "follow":
		return nil, following.Follow(ctx, subscriptions(asked.Get("wanted").(*pyjson.Object)))
	case "forget":
		ids := []string{}
		for _, id := range asked.Get("positions").([]any) {
			ids = append(ids, id.(string))
		}
		return following.Forget(ids...), nil
	case "slowly":
		seconds, _ := pyjson.Real(asked.Get("seconds"))
		d.mu.Lock()
		defer d.mu.Unlock()
		d.slow = time.Duration(seconds * float64(time.Second))
		return nil, nil
	case "end":
		following.Stop(ctx)
		return nil, nil
	default:
		return nil, fmt.Errorf("nothing does %s", do)
	}
}

func subscriptions(wanted *pyjson.Object) []stream.Subscription {
	all := []stream.Subscription{}
	for name, uics := range wanted.All() {
		one := stream.Subscription{Reference: name, AssetType: "MiniFuture", FieldGroups: []string{"Quote"}}
		for _, uic := range uics.([]any) {
			one.UICs = append(one.UICs, int(uic.(int64)))
		}
		all = append(all, one)
	}
	return all
}

// follow opens the stream, as the position monitor does, but for its waits.
func (d *driver) follow(asked arguments, account saxo.Account) {
	seconds, _ := pyjson.Real(asked.Get("authorise"))
	options := stream.Options{
		Client: d.client, Environment: d.environment, Account: account, Log: d.log.Logger,
		RefreshEvery: time.Second, AuthoriseEvery: time.Duration(seconds * float64(time.Second)), RetryAfter: 200 * time.Millisecond, RetryAtMost: time.Second,
		Prices: func(_ context.Context, prices stream.Prices) error {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.prices.Set(prices.Of.Reference, slices.Clone(prices.Rows))
			return nil
		},
	}
	if asked.Get("positions") == true {
		options.Positions = func(ctx context.Context, held []saxo.Position) error {
			d.mu.Lock()
			d.tells++
			slow := d.slow
			d.mu.Unlock()
			select {
			case <-time.After(slow):
			case <-ctx.Done():
				return ctx.Err()
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			d.positions = raws(held)
			return nil
		}
	}
	following, ended := stream.New(options), make(chan struct{})
	d.mu.Lock()
	d.stream, d.ended = following, ended
	d.mu.Unlock()
	go func() {
		defer close(ended)
		following.Run(context.Background())
	}()
}

func (d *driver) told(w http.ResponseWriter, _ *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	active, wanted := d.stream.Subscriptions()
	ended := false
	select {
	case <-d.ended:
		ended = true
	default:
	}
	answer(w, pyjson.Obj("positions", d.positions, "prices", d.prices, "tells", d.tells, "connected", d.stream.Connected(),
		"subscriptions", []any{active, wanted}, "ended", ended))
}

func raws(positions []saxo.Position) []*pyjson.Object {
	rows := []*pyjson.Object{}
	for _, one := range positions {
		rows = append(rows, one.Raw)
	}
	return rows
}

func orNone(text string) any {
	if text == "" {
		return nil
	}
	return text
}
