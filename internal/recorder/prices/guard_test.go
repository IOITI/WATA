package prices

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

type token string

func (t token) Token(context.Context) (string, error) { return string(t), nil }

// accepted is what Saxo answers, by what it is asked to do.
var accepted = map[string]int{http.MethodPost: http.StatusCreated, http.MethodDelete: http.StatusAccepted, http.MethodPut: http.StatusAccepted}

// heardOf is a Saxo that keeps what reaches it, and the client these commands ask it with.
func heardOf(t *testing.T) (client *saxo.Client, reached func() []string) {
	t.Helper()
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		if status, is := accepted[r.Method]; is {
			w.WriteHeader(status)
		}
		_, _ = io.WriteString(w, "{}")
	}))
	t.Cleanup(server.Close)
	client = saxo.NewClient(saxo.Options{
		Environment: saxo.Environment{API: server.URL + "/", Stream: server.URL + "/"}, Tokens: token("t"), Log: slog.New(slog.DiscardHandler), Allowed: allowed,
	})
	t.Cleanup(client.Close)
	return client, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(requests)
	}
}

func TestNoOrderLeavesWhateverTheCodeAsks(t *testing.T) {
	client, reached := heardOf(t)
	account := saxo.Account{Key: "a", ClientKey: "c"}
	for name, ask := range map[string]func(ctx context.Context) error{
		"an order":                       func(ctx context.Context) error { _, err := client.Place(ctx, "1", pyjson.Obj("Uic", 1)); return err },
		"an order's end":                 func(ctx context.Context) error { _, err := client.Cancel(ctx, "1", account, "5001"); return err },
		"the session's level":            client.TakeFullTrading,
		"the balance":                    func(ctx context.Context) error { _, err := client.Balance(ctx, account); return err },
		"the positions":                  func(ctx context.Context) error { _, err := client.Positions(ctx, account); return err },
		"the closed positions":           func(ctx context.Context) error { _, err := client.ClosedPositions(ctx, account, 10, 0); return err },
		"the orders":                     func(ctx context.Context) error { _, err := client.OpenOrders(ctx, account); return err },
		"every subscription of a stream": func(ctx context.Context) error { return client.Unsubscribe(ctx, saxo.PriceFeed, "probe-1", "") },
	} {
		var refused *notAllowed
		if err := ask(t.Context()); !errors.As(err, &refused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := reached(); len(got) > 0 {
		t.Errorf("Saxo was asked for %v", got)
	}
}

func TestWhatTheCommandsAskLeaves(t *testing.T) {
	client, reached := heardOf(t)
	query := pyjson.Obj()
	for name, ask := range map[string]func(ctx context.Context) error{
		"the session":  func(ctx context.Context) error { _, err := client.Session(ctx); return err },
		"the accounts": func(ctx context.Context) error { _, err := client.Accounts(ctx); return err },
		"a search":     func(ctx context.Context) error { _, err := client.Instruments(ctx, query); return err },
		"the details":  func(ctx context.Context) error { _, err := client.InstrumentsDetails(ctx, query); return err },
		"the quotes":   func(ctx context.Context) error { _, err := client.InfoPrices(ctx, query); return err },
		"an InfoPrice": func(ctx context.Context) error {
			_, err := client.Subscribe(ctx, saxo.InfoPriceFeed, query)
			return err
		},
		"a tradable price": func(ctx context.Context) error { _, err := client.Subscribe(ctx, saxo.PriceFeed, query); return err },
		"the end of an InfoPrice": func(ctx context.Context) error {
			return client.Unsubscribe(ctx, saxo.InfoPriceFeed, "probe-1", "info-1")
		},
		"the end of a price":         func(ctx context.Context) error { return client.Unsubscribe(ctx, saxo.PriceFeed, "probe-1", "px-1") },
		"how far the gateway is":     func(ctx context.Context) error { _, err := client.Trips(ctx, 1); return err },
		"the stream's authorisation": func(ctx context.Context) error { return client.Authorise(ctx, "probe-1", "t") },
		"a chart":                    func(ctx context.Context) error { _, err := client.Once().Charts(ctx, query); return err },
		"a search, once":             func(ctx context.Context) error { _, err := client.Once().Instruments(ctx, query); return err },
		"the details, once":          func(ctx context.Context) error { _, err := client.Once().InstrumentsDetails(ctx, query); return err },
		"the quotes, once":           func(ctx context.Context) error { _, err := client.Once().InfoPrices(ctx, query); return err },
	} {
		before := len(reached())
		if err := ask(t.Context()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := len(reached()) - before; got != 1 {
			t.Errorf("%s: %d requests", name, got)
		}
	}
}

func TestTheSourceNamesNoOrder(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{".Place(", ".Cancel(", ".TakeFullTrading", "v2/orders", "http.Method", "http.NewRequest"} {
			if strings.Contains(string(source), name) {
				t.Errorf("%s names %s", file, name)
			}
		}
	}
}
