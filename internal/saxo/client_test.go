package saxo

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/reference"
)

// lines keeps what the loggers are told, as "LEVEL name message".
type lines struct {
	mu   *sync.Mutex
	said *[]string
	name string
}

func newLines() (*slog.Logger, func() []string) {
	mu, said := &sync.Mutex{}, &[]string{}
	return slog.New(&lines{mu, said, ""}), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(*said)
	}
}

func (l *lines) Enabled(context.Context, slog.Level) bool { return true }
func (l *lines) WithGroup(string) slog.Handler            { return l }
func (l *lines) WithAttrs(given []slog.Attr) slog.Handler {
	return &lines{l.mu, l.said, given[0].Value.String()}
}

func (l *lines) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	level := r.Level.String()
	if r.Level == slog.LevelWarn {
		level = "WARNING"
	}
	*l.said = append(*l.said, level+" "+l.name+" "+r.Message)
	return nil
}

// scripted is an answer the gateway gives. Without a status it gives none: it closes the connection, or keeps silent.
type scripted struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	Takes   int               `json:"takes"`
}

// heard is a request as the gateway heard it.
type heard struct {
	At      int    `json:"at"`
	Request string `json:"request"`
	ID      string `json:"id"`
}

// gateway stands in for Saxo's, at the other end of pipes: each request it hears takes the next answer of its script.
type gateway struct {
	begun time.Time

	mu     sync.Mutex
	script []scripted
	heard  []heard
	open   []net.Conn
}

func (g *gateway) now() int { return int(time.Since(g.begun).Round(time.Millisecond).Milliseconds()) }

func (g *gateway) dial(context.Context, string, string) (net.Conn, error) {
	ours, theirs := net.Pipe()
	g.mu.Lock()
	g.open = append(g.open, theirs)
	g.mu.Unlock()
	go g.serve(theirs)
	return ours, nil
}

func (g *gateway) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, connection := range g.open {
		connection.Close()
	}
}

func (g *gateway) serve(connection net.Conn) {
	defer connection.Close()
	requests := bufio.NewReader(connection)
	for {
		request, err := http.ReadRequest(requests)
		if err != nil {
			return
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			return
		}
		said := strings.TrimSpace(fmt.Sprintf("%s %s %s %s", request.Method, request.RequestURI, request.Header.Get("Authorization"), body))
		g.mu.Lock()
		g.heard = append(g.heard, heard{g.now(), said, request.Header.Get("X-Request-Id")})
		given := scripted{Body: "closed"}
		if len(g.script) > 0 {
			given, g.script = g.script[0], g.script[1:]
		}
		g.mu.Unlock()
		if given.Status == 0 && given.Body == "silent" {
			_, _ = requests.Peek(1) // until the other end gives up
			return
		}
		time.Sleep(time.Duration(given.Takes) * time.Millisecond)
		if given.Status == 0 {
			return
		}
		answer := fmt.Sprintf("HTTP/1.1 %d %s\r\n", given.Status, phrase(given.Status))
		for name, value := range given.Headers {
			answer += name + ": " + value + "\r\n"
		}
		if given.Status != http.StatusNoContent {
			answer += fmt.Sprintf("Content-Length: %d\r\n", len(given.Body))
		}
		if _, err := io.WriteString(connection, answer+"\r\n"+given.Body); err != nil {
			return
		}
	}
}

// over makes a client that talks to the gateway.
func (g *gateway) over(o Options) *Client {
	c := NewClient(o)
	c.wire.dial = g.dial
	return c
}

// token is one the login gives from a moment on; one that begins with ! is an error.
type token struct {
	Token string `json:"token"`
	Since int    `json:"since"`
}

type login struct {
	gateway *gateway
	tokens  []token

	mu    sync.Mutex
	asked []int
}

func (l *login) Token(context.Context) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.gateway.now()
	l.asked = append(l.asked, now)
	given := ""
	for _, one := range l.tokens {
		if one.Since <= now {
			given = one.Token
		}
	}
	if wrong, is := strings.CutPrefix(given, "!"); is {
		return "", errors.New(wrong)
	}
	return given, nil
}

var (
	ours   = Account{ID: "1/2EUR", Key: "AbC|dE==", ClientID: "12", ClientKey: "cL+k/=="}
	search = pyjson.Obj("$top", 200, "AccountKey", ours.Key, "ExchangeId", "CATS_SAXO", "Keywords", "long", "IncludeNonTradable", false,
		"UnderlyingUics", "4910", "AssetTypes", "WarrantKnockOut,WarrantOpenEndKnockOut,MiniFuture,WarrantDoubleKnockOut")
	priced = pyjson.Obj("$top", 2, "AccountKey", ours.Key, "ExchangeId", "CATS_SAXO", "FieldGroups", "Quote", "Uics", "211,212", "AssetType", "MiniFuture")
	watch  = pyjson.Obj("Arguments", pyjson.Obj("AccountKey", ours.Key, "AssetType", "MiniFuture", "FieldGroups", []any{"Quote"}, "Uics", "211,212"),
		"ContextId", "ctx-1", "ReferenceId", "wl-us100-l-1", "RefreshRate", 1000, "Format", "application/json")
)

