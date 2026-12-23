package ledger

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func objects(t *testing.T, value any) []*pyjson.Object {
	t.Helper()
	list, _ := value.([]any)
	all := make([]*pyjson.Object, len(list))
	for i := range list {
		all[i] = list[i].(*pyjson.Object)
	}
	return all
}

func number(value any) *float64 {
	if x, is := pyjson.Number(value); is {
		return &x
	}
	return nil
}

func words(value any) *string {
	if text, is := value.(string); is {
		return &text
	}
	return nil
}

func at(t *testing.T, value any) *time.Time {
	t.Helper()
	text, is := value.(string)
	if !is {
		return nil
	}
	moment, _, err := pytime.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return &moment
}

func TestWhatTradesLost(t *testing.T) {
	reference.Each(t, "ledgers", func(c struct{ Rows, Answer string }) error {
		value, err := pyjson.UnmarshalString(c.Rows)
		if err != nil {
			return err
		}
		rows := value.(*pyjson.Object)
		var r recorded
		for _, one := range objects(t, rows.Get("positions")) {
			p := position{
				ID: one.Get("position_id").(string), Direction: words(one.Get("action")), Name: words(one.Get("instrument_name")), Paid: number(one.Get("position_open_price")), Sold: number(one.Get("position_close_price")),
				Result: number(one.Get("position_total_performance_percent")), Reason: words(one.Get("position_close_reason")), Opened: at(t, one.Get("execution_time_open")), Closed: at(t, one.Get("execution_time_close")),
				BuySent: at(t, one.Get("buy_sent_at")), BuyAccepted: at(t, one.Get("buy_accepted_at")), Asked: number(one.Get("buy_price_seen")), Signal: words(one.Get("signal_uuid")), Received: at(t, one.Get("received_timestamp")),
				FirstSale: at(t, one.Get("first_sale_at")), Sale: at(t, one.Get("sale_requested_at")), SaleSeen: number(one.Get("sale_price_seen")), SaleReason: words(one.Get("sale_reason")),
			}
			if uic, is := pyjson.Whole(one.Get("instrument_uic")); is {
				p.UIC = &uic
			}
			r.positions = append(r.positions, p)
		}
		for _, one := range objects(t, rows.Get("alerts")) {
			r.alerts = append(r.alerts, moment{words(one.Get("signal_uuid")), at(t, one.Get("alert_timestamp"))})
		}
		for _, one := range objects(t, rows.Get("engine")) {
			r.bars = append(r.bars, moment{words(one.Get("signal_uuid")), at(t, one.Get("bar_closed_at"))})
		}
		for _, one := range objects(t, rows.Get("quotes")) {
			r.quotes = append(r.quotes, quote{one.Get("order_id").(string), number(one.Get("bid_close")), number(one.Get("ask_close"))})
		}
		answer := (&Ledger{Trades: r.trades()}).Object()
		answer.Delete("from")
		answer.Delete("to")
		said := string(pyjson.MustMarshal(answer, pyjson.Style{Unicode: true, Default: func(value any) (any, error) { return pytime.ISO(value.(time.Time)), nil }}))
		if said != c.Answer {
			i := 0
			for i < min(len(said), len(c.Answer)) && said[i] == c.Answer[i] {
				i++
			}
			from := max(0, i-90)
			return reference.Different(c.Rows[:min(200, len(c.Rows))], said[from:min(len(said), i+100)], c.Answer[from:min(len(c.Answer), i+100)])
		}
		return nil
	})
}

func TestAPeriodThatIsNoneIsRefused(t *testing.T) {
	day := func(text string) *pytime.Date {
		one, err := pytime.ParseDate(text)
		if err != nil {
			t.Fatal(err)
		}
		return &one
	}
	for _, period := range [][2]string{{"2026-11-03", "2026-11-02"}, {"2025-11-02", "2026-11-03"}} {
		if _, err := Read(t.Context(), nil, time.UTC, day(period[0]), day(period[1])); refuse.Is(err, refuse.Invalid) == false {
			t.Errorf("%v: %v", period, err)
		}
	}
}
