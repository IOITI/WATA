package prices

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func jsonOf(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

// objectOf reads an object, nil for null.
func objectOf(t *testing.T, written string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(written)
	if err != nil {
		t.Fatalf("%s: %v", written, err)
	}
	object, _ := value.(*pyjson.Object)
	return object
}

func same(asked any, got, want string) error {
	if got == want {
		return nil
	}
	return reference.Different(fmt.Sprint(asked), got, want)
}

func TestALineIsReadAsArgparseReadsIt(t *testing.T) {
	type question struct {
		Command string   `json:"command"`
		Line    []string `json:"line"`
		Code    int      `json:"code"`
		Out     string   `json:"out"`
		Err     string   `json:"err"`
		Read    string   `json:"read"`
	}
	orNull := func(text string) any { // what was not given is None; given without a word, it is ""
		if text == "\x00" {
			return nil
		}
		return text
	}
	reference.Each(t, "lines", func(c question) error {
		var asked form
		var check func() error
		var read func() *pyjson.Object
		switch c.Command {
		case "export":
			p := &period{index: "\x00", path: "\x00"}
			asked, check = p.form(), p.check
			read = func() *pyjson.Object {
				return pyjson.Obj("first_day", p.first.String(), "last_day", p.last.String(), "indice", orNull(p.index), "out", orNull(p.path))
			}
		case "probe":
			s := &sought{assetTypes: "StockIndex,CfdOnIndex", label: "us100", keywords: "\x00"}
			asked = s.form()
			read = func() *pyjson.Object {
				uic := any(nil)
				if s.uic != nil {
					uic = *s.uic
				}
				return pyjson.Obj("uic", uic, "keywords", orNull(s.keywords), "asset_types", s.assetTypes, "label", s.label)
			}
		case "tradable":
			p := &comparison{minutes: 10, refresh: 100, path: "\x00"}
			asked, check = p.form(), p.check
			read = func() *pyjson.Object {
				uics, amount := any(nil), any(nil)
				if p.uics != nil {
					uics = p.uics
				}
				if p.amount != nil {
					amount = *p.amount
				}
				return pyjson.Obj("uic", uics, "minutes", p.minutes, "refresh_ms", p.refresh, "amount", amount, "out", orNull(p.path))
			}
		}
		var out, wrong bytes.Buffer
		code, ends := asked.read(c.Line, check, &out, &wrong)
		got, want := "", c.Read
		if ends {
			// Where the lines of a usage are cut is each version's of argparse.
			words := func(text string) string { return strings.Join(strings.Fields(text), " ") }
			got, want = fmt.Sprintf("%d\n%s\n%s", code, words(out.String()), words(wrong.String())), fmt.Sprintf("%d\n%s\n%s", c.Code, c.Out, c.Err)
		} else {
			got = jsonOf(read())
		}
		return same(c.Command+" "+strings.Join(c.Line, " "), got, want)
	}, reference.Renamed{Was: "python -m src.price_recorder.probe", Is: "wataprices probe"})
}

func TestTheDaysAreThoseOfTheTradingTimezone(t *testing.T) {
	type question struct {
		Zone  string `json:"zone"`
		First string `json:"first"`
		Last  string `json:"last"`
		From  int64  `json:"from"`
		Until int64  `json:"until"`
	}
	reference.Each(t, "bounds", func(c question) error {
		first, _ := pytime.ParseDate(c.First)
		last, _ := pytime.ParseDate(c.Last)
		from, until := (&period{first: first, last: last}).bounds(pytime.MustZone(c.Zone))
		return same(c.First+" to "+c.Last+" "+c.Zone, fmt.Sprint(from.Unix(), until.Unix()), fmt.Sprint(c.From, c.Until))
	})
}

func TestABarIsALineOfTheFile(t *testing.T) {
	type row struct {
		TS          int64            `json:"ts"`
		UIC         int64            `json:"uic"`
		AssetType   string           `json:"asset_type"`
		Symbol      *string          `json:"symbol"`
		Description *string          `json:"description"`
		Role        string           `json:"role"`
		Index       string           `json:"indice"`
		Direction   string           `json:"direction"`
		Barrier     *reference.Float `json:"barrier"`
		Issuer      *string          `json:"issuer"`
		BidOpen     *reference.Float `json:"bid_open"`
		BidHigh     *reference.Float `json:"bid_high"`
		BidLow      *reference.Float `json:"bid_low"`
		BidClose    *reference.Float `json:"bid_close"`
		AskOpen     *reference.Float `json:"ask_open"`
		AskHigh     *reference.Float `json:"ask_high"`
		AskLow      *reference.Float `json:"ask_low"`
		AskClose    *reference.Float `json:"ask_close"`
		Updates     int              `json:"updates"`
		Delayed     int              `json:"delayed_minutes"`
	}
	type question struct {
		Row  row    `json:"row"`
		File string `json:"file"`
	}
	price := func(of *reference.Float) float64 {
		if of == nil {
			return bars.Missing()
		}
		return float64(*of)
	}
	reference.Each(t, "rows", func(c question) error {
		r := c.Row
		one := &postgres.RecordedBar{}
		one.Instrument.UIC, one.Instrument.AssetType, one.Instrument.Symbol = r.UIC, r.AssetType, r.Symbol
		one.Instrument.Description, one.Instrument.Role, one.Instrument.Index = r.Description, r.Role, r.Index
		one.Instrument.Direction, one.Instrument.Barrier, one.Instrument.Issuer = r.Direction, (*float64)(r.Barrier), r.Issuer
		one.Bar.Start = r.TS
		one.Bar.Bid = bars.OHLC{Open: price(r.BidOpen), High: price(r.BidHigh), Low: price(r.BidLow), Close: price(r.BidClose)}
		one.Bar.Ask = bars.OHLC{Open: price(r.AskOpen), High: price(r.AskHigh), Low: price(r.AskLow), Close: price(r.AskClose)}
		one.Bar.Updates, one.Bar.DelayedMinutes = r.Updates, r.Delayed
		return same(c.Row, string(appendBar([]byte(columns), one)), c.File)
	})
}

func TestWhatSaxoTakesAsOrdersIsSaidAsPythonSaysIt(t *testing.T) {
	type question struct {
		Details string   `json:"details"`
		Turbo   string   `json:"turbo"`
		Said    []string `json:"said"`
	}
	reference.Each(t, "orders", func(c question) error {
		asked := objectOf(t, c.Turbo)
		one := &turbo{
			uic: 61025835, assetType: asked.Text("asset_type"), index: asked.Text("indice"), direction: asked.Text("direction"),
			description: asked.Get("description"),
		}
		one.keepOrderFields(objectOf(t, c.Details))
		if got := jsonOf(one.object()); got != jsonOf(asked) {
			return reference.Different(c.Details, got, jsonOf(asked))
		}
		return same(c.Details, strings.Join(one.lines(), "\n"), strings.Join(c.Said, "\n"))
	})
}

func TestTheTwoPricesAreComparedAsPythonComparesThem(t *testing.T) {
	type question struct {
		Seconds reference.Float `json:"seconds"`
		UICs    []int           `json:"uics"`
		Quotes  string          `json:"quotes"`
		Figures []string        `json:"figures"`
		Said    [][]string      `json:"said"`
	}
	priceOf := func(value any) price {
		number, is := pyjson.Number(value)
		return price{number, is}
	}
	reference.Each(t, "figures", func(c question) error {
		read, err := pyjson.UnmarshalString(c.Quotes)
		if err != nil {
			return err
		}
		var quotes []quote
		for _, one := range read.([]any) {
			told := one.([]any)
			at, _ := pyjson.Number(told[0])
			uic, _ := pyjson.Whole(told[2])
			q := quote{
				at: at, feed: told[1].(string), uic: int(uic), bid: priceOf(told[3]), ask: priceOf(told[4]),
				priceTypeBid: told[5], priceTypeAsk: told[6], marketState: told[7],
			}
			if minutes, is := pyjson.Whole(told[8]); is {
				q.delayed = int(minutes)
			}
			quotes = append(quotes, q)
		}
		for i, uic := range c.UICs {
			f := figuresOf(quotes, uic, float64(c.Seconds))
			if err := same(jsonOf(f.object()), jsonOf(f.object()), c.Figures[i]); err != nil {
				return err
			}
			if err := same(c.Figures[i], strings.Join(f.lines(), "\n"), strings.Join(c.Said[i], "\n")); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestTheHoursOfTheTurbosAreThoseInParis(t *testing.T) {
	type question struct {
		At      int64 `json:"at"`
		Outside bool  `json:"outside"`
	}
	reference.Each(t, "hours", func(c question) error {
		return same(time.Unix(c.At, 0).UTC(), fmt.Sprint(outsideHours(time.Unix(c.At, 0))), fmt.Sprint(c.Outside))
	})
}

func TestNothingIsAskedOfSaxoButTheQuestions(t *testing.T) {
	type question struct {
		Method  string `json:"method"`
		Path    string `json:"path"`
		Refused string `json:"refused"`
	}
	reference.Each(t, "allowed", func(c question) error {
		got := ""
		if err := allowed(c.Method, c.Path); err != nil {
			got = err.Error()
		}
		return same(c.Method+" "+c.Path, got, c.Refused)
	})
}
