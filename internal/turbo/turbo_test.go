package turbo

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/reference"
)

func object(t *testing.T, raw json.RawMessage) *pyjson.Object {
	t.Helper()
	value, err := pyjson.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	read, _ := value.(*pyjson.Object)
	return read
}

func TestTheTurboBoughtIsPythons(t *testing.T) {
	type found struct {
		ID       int              `json:"id"`
		Level    reference.Float  `json:"level"`
		Bid      *reference.Float `json:"bid"`
		Ask      *reference.Float `json:"ask"`
		Delay    int              `json:"delay"`
		NoMarket bool             `json:"no_market"`
	}
	type question struct {
		Found     []found         `json:"found"`
		Direction Direction       `json:"direction"`
		Low       json.RawMessage `json:"low"`
		High      json.RawMessage `json:"high"`
		Whole     bool            `json:"low_whole"`
		Spread    json.RawMessage `json:"spread"`
		Looked    []int           `json:"looked"`
		Bought    *int            `json:"bought"`
		Why       *string         `json:"why"`
	}
	// A whole number is written as one, a float in hexadecimal.
	number := func(raw json.RawMessage) pynum.Number {
		var whole int64
		if json.Unmarshal(raw, &whole) == nil {
			return pynum.Whole(whole)
		}
		var x reference.Float
		if err := json.Unmarshal(raw, &x); err != nil {
			t.Fatal(err)
		}
		return pynum.Real(float64(x))
	}
	reference.Each(t, "choice", func(c question) error {
		looked := Nearest(c.Found, c.Direction, func(one found) float64 { return float64(one.Level) })
		var ids []int
		prices := make([]Prices, len(looked))
		for i, one := range looked {
			ids = append(ids, one.ID)
			prices[i] = Prices{NoMarket: one.NoMarket, DelayMinutes: one.Delay}
			if one.Bid != nil {
				prices[i].Bid, prices[i].HasBid = float64(*one.Bid), true
			}
			if one.Ask != nil {
				prices[i].Ask, prices[i].HasAsk = float64(*one.Ask), true
			}
		}
		if !slices.Equal(ids, c.Looked) {
			return reference.Different("looked at", ids, c.Looked)
		}
		preference := Preference{MinPrice: number(c.Low), MaxPrice: number(c.High), MaxSpread: number(c.Spread)}
		asked := fmt.Sprintf("%s of %+v in %v", c.Direction, prices, preference)
		place, missing := Choose(prices, preference)
		if missing == nil {
			if c.Bought == nil || looked[place].ID != *c.Bought {
				return reference.Different(asked, looked[place].ID, c.Bought)
			}
			return nil
		}
		if c.Why == nil {
			return reference.Different(asked, missing.Error(), *c.Bought)
		}
		want := *c.Why
		if missing.Shortage == NoMarket {
			// The trader says what it looked for, and where.
			want = missing.Reason
			if *c.Why != fmt.Sprintf("%s for %s in CATS_SAXO.", want, c.Direction) {
				want = *c.Why
			}
		}
		if missing.Reason != want {
			return reference.Different(asked, missing.Reason, want)
		}
		return nil
	})
}

func TestAPositionJustBoughtWaitsForAQuoteAsPythons(t *testing.T) {
	type question struct {
		Config json.RawMessage  `json:"config"`
		Waits  bool             `json:"waits"`
		Opened *reference.Float `json:"opened"`
		Looks  []struct {
			Bid     reference.Float `json:"bid"`
			Now     reference.Float `json:"now"`
			Judged  bool            `json:"judged"`
			Waiting bool            `json:"waiting"`
		} `json:"looks"`
	}
	reference.Each(t, "fresh", func(c question) error {
		if waits := WaitForFreshQuote(object(t, c.Config)); waits != c.Waits {
			return reference.Different(string(c.Config), waits, c.Waits)
		}
		opened := 0.0
		if c.Opened != nil {
			opened = float64(*c.Opened)
		}
		var kept Fresh
		for i, look := range c.Looks {
			judged := kept.Judged(float64(look.Bid), opened, float64(look.Now))
			if judged != look.Judged || kept.Waiting() != look.Waiting {
				return reference.Different(fmt.Sprintf("look %d of %+v, opened %v", i+1, c.Looks, opened),
					fmt.Sprint(judged, kept.Waiting()), fmt.Sprint(look.Judged, look.Waiting))
			}
		}
		return nil
	})
}

