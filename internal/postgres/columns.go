package postgres

import (
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgtype/zeronull"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
)

// What a column takes and gives where one of a type's values stands for NULL.
type (
	orNull    = zeronull.Text        // a text, "" being NULL
	orNever   = zeronull.Timestamptz // a moment, the zero one being NULL
	orMissing float64                // a price, bars.Missing being NULL
)

func (p orMissing) Float64Value() (pgtype.Float8, error) {
	return pgtype.Float8{Float64: float64(p), Valid: !bars.IsMissing(float64(p))}, nil
}

func (p *orMissing) ScanFloat64(read pgtype.Float8) error {
	*p = orMissing(read.Float64)
	if !read.Valid {
		*p = orMissing(bars.Missing())
	}
	return nil
}

// sides are the prices of many bars, a column each, in the order of the tables': the bid's four, then the ask's.
type sides [8]pgtype.FlatArray[orMissing]

func (s *sides) add(bid, ask bars.OHLC) {
	for i, price := range [8]float64{bid.Open, bid.High, bid.Low, bid.Close, ask.Open, ask.High, ask.Low, ask.Close} {
		s[i] = append(s[i], orMissing(price))
	}
}

// into are where a row's prices are read into, in the same order.
func into(bid, ask *bars.OHLC) []any {
	return []any{
		(*orMissing)(&bid.Open), (*orMissing)(&bid.High), (*orMissing)(&bid.Low), (*orMissing)(&bid.Close),
		(*orMissing)(&ask.Open), (*orMissing)(&ask.High), (*orMissing)(&ask.Low), (*orMissing)(&ask.Close),
	}
}

// figuresText is what a service says of itself in figures, as a jsonb column takes it: {} when it says none.
func figuresText(figures *pyjson.Object) (string, error) {
	if figures == nil {
		return "{}", nil
	}
	text, err := pyjson.Marshal(figures, pyjson.Style{})
	return string(text), err
}

// objectOf is the object a jsonb column holds, an empty one when it holds something else.
func objectOf(kept string) *pyjson.Object {
	value, _ := pyjson.UnmarshalString(kept)
	if object, is := value.(*pyjson.Object); is {
		return object
	}
	return &pyjson.Object{}
}
