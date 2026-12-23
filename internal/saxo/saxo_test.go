package saxo

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/reference"
)

// named is an error as the journal of the orders writes it: its name, then what it says.
func named(err error) string {
	if err == nil {
		return ""
	}
	return Kind(err) + ": " + err.Error()
}

func read(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func readObject(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	object, _ := read(t, text).(*pyjson.Object)
	return object
}

// number is an amount as Python prints it: "25" whole, "250.0" not.
func number(t *testing.T, text string) pynum.Number {
	t.Helper()
	kept, is := pyjson.Kept(read(t, text))
	if !is {
		t.Fatalf("%s is no number", text)
	}
	return kept
}

func TestARefusalIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Status     int      `json:"status"`
		Reason     string   `json:"reason"`
		Body       string   `json:"body"`
		UIC        int      `json:"uic"`
		Amount     string   `json:"amount"`
		Side       Side     `json:"side"`
		Error      string   `json:"error"`
		Said       []string `json:"said"`
		Code       string   `json:"code"`
		Message    string   `json:"message"`
		Funds      bool     `json:"funds"`
		Order      string   `json:"order"`
		OrderFunds bool     `json:"order_funds"`
	}
	reference.Each(t, "refusals", func(q question) error {
		refusal := refuse(q.Status, q.Reason, q.Body)
		if got := named(refusal); got != q.Error {
			return reference.Different(q.Body, got, q.Error)
		}
		if got := "ERROR src.trade.async_services " + refusal.logged("NoneType"); got != q.Said[0] {
			return reference.Different(q.Body, got, q.Said[0])
		}
		if code, message := Parts(refusal.Answer()); code != q.Code || message != q.Message {
			return reference.Different(q.Body, [2]string{code, message}, [2]string{q.Code, q.Message})
		}
		order := Market{q.Side, number(t, q.Amount), q.UIC, "WarrantKnockOut"}.Order(Account{Key: "an account"})
		refused := OrderRefused(order, fmt.Errorf("sent: %w", refusal))
		if refusal.Kind() != KindRefused {
			refused = OrderRefused(order, refusal) // another part of the services says it: given back as it is
		}
		if got := named(refused); got != q.Order {
			return reference.Different(q.Body, got, q.Order)
		}
		if RefusedForFunds(refusal) != q.Funds || RefusedForFunds(refused) != q.OrderFunds {
			return reference.Different(q.Body, RefusedForFunds(refusal), q.Funds)
		}
		return nil
	})
}

func TestAnOrderWithoutAnIDIsNoOrder(t *testing.T) {
	type question struct {
		Answer      string `json:"answer"`
		Market      string `json:"market"`
		MarketError string `json:"market_error"`
		Funds       bool   `json:"funds"`
		Stop        string `json:"stop"`
		StopError   string `json:"stop_error"`
	}
	account := Account{Key: "an account"}
	reference.Each(t, "unnamed", func(q question) error {
		answer := readObject(t, q.Answer)
		market, stop := "", ""
		id := OrderID(answer)
		if id == "" {
			given := any(answer)
			if answer == nil {
				given = nil
			}
			err := OrderUnnamed(Market{Buy, pynum.Whole(3), 211, "MiniFuture"}.Order(account), given)
			if market = named(err); RefusedForFunds(err) != q.Funds {
				return reference.Different(q.Answer, RefusedForFunds(err), q.Funds)
			}
		}
		if id != q.Market || market != q.MarketError {
			return reference.Different(q.Answer, id+market, q.Market+q.MarketError)
		}
		if id = StopID(answer); id == "" {
			resting := Stop{"7", pynum.Whole(3), 211, "MiniFuture", "StopIfTraded", 4.5}.Order(account)
			if answer == nil {
				answer = pyjson.Obj() // an answer of nothing is read as an empty one there
			}
			stop = named(OrderUnnamed(resting, answer))
		}
		if id != q.Stop || stop != q.StopError {
			return reference.Different(q.Answer, id+stop, q.Stop+q.StopError)
		}
		return nil
	})
}

func TestARefusalIsWaitedAsPythonWaitsIt(t *testing.T) {
	type question struct {
		Headers  map[string]string `json:"headers"`
		Ordering bool              `json:"ordering"`
		Want     *reference.Float  `json:"want"`
	}
	reference.Each(t, "waits", func(q question) error {
		headers := http.Header{}
		for name, value := range q.Headers {
			headers.Set(name, value)
		}
		wait, again := waitAfter(headers, q.Ordering)
		if again != (q.Want != nil) || again && !q.Want.Is(wait.Seconds()) {
			return reference.Different(fmt.Sprint(q.Headers, q.Ordering), wait, q.Want)
		}
		return nil
	})
}