func TestTheIndexFollowedIsPythons(t *testing.T) {
	type question struct {
		Feed     json.RawMessage `json:"feed"`
		Indices  json.RawMessage `json:"indices"`
		Followed *string         `json:"followed"`
		US100    *string         `json:"us100"`
		Config   json.RawMessage `json:"config"`
		Between  bool            `json:"between"`
	}
	reference.Each(t, "epic", func(c question) error {
		feed := object(t, c.Feed)
		said := func(epic *string) string {
			if epic == nil {
				return ""
			}
			return *epic
		}
		if got := FollowedEpic(feed, object(t, c.Indices)); got != said(c.Followed) {
			return reference.Different(fmt.Sprintf("%s for %s", c.Feed, c.Indices), got, said(c.Followed))
		}
		if got := IndexEpic(feed, "us100"); got != said(c.US100) {
			return reference.Different(fmt.Sprintf("%s for us100", c.Feed), got, said(c.US100))
		}
		if got := IndexBetweenQuotes(object(t, c.Config)); got != c.Between {
			return reference.Different(string(c.Config), got, c.Between)
		}
		return nil
	})
}

func TestAnEstimateBetweenQuotesIsPythons(t *testing.T) {
	type question struct {
		Direction Direction        `json:"direction"`
		Level     *reference.Float `json:"level"`
		Steps     []struct {
			Quote   bool             `json:"quote"`
			Bid     *reference.Float `json:"bid"`
			Index   *reference.Float `json:"index"`
			At      reference.Float  `json:"at"`
			IndexAt reference.Float  `json:"index_at"`
			Now     reference.Float  `json:"now"`
			Why     string           `json:"why"`
			Reason  string           `json:"reason"`
		} `json:"steps"`
		Never string `json:"never_quoted"`
	}
	reference.Each(t, "between", func(c question) error {
		level := 0.0
		if c.Level != nil {
			level = float64(*c.Level)
		}
		var kept Between
		if _, why := kept.Estimate(25_000, 0, 0, level); why != c.Never {
			return reference.Different("never quoted", why, c.Never)
		}
		for i, step := range c.Steps {
			if step.Quote {
				quote := Quote{Bid: float64(*step.Bid), At: float64(step.At)}
				if step.Index != nil {
					quote.Index, quote.IndexKnown = float64(*step.Index), true
				}
				kept.Quoted(quote, c.Direction)
				if last, quoted := kept.Last(); !quoted || last != quote {
					return reference.Different("last quote", last, quote)
				}
				continue
			}
			asked := fmt.Sprintf("step %d of a %s, level %v", i+1, c.Direction, level)
			estimate, why := kept.Estimate(float64(*step.Index), float64(step.IndexAt), float64(step.Now), level)
			if why != step.Why {
				return reference.Different(asked, why, step.Why)
			}
			if step.Bid == nil {
				continue
			}
			if !step.Bid.Is(estimate.Bid) {
				return reference.Different(asked, estimate.Bid, *step.Bid)
			}
			short := estimate.Reason("Stoploss (-7%) hit at -7.41%", "US100", float64(step.Now))
			long := estimate.Reason("Trailing Stop: peak 12.4%, now 4.1% (dd 8.3% >= 8%) "+strings.Repeat("long ", 9), "US100", float64(step.Now))
			if step.Reason != short && step.Reason != long {
				return reference.Different(asked, short, step.Reason)
			}
		}
		return nil
	})
}
