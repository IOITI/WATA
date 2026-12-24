package prices

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
	turbos "github.com/IOITI/wata/internal/turbo"
)

// firstOfEach is how many turbos of a direction are compared, when none is named.
const firstOfEach = 2

// durationFields adds to an instrument's details how long an order of each type may stand.
const durationFields = "OrderSetting,SupportedOrderTypeSettings,TradingSessions"

// orderFields are what says how a turbo can be traded, among the details that Saxo gives of it.
var orderFields = []string{
	"Description", "Symbol", "AssetType", "Uic", "Exchange", "ExchangeId", "IssuerName", "IsTradable", "NonTradableReason",
	"TradableOn", "TradableAs", "TradingStatus", "PlaceableStatus", "SupportedOrderTypes",
	"SupportedOrderTypeSettings", "OrderDistances", "OrderSetting", "MinimumTradeSize", "AmountDecimals",
	"TickSize", "TickSizeScheme", "PriceToContractFactor",
}

// turbo is one that is asked about.
type turbo struct {
	uic       int
	assetType string
	// The search that found it: "" for one that was named.
	index, direction string
	description      any
	details          *pyjson.Object // orderFields, as Saxo gives them
}

// object is the turbo as the file of a run has it.
func (t *turbo) object() *pyjson.Object {
	o := pyjson.Obj("uic", t.uic, "asset_type", t.assetType)
	if t.index != "" {
		o.Set("indice", t.index).Set("direction", t.direction).Set("description", t.description)
	}
	return o.Set("details", t.details)
}

func (t *turbo) keepOrderFields(details *pyjson.Object) {
	t.details = pyjson.Obj()
	for _, name := range orderFields {
		if details.Has(name) {
			t.details.Set(name, details.Get(name))
		}
	}
}

// details are what Saxo says of instruments, one row for each and each of its types.
func (p *probe) details(ctx context.Context, uics []int) ([]*pyjson.Object, error) {
	numbers := make([]string, len(uics))
	for i, uic := range uics {
		numbers[i] = strconv.Itoa(uic)
	}
	asked := pyjson.Obj("Uics", strings.Join(numbers, ","), "AccountKey", p.account)
	rows, err := p.saxo.InstrumentsDetails(ctx, asked.Clone().Set("FieldGroups", durationFields))
	switch {
	case err == nil:
	case ends(ctx, err):
		return nil, err
	default:
		p.note("Saxo refused the details' field groups (%s): asked without them. %s", durationFields, err)
		if rows, err = p.saxo.InstrumentsDetails(ctx, asked); err != nil {
			return nil, err
		}
	}
	return slices.DeleteFunc(rows, func(row *pyjson.Object) bool { return row.Get("Uic") == nil }), nil
}

// named are the turbos asked about by their numbers.
func (p *probe) named(ctx context.Context, uics []int) ([]*turbo, error) {
	rows, err := p.details(ctx, uics)
	if err != nil {
		return nil, err
	}
	var all []*turbo
	for _, uic := range uics {
		var mine []*pyjson.Object
		for _, row := range rows {
			if number, is := pyjson.Number(row.Get("Uic")); is && number == float64(uic) {
				mine = append(mine, row)
			}
		}
		if len(mine) == 0 {
			p.note("Saxo lists no instrument %d.", uic)
			continue
		}
		// A number may be an instrument's of another kind too.
		row := mine[max(slices.IndexFunc(mine, func(row *pyjson.Object) bool { return slices.Contains(turboTypes, row.Text("AssetType")) }), 0)]
		one := &turbo{uic: uic, assetType: row.Text("AssetType")}
		one.keepOrderFields(row)
		all = append(all, one)
	}
	return all, nil
}