func TestTheOrdersAreTheRequestsSaxoCountsSo(t *testing.T) {
	reference.Each(t, "ordering", func(q struct {
		Method, Path string
		Want         bool
	}) error {
		if isOrder(q.Method, q.Path) != q.Want {
			return reference.Different(q.Method+" "+q.Path, !q.Want, q.Want)
		}
		return nil
	})
}

func TestAStatusIsCalledAsHTTPXCallsIt(t *testing.T) {
	reference.Each(t, "phrases", func(q struct{ Want map[string]string }) error {
		if len(q.Want) != 500 {
			return fmt.Errorf("%d statuses", len(q.Want))
		}
		for _, code := range slices.Sorted(maps.Keys(q.Want)) {
			status, err := strconv.Atoi(code)
			if err != nil {
				return err
			}
			if got := phrase(status); got != q.Want[code] {
				return reference.Different(code, got, q.Want[code])
			}
		}
		return nil
	})
}

func TestAQueryIsWrittenAsHTTPXWritesIt(t *testing.T) {
	reference.Each(t, "queries", func(q struct{ Params, Want string }) error {
		if got := queryText(readObject(t, q.Params)); got != q.Want {
			return reference.Different(q.Params, got, q.Want)
		}
		return nil
	})
}

func TestAnOrderIsWrittenAsPythonWritesIt(t *testing.T) {
	type question struct {
		Key      string          `json:"key"`
		UIC      int             `json:"uic"`
		Kind     string          `json:"kind"`
		Amount   string          `json:"amount"`
		Side     Side            `json:"side"`
		Stop     reference.Float `json:"stop"`
		StopType string          `json:"stop_type"`
		Position string          `json:"position"`
		Method   string          `json:"method"`
		Path     string          `json:"path"`
		Market   string          `json:"market"`
		Sale     string          `json:"sale"`
		Refused  string          `json:"refused"`
		Resting  string          `json:"resting"`
	}
	written := func(order *pyjson.Object) string { return string(pyjson.MustMarshal(order, pyjson.Style{})) }
	reference.Each(t, "orders", func(q question) error {
		account, amount := Account{Key: q.Key}, number(t, q.Amount)
		if got := written(Market{q.Side, amount, q.UIC, q.Kind}.Order(account)); got != q.Market {
			return reference.Different("an order at the market", got, q.Market)
		}
		if got := written(Stop{"p-7", amount, q.UIC, q.Kind, q.StopType, float64(q.Stop)}.Order(account)); got != q.Resting {
			return reference.Different("a stop", got, q.Resting)
		}
		sale, err := PositionOf(readObject(t, q.Position)).Sale()
		if named(err) != q.Refused {
			return reference.Different(q.Position, named(err), q.Refused)
		}
		if err == nil && written(sale.Order(account)) != q.Sale {
			return reference.Different(q.Position, written(sale.Order(account)), q.Sale)
		}
		return nil
	})
}

func TestAPositionIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Raw         string   `json:"raw"`
		ID          string   `json:"id"`
		Order       string   `json:"order"`
		Opened      string   `json:"opened"`
		Amount      string   `json:"amount"`
		Price       string   `json:"price"`
		Bid         string   `json:"bid"`
		Ask         string   `json:"ask"`
		Sold        bool     `json:"sold"`
		CanBeClosed bool     `json:"can_be_closed"`
		Resting     []string `json:"resting"`
		Name        *string  `json:"name"`
		Symbol      *string  `json:"symbol"`
		Currency    *string  `json:"currency"`
		UIC         *int     `json:"uic"`
	}
	reference.Each(t, "positions", func(q question) error {
		p := PositionOf(readObject(t, q.Raw))
		got := question{
			q.Raw, p.ID, p.OrderID, p.OpenedAt, p.Amount.String(), p.OpenPrice.String(), p.Bid.String(), p.Ask.String(),
			p.Sold(), p.CanBeClosed, append([]string{}, p.Resting...), p.Name, p.Symbol, p.Currency, p.UIC,
		}
		ours, _ := json.Marshal(got)
		theirs, _ := json.Marshal(q)
		if string(ours) != string(theirs) {
			return reference.Different("a position", string(ours), string(theirs))
		}
		return nil
	})
}

