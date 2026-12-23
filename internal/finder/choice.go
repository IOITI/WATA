package finder

import (
	"fmt"

	"github.com/IOITI/wata/internal/message"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/turbo"
)

// NotFound is why there is no turbo to buy, in the words of the logs, of the journal and of the messages.
type NotFound struct {
	noMarket bool // Saxo quotes none that can be bought now; otherwise, none of those it has is wanted
	reason   string
	about    string // what was looked for, "" when the reason says it
}

// Kind is the name it has in the journal and the messages: Python's exception's.
func (n *NotFound) Kind() string {
	if n.noMarket {
		return "NoMarketAvailableException"
	}
	return "NoTurbosAvailableException"
}

func (n *NotFound) Error() string {
	if n.about == "" {
		return n.reason
	}
	return n.reason + " (Search Context: " + n.about + ")"
}

func noQuotes() error {
	return &NotFound{noMarket: true, reason: "Failed to obtain InfoPrice data after retries."}
}

// odd is a row of another shape than Saxo's, in the words Python had when it stopped on it: nothing is bought, nor
// followed, of a turbo that is not whole.
type odd struct{ kind, message string }

func (o *odd) Kind() string  { return o.kind }
func (o *odd) Error() string { return o.message }

func missing(key string) error { return &odd{"KeyError", "'" + key + "'"} }

// Subscribed says by which subscriptions the quotes of turbos come: the zero value for quotes that were asked for.
type Subscribed struct {
	ContextID  string
	References map[int64]string // of each turbo, by its Uic
}

// Choose gives the turbo to buy among rows of Saxo's with their quotes, as Find does, or a *NotFound. Known is how the
// search listed them.
func (f *Finder) Choose(s Search, rows []*pyjson.Object, known Known, by Subscribed) (*pyjson.Object, error) {
	chosen, err := f.choose(s, rows)
	if err != nil {
		return nil, err
	}
	return described(s, chosen, known, chosen, by)
}

func (f *Finder) choose(s Search, rows []*pyjson.Object) (*pyjson.Object, error) {
	prices := make([]turbo.Prices, len(rows))
	for i, row := range rows {
		prices[i] = saxo.PricesOf(row)
	}
	at, none := turbo.Choose(prices, f.wanted)
	if none == nil {
		return rows[at], nil
	}
	switch none.Shortage {
	case turbo.NoMarket:
		return nil, &NotFound{noMarket: true, reason: fmt.Sprintf("%s for %s in %s.", none.Reason, s.Direction, s.Exchange)}
	case turbo.NoneInRange:
		return nil, &NotFound{reason: none.Reason, about: fmt.Sprintf("{'PriceRange': (%s, %s), 'AvailableCount': %d}",
			f.wanted.MinPrice, f.wanted.MaxPrice, none.Left)}
	case turbo.SpreadTooBig:
		return nil, &NotFound{reason: none.Reason, about: fmt.Sprintf("{'MaxSpreadPercent': %s, 'InRangeCount': %d}",
			f.wanted.MaxSpread, none.Left)}
	}
	return nil, &NotFound{noMarket: true, reason: none.Reason}
}