// first are the turbos that the trader would buy first now, each way: the lowest bids of its price band, among those its own
// search finds.
func (p *probe) first(ctx context.Context) ([]*turbo, error) {
	var all []*turbo
	for index, underlying := range p.indices.All() {
		for _, direction := range turbos.Directions {
			found, err := p.search.Candidates(ctx, finder.Search{Exchange: p.exchange, Underlying: underlying, Direction: direction})
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil {
				switch saxo.Kind(err) {
				case "NoMarketAvailableException", "NoTurbosAvailableException":
					p.note("No %s %s turbo found now: %s", index, direction, err)
				case saxo.KindFailed:
					p.note("The search for %s %s turbos failed: %s", index, direction, err)
				default:
					return nil, err
				}
				continue
			}
			all = append(all, p.cheapest(found.Rows, index, direction)...)
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	uics := make([]int, len(all))
	for i, one := range all {
		uics[i] = one.uic
	}
	rows, err := p.details(ctx, uics)
	switch {
	case err == nil:
	case ends(ctx, err):
		return nil, err
	default: // their prices can still be compared: the search gave their types
		p.note("Saxo gave no details of the turbos: %s", err)
	}
	for _, one := range all {
		at := slices.IndexFunc(rows, func(row *pyjson.Object) bool {
			number, is := pyjson.Number(row.Get("Uic"))
			return is && number == float64(one.uic) && row.Get("AssetType") == any(one.assetType)
		})
		if at < 0 {
			one.keepOrderFields(nil)
			continue
		}
		one.keepOrderFields(rows[at])
	}
	return all, nil
}

func (p *probe) cheapest(rows []*pyjson.Object, index string, direction turbos.Direction) []*turbo {
	type offered struct {
		row *pyjson.Object
		bid float64
	}
	var all []offered
	for _, row := range rows {
		if bid, is := pyjson.Number(row.In("Quote").Get("Bid")); is && row.Get("Uic") != nil && p.search.InBand(bid) {
			all = append(all, offered{row, bid})
		}
	}
	slices.SortStableFunc(all, func(a, b offered) int { return cmp.Compare(a.bid, b.bid) })
	var chosen []*turbo
	for _, one := range all[:min(len(all), firstOfEach)] {
		uic, _ := pyjson.Number(one.row.Get("Uic"))
		chosen = append(chosen, &turbo{
			uic: int(uic), assetType: one.row.Text("AssetType"), index: index, direction: string(direction),
			description: one.row.In("DisplayAndFormat").Get("Description"),
		})
	}
	return chosen
}

// orderType is a type of order that Saxo takes on an instrument, with how long one may stand.
type orderType struct {
	name      string
	durations []string
	told      bool // Saxo says how long
}

// orderTypes are those in the details of an instrument.
func orderTypes(details *pyjson.Object) []orderType {
	var all []orderType
	at := func(name string) int {
		return slices.IndexFunc(all, func(one orderType) bool { return one.name == name })
	}
	for _, setting := range details.Objects("SupportedOrderTypeSettings") {
		name := setting.Text("OrderType")
		if name == "" {
			continue
		}
		one := orderType{name, texts(setting.List("DurationTypes")), true}
		if i := at(name); i >= 0 {
			all[i] = one
		} else {
			all = append(all, one)
		}
	}
	for _, name := range texts(details.List("SupportedOrderTypes")) {
		if at(name) < 0 {
			all = append(all, orderType{name: name})
		}
	}
	return all
}

func texts(list []any) []string {
	all := make([]string, len(list))
	for i, one := range list {
		all[i] = pytext.Str(one)
	}
	return all
}

const (
	taken     = "taken"
	notTaken  = "not taken"
	notSaid   = "Saxo did not say"
	immediate = "ImmediateOrCancel"
)

// orders are the lines that say what WATA could send, of what it does not today.
func orders(types []orderType) []string {
	takes := func(name, duration string) string {
		at := slices.IndexFunc(types, func(one orderType) bool { return one.name == name })
		switch {
		case len(types) == 0:
			return notSaid
		case at < 0:
			return notTaken
		case duration == "" || slices.Contains(types[at].durations, duration):
			return taken
		case !types[at].told:
			return notSaid
		}
		return notTaken
	}
	return []string{
		"Market with ImmediateOrCancel: " + takes("Market", immediate),
		"Market with FillOrKill: " + takes("Market", "FillOrKill"),
		"Limit with ImmediateOrCancel: " + takes("Limit", immediate),
		"Switch (sell one, buy another, in one order): " + takes("Switch", ""),
	}
}
