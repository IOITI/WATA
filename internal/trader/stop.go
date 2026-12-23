package trader

import (
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
)

// stop is the order to sell that is left at Saxo under a position just bought, when the operator wants one
// (position_management.protective_stop): the net for when the position monitor cannot act. It is further than the monitor's
// own stop-loss, and fills only when that one has not sold first.
type stop struct {
	on      bool
	percent pynum.Number // from the price paid, under 0
	kind    string       // Saxo's type of order
}

func stopFrom(c *config.Config) stop {
	set := c.Section("trade.config.position_management.protective_stop")
	kind, is := set.Get("order_type").(string)
	if !is {
		kind = "StopIfTraded"
	}
	return stop{on: pyjson.Truthy(set.Get("enabled")), percent: kept(set, "percent", 0), kind: kind}
}

// protect leaves the stop under a position, and gives what the trade's message says of it, "" when none is wanted. A stop
// that could not be placed is said, and holds nothing back: the trade is made.
func (b *buyer) protect(ctx context.Context, p *purchase) string {
	if !b.stop.on {
		return ""
	}
	id, price, err := b.placeStop(ctx, p)
	if err != nil {
		b.log.Error(fmt.Sprintf("Protective stop NOT placed on position %s: %s", p.position.ID, err))
		return "NOT PLACED — only the position monitor protects this position.\n" + broker.Words(err)
	}
	if err := b.rows.KeepStop(ctx, p.position.ID, id); err != nil {
		b.log.Warn(fmt.Sprintf("Could not record protective stop %s of position %s: %s", id, p.position.ID, err))
	}
	return fmt.Sprintf("Sell stop at %s (%s%%), order %s", pynum.Repr(price), b.stop.percent, id)
}

func (b *buyer) placeStop(ctx context.Context, p *purchase) (id string, price float64, err error) {
	details, err := b.turbos.Details(ctx, p.turbo.UIC, p.turbo.AssetType)
	if err != nil {
		return "", 0, err
	}
	taken, _ := details.Get("SupportedOrderTypes").([]any)
	if !slices.Contains(taken, any(b.stop.kind)) {
		return "", 0, &odd{"ValueError", fmt.Sprintf("%s orders are not supported on this instrument (supported: %s)", b.stop.kind, pytext.ReprOf(taken))}
	}
	if !p.position.OpenPrice.Known {
		return "", 0, &odd{"TypeError", "unsupported operand type(s) for *: 'NoneType' and 'float'"}
	}
	target := p.position.OpenPrice.Float() * (1 + b.stop.percent.Float()/100)
	if price, err = onStep(target, stepAt(details, target, p.turbo.Decimals)); err != nil {
		return "", 0, err
	}
	if price <= 0 {
		return "", 0, &odd{"ValueError", "stop price " + pynum.Repr(price) + " is not a valid price"}
	}
	id, err = b.broker.Protect(ctx, saxo.Stop{
		PositionID: p.position.ID, Amount: p.position.Amount.Number, UIC: p.turbo.UIC, AssetType: p.turbo.AssetType, Type: b.stop.kind, Price: price,
	}, broker.Why{
		Purpose: broker.ToProtect, PositionID: p.position.ID, Direction: string(p.direction), Reason: "Protective stop at " + b.stop.percent.String() + "%",
		Instrument: instrumentOf(p.turbo), PriceSeen: &price,
	})
	return id, price, err
}

// stepAt is the smallest step of price Saxo takes for a stop at a price: that of its scheme there, its own otherwise, and
// that of the turbo's decimals when it says none.
func stepAt(details *pyjson.Object, price float64, decimals int) pynum.Number {
	scheme := details.In("TickSizeScheme")
	steps := scheme.Objects("Elements")
	until := func(one *pyjson.Object) float64 { return kept(one, "HighPrice", 0).Float() }
	slices.SortStableFunc(steps, func(a, b *pyjson.Object) int {
		switch x, y := until(a), until(b); {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	})
	for _, one := range steps {
		if price <= until(one) {
			return kept(one, "TickSize", 0)
		}
	}
	for _, step := range [...]any{scheme.Get("DefaultTickSize"), details.Get("TickSizeStopOrder"), details.Get("TickSize")} {
		if size, is := pyjson.Kept(step); is && size.Float() != 0 {
			return size
		}
	}
	return pynum.Real(pynum.Pow(10, float64(-decimals)))
}

// onStep is the highest whole number of steps that is not over a price. The price is rounded first: 10.1 * 0.7 is
// 7.069999999999999 for a computer, a step under the 7.07 that is meant.
func onStep(price float64, step pynum.Number) (float64, error) {
	size, is := new(big.Rat).SetString(step.String())
	of, isToo := new(big.Rat).SetString(pynum.Repr(pynum.Round(price, 9)))
	if !is || !isToo || size.Sign() == 0 {
		return 0, &odd{"DivisionByZero", "[<class 'decimal.DivisionByZero'>]"}
	}
	steps := new(big.Rat).Quo(of, size)
	whole := new(big.Int).Div(steps.Num(), steps.Denom()) // towards minus infinity, the denominator being over 0
	exact := new(big.Rat).Mul(new(big.Rat).SetInt(whole), size)
	price, _ = exact.Float64()
	return price, nil
}