// described is the turbo chosen as the services hand it to one another: the watchlist manager serves it, the trader buys
// it, the admin shows it.
func described(s Search, chosen *pyjson.Object, known Known, terms *pyjson.Object, by Subscribed) (*pyjson.Object, error) {
	var listed *pyjson.Object
	if id, is := pyjson.Whole(chosen.Get("Identifier")); is {
		listed = known[id].Row
	}
	display, is := valueOr(terms, "DisplayAndFormat", &pyjson.Object{}).(*pyjson.Object)
	if !is {
		return nil, &odd{"AttributeError", "'" + pyjson.TypeName(terms.Get("DisplayAndFormat")) + "' object has no attribute 'get'"}
	}
	for _, key := range [...]string{"Uic", "AssetType"} {
		if !chosen.Has(key) {
			return nil, missing(key)
		}
	}
	description := valueOr(display, "Description", valueOr(listed, "Description", "N/A"))
	name, is, err := nameIn(description)
	if err != nil {
		return nil, err
	}
	parsed := any(nil)
	if is {
		parsed = pyjson.Obj("name", name.Index, "kind", name.Kind, "buysell", name.Direction, "price", name.Level, "from", name.Issuer)
	}
	contextID, reference := any(nil), any(nil)
	if by.ContextID != "" {
		contextID = by.ContextID
	}
	if uic, is := pyjson.Whole(chosen.Get("Uic")); is && by.References[uic] != "" {
		reference = by.References[uic]
	}
	quote := chosen.In("Quote")
	return pyjson.Obj(
		"input_criteria", pyjson.Obj("exchange_id", s.Exchange, "underlying_uics", s.Underlying, "keywords", string(s.Direction)),
		"selected_instrument", pyjson.Obj(
			"uic", chosen.Get("Uic"),
			"asset_type", chosen.Get("AssetType"),
			"description", description,
			"symbol", valueOr(display, "Symbol", "N/A"),
			"currency", valueOr(display, "Currency", "N/A"),
			"decimals", valueOr(display, "OrderDecimals", 2),
			"parsed_data", parsed,
			"quote", quote,
			"commissions", valueOr(terms, "Commissions", &pyjson.Object{}),
			"latest_ask", quote.Get("Ask"),
			"latest_bid", quote.Get("Bid"),
			"subscription_context_id", contextID,
			"subscription_reference_id", reference,
		),
	), nil
}

// nameIn reads a turbo's name from its description; false when the description is not a turbo's.
func nameIn(description any) (message.TurboName, bool, error) {
	text, is := description.(string)
	if !is {
		return message.TurboName{}, false, &odd{"TypeError", "expected string or bytes-like object, got '" + pyjson.TypeName(description) + "'"}
	}
	name, is := message.ReadTurboName(text)
	return name, is, nil
}

// valueOr is what a row holds under a key, null too, or otherwise when the key is not there.
func valueOr(row *pyjson.Object, key string, otherwise any) any {
	if row.Has(key) {
		return row.Get(key)
	}
	return otherwise
}

// Turbo is one to buy, as the trader reads what Find gives and what the watchlist manager answers.
type Turbo struct {
	UIC       int
	AssetType string
	// As Saxo shows them, "N/A" for what it does not say.
	Description, Symbol, Currency string
	Decimals                      int         // of the prices its orders take
	Ask                           saxo.Figure // what it costs, by its last quote
	AskTime                       string
	CostBuy, CostSell             any // what Saxo takes, nil when it does not say
}

// TurboOf reads the turbo of an answer; an error when it has none that an order can name.
func TurboOf(answer *pyjson.Object) (Turbo, error) {
	of := answer.In("selected_instrument")
	uic, is := pyjson.Whole(of.Get("uic"))
	switch {
	case of == nil:
		return Turbo{}, missing("selected_instrument")
	case !is:
		return Turbo{}, missing("uic")
	case of.Text("asset_type") == "":
		return Turbo{}, missing("asset_type")
	}
	quote, costs := of.In("quote"), of.In("commissions")
	ask := of.Get("latest_ask")
	if ask == nil {
		ask = quote.Get("Ask")
	}
	decimals, _ := pyjson.Whole(valueOr(of, "decimals", 2))
	price, known := pyjson.Kept(ask)
	return Turbo{
		UIC: int(uic), AssetType: of.Text("asset_type"),
		Description: of.Text("description"), Symbol: of.Text("symbol"), Currency: of.Text("currency"), Decimals: int(decimals),
		Ask: saxo.Figure{Number: price, Known: known}, AskTime: quote.Text("AskTime"),
		CostBuy: costs.Get("CostBuy"), CostSell: costs.Get("CostSell"),
	}, nil
}