func written(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func writtenRows(rows []*pyjson.Object) string {
	if rows == nil {
		return "[]"
	}
	return written(rows)
}

// placed sends an order as the services do: what became of it, with the order.
func placed(ctx context.Context, c *Client, id string, order *pyjson.Object, idOf func(*pyjson.Object) string) (string, error) {
	answer, err := c.Place(ctx, id, order)
	if err != nil {
		return "", err
	}
	if id := idOf(answer); id != "" {
		return id, nil
	}
	if answer == nil {
		return "", OrderUnnamed(order, nil)
	}
	return "", OrderUnnamed(order, answer)
}

// calls are what the services ask of Saxo, by the names the questions give them.
var calls = map[string]func(ctx context.Context, c *Client, id string) (string, error){
	"account": func(ctx context.Context, c *Client, _ string) (string, error) {
		accounts, err := c.Accounts(ctx)
		if err != nil {
			return "", err
		}
		if len(accounts) == 0 {
			return "", errors.New("no account")
		}
		first := accounts[0]
		return written([]string{first.ClientID, first.ClientKey, first.ID, first.Key}), nil
	},
	"positions": func(ctx context.Context, c *Client, _ string) (string, error) {
		positions, err := c.Positions(ctx, ours)
		return writtenRows(each2(positions, func(p Position) *pyjson.Object { return p.Raw })), err
	},
	"closed": func(ctx context.Context, c *Client, _ string) (string, error) {
		positions, err := c.ClosedPositions(ctx, ours, 55, 10)
		return writtenRows(each2(positions, func(p ClosedPosition) *pyjson.Object { return p.Raw })), err
	},
	"working": func(ctx context.Context, c *Client, _ string) (string, error) {
		orders, err := c.OpenOrders(ctx, ours)
		rows := []any{}
		for _, o := range orders {
			rows = append(rows, []any{o.ID, string(o.Side), o.UIC})
		}
		return written(rows), err
	},
	"power": func(ctx context.Context, c *Client, _ string) (string, error) {
		balance, err := c.Balance(ctx, ours)
		return figured(balance.SpendingPower, err, ErrNoSpendingPower)
	},
	"value": func(ctx context.Context, c *Client, _ string) (string, error) {
		balance, err := c.Balance(ctx, ours)
		return figured(balance.TotalValue, err, ErrNoTotalValue)
	},
	"session": func(ctx context.Context, c *Client, _ string) (string, error) {
		session, err := c.Session(ctx)
		return written([]string{session.TradeLevel, session.DataLevel}), err
	},
	"full": func(ctx context.Context, c *Client, _ string) (string, error) { return "null", c.TakeFullTrading(ctx) },
	"search": func(ctx context.Context, c *Client, _ string) (string, error) {
		rows, err := c.Instruments(ctx, search)
		return writtenRows(rows), err
	},
	"quotes": func(ctx context.Context, c *Client, _ string) (string, error) {
		rows, err := c.InfoPrices(ctx, priced)
		return writtenRows(rows), err
	},
	"details": func(ctx context.Context, c *Client, _ string) (string, error) {
		details, err := c.InstrumentDetails(ctx, ours, 211, "MiniFuture")
		return written(details), err
	},
	"several": func(ctx context.Context, c *Client, _ string) (string, error) {
		rows, err := c.InstrumentsDetails(ctx, pyjson.Obj("Uics", "211,212", "AccountKey", ours.Key))
		return writtenRows(rows), err
	},
	"market": func(ctx context.Context, c *Client, id string) (string, error) {
		order := Market{Buy, pynum.Whole(25), 211, "MiniFuture"}.Order(ours)
		placed, err := placed(ctx, c, id, order, OrderID)
		return placed, OrderRefused(order, err)
	},
	"sale": func(ctx context.Context, c *Client, id string) (string, error) {
		order := Market{Sell, pynum.Whole(-25), 211, "MiniFuture"}.Order(ours)
		placed, err := placed(ctx, c, id, order, OrderID)
		return placed, OrderRefused(order, err)
	},
	"stop": func(ctx context.Context, c *Client, id string) (string, error) {
		return placed(ctx, c, id, Stop{"7", pynum.Whole(25), 211, "MiniFuture", "StopIfTraded", 4.07}.Order(ours), StopID)
	},
	"cancel": func(ctx context.Context, c *Client, id string) (string, error) {
		_, err := c.Cancel(ctx, id, ours, "5001,5002")
		return named(err), nil
	},
	"watch positions": watching(PositionFeed), "watch quotes": watching(InfoPriceFeed), "watch prices": watching(PriceFeed),
	"leave position": leaving(PositionFeed, "pos-1"), "leave positions": leaving(PositionFeed, ""),
	"leave quote": leaving(InfoPriceFeed, "wl-us 100-é"), "leave quotes": leaving(InfoPriceFeed, ""), "leave price": leaving(PriceFeed, "px-211"),
}

func watching(feed Feed) func(context.Context, *Client, string) (string, error) {
	return func(ctx context.Context, c *Client, _ string) (string, error) {
		answer, err := c.Subscribe(ctx, feed, watch)
		return written(answer), err
	}
}

func leaving(feed Feed, reference string) func(context.Context, *Client, string) (string, error) {
	return func(ctx context.Context, c *Client, _ string) (string, error) {
		return "null", c.Unsubscribe(ctx, feed, "ctx-1", reference)
	}
}

func each2[A, B any](all []A, read func(A) B) []B {
	out := make([]B, len(all))
	for i, one := range all {
		out[i] = read(one)
	}
	return out
}

func figured(f Figure, err, absent error) (string, error) {
	if err == nil && !f.Known {
		err = absent
	}
	return written(f.Float()), err
}

func TestAServiceAsksSaxoAsPythonDoes(t *testing.T) {
	type step struct {
		After   int        `json:"after"`
		Call    string     `json:"call"`
		Times   int        `json:"times"`
		Answers []scripted `json:"answers"`
	}
	type question struct {
		Environment string        `json:"environment"`
		Tokens      []token       `json:"tokens"`
		Steps       []step        `json:"steps"`
		Heard       []heard       `json:"heard"`
		Asked       []int         `json:"asked"`
		Results     [][][2]string `json:"results"`
		Said        []string      `json:"said"`
	}
	ask := func(t *testing.T, q question) error {
		log, said := newLines()
		saxo := &gateway{begun: time.Now()}
		defer saxo.close()
		tokens := &login{gateway: saxo, tokens: q.Tokens}
		environment := environments[q.Environment]
		environment.API = strings.Replace(environment.API, "https:", "http:", 1)
		c := saxo.over(Options{Environment: environment, Tokens: tokens, Log: log})
		alone, orders := true, 0
		for i, step := range q.Steps {
			time.Sleep(time.Duration(step.After) * time.Millisecond)
			saxo.mu.Lock()
			saxo.script = step.Answers
			saxo.mu.Unlock()
			results := make([][2]string, step.Times)
			var asking sync.WaitGroup
			for n := range step.Times {
				orders++
				id := fmt.Sprintf("id-%d", orders)
				if !slices.Contains([]string{"market", "sale", "stop", "cancel"}, step.Call) {
					orders--
				}
				asking.Go(func() {
					got, err := calls[step.Call](t.Context(), c, id)
					if err != nil {
						got = ""
					}
					results[n] = [2]string{named(err), got}
				})
			}
			asking.Wait()
			if alone = alone && step.Times == 1; step.Times > 1 {
				compare := func(a, b [2]string) int { return strings.Compare(a[0]+a[1], b[0]+b[1]) }
				slices.SortFunc(results, compare)
				slices.SortFunc(q.Results[i], compare)
			}
			if !slices.Equal(results, q.Results[i]) {
				return reference.Different(fmt.Sprintf("step %d, %s", i, step.Call), results, q.Results[i])
			}
		}
		log2 := said()
		for i, line := range log2 {
			log2[i] = strings.Replace(line, " http:", " https:", 1)
		}
		if !alone { // those that ask at once come in any order
			slices.Sort(log2)
			slices.Sort(q.Said)
			ignoringIDs(saxo.heard)
			ignoringIDs(q.Heard)
		}
		if !slices.Equal(saxo.heard, q.Heard) {
			return reference.Different("what left", saxo.heard, q.Heard)
		}
		if !slices.Equal(tokens.asked, q.Asked) {
			return reference.Different("when the token was asked for", tokens.asked, q.Asked)
		}
		if !slices.Equal(log2, q.Said) {
			return reference.Different("the log", strings.Join(log2, "\n"), strings.Join(q.Said, "\n"))
		}
		return nil
	}
	reference.Each(t, "exchanges", func(q question) (err error) {
		synctest.Test(t, func(t *testing.T) { err = ask(t, q) })
		return err
	})
}

// ignoringIDs puts how often an order was sent in the place of its id, and in order those heard at the same moment.
func ignoringIDs(all []heard) {
	times := map[string]int{}
	for _, one := range all {
		times[one.ID]++
	}
	for i := range all {
		if all[i].ID != "" {
			all[i].ID = fmt.Sprint(times[all[i].ID])
		}
	}
	slices.SortFunc(all, func(a, b heard) int {
		return strings.Compare(fmt.Sprintf("%09d %s %s", a.At, a.Request, a.ID), fmt.Sprintf("%09d %s %s", b.At, b.Request, b.ID))
	})
}