func TestAnOddListIsNeverAnEmptyOne(t *testing.T) {
	type question struct {
		Body           string   `json:"body"`
		Positions      []string `json:"positions"`
		PositionsError string   `json:"positions_error"`
		Closed         []string `json:"closed"`
		ClosedError    string   `json:"closed_error"`
		Orders         []string `json:"orders"`
		OrdersError    string   `json:"orders_error"`
	}
	reference.Each(t, "lists", func(q question) error {
		for _, list := range []struct {
			name string
			held bool
			want []string
			err  string
		}{{"positions", true, q.Positions, q.PositionsError}, {"closed", true, q.Closed, q.ClosedError}, {"orders", false, q.Orders, q.OrdersError}} {
			answer, err := object(read(t, q.Body))
			var found []*pyjson.Object
			if err == nil && list.held {
				found, err = heldIn(answer)
			} else if err == nil {
				found, err = rows(answer)
			}
			ids := each(found, func(row *pyjson.Object) string { return identifier(row.Get("PositionId")) })
			if named(err) != list.err || !slices.Equal(ids, list.want) {
				return reference.Different(list.name+" in "+q.Body, fmt.Sprint(ids, named(err)), fmt.Sprint(list.want, list.err))
			}
		}
		return nil
	})
}

// Saxo refuses an order whose id it had within fifteen seconds: two orders never share one.
func TestEachRequestHasAnIDOfItsOwn(t *testing.T) {
	uuid4, given := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`), map[string]bool{}
	for range 5000 {
		id := RequestID()
		if !uuid4.MatchString(id) || given[id] {
			t.Fatalf("%q, given before: %v", id, given[id])
		}
		given[id] = true
	}
}

func TestTheAccountIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Body    string    `json:"body"`
		Account [4]string `json:"account"`
		Error   string    `json:"error"`
	}
	reference.Each(t, "accounts", func(q question) error {
		answered := read(t, q.Body)
		a, err := firstAccount(answered)
		if got := [4]string{a.ClientID, a.ClientKey, a.ID, a.Key}; got != q.Account || named(err) != q.Error {
			return reference.Different(q.Body, fmt.Sprint(got, named(err)), fmt.Sprint(q.Account, q.Error))
		}
		if answer, is := answered.(*pyjson.Object); is && err == nil {
			if all, err := rows(answer); err != nil || accountOf(all[0]) != a {
				return reference.Different(q.Body, "the first of all", a)
			}
		}
		return nil
	})
}

func TestABalanceIsReadAsPythonReadsIt(t *testing.T) {
	type question struct {
		Body       string          `json:"body"`
		Power      reference.Float `json:"power"`
		PowerError string          `json:"power_error"`
		Value      reference.Float `json:"value"`
		ValueError string          `json:"value_error"`
	}
	reference.Each(t, "balances", func(q question) error {
		b := balanceOf(readObject(t, q.Body))
		for _, one := range []struct {
			figure Figure
			absent error
			want   reference.Float
			err    string
		}{{b.SpendingPower, ErrNoSpendingPower, q.Power, q.PowerError}, {b.TotalValue, ErrNoTotalValue, q.Value, q.ValueError}} {
			said := ""
			if !one.figure.Known {
				said = named(one.absent)
			}
			if said != one.err || !one.want.Is(one.figure.Float()) {
				return reference.Different(q.Body, one.figure, one.want)
			}
		}
		return nil
	})
}

func TestAQuoteIsReadAsTheTraderReadsIt(t *testing.T) {
	type question struct {
		Row    string           `json:"row"`
		Bid    bool             `json:"bid"`
		Open   bool             `json:"open"`
		Delay  int              `json:"delay"`
		Spread *reference.Float `json:"spread"`
	}
	reference.Each(t, "quotes", func(q question) error {
		prices := PricesOf(readObject(t, q.Row))
		if prices.HasBid != q.Bid || prices.DelayMinutes != q.Delay || (!prices.NoMarket && prices.DelayMinutes == 0) != q.Open {
			return reference.Different(q.Row, prices, q)
		}
		if spread := prices.HasBid && prices.HasAsk && prices.Ask > 0; spread != (q.Spread != nil) ||
			spread && !q.Spread.Is((prices.Ask-prices.Bid)/prices.Ask*100) {
			return reference.Different(q.Row, prices, q.Spread)
		}
		return nil
	})
}

func TestTheEnvironmentTheConfigurationNames(t *testing.T) {
	type question struct {
		Configuration string `json:"configuration"`
		Error         string `json:"error"`
		Name          string `json:"name"`
		API           string `json:"api"`
		Authorize     string `json:"authorize"`
		Token         string `json:"token"`
	}
	content, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	whole := readObject(t, string(content))
	reference.Each(t, "environments", func(q question) error {
		whole.Delete("saxo_auth")
		for name, value := range readObject(t, q.Configuration).All() {
			whole.Set(name, value)
		}
		c, err := config.New(whole)
		if err != nil {
			return err
		}
		e, err := EnvironmentOf(c)
		got := question{Configuration: q.Configuration, Name: e.Name, API: e.API, Authorize: e.Authorize, Token: e.Token}
		if err != nil {
			got.Error = err.Error()
		}
		if got != q {
			return reference.Different(q.Configuration, got, q)
		}
		return nil
	})
}
