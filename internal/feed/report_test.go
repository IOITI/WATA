package feed

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// described is a market as the questions say it.
type described struct {
	Epic, Status  *string
	Details, Said string
}

func (d described) market() (m capital.Market, err error) {
	said, err := pyjson.Unmarshal([]byte(d.Details + d.Said))
	if err != nil {
		return m, err
	}
	m.Said, m.Status = said.(*pyjson.Object), d.Status
	if d.Epic != nil {
		m.Epic = *d.Epic
	}
	return m, nil
}

// numbersOf are those of a text, each of them missing where Python has None.
func numbersOf(text string) (numbers []float64, err error) {
	for part := range strings.FieldsSeq(text) {
		x := bars.Missing()
		if part != "None" && part != "-" {
			var wrong error
			x, wrong = strconv.ParseFloat(part, 64)
			err = errors.Join(err, wrong)
		}
		numbers = append(numbers, x)
	}
	return numbers, err
}

func TestTheProbeReportsAsPythonDoes(t *testing.T) {
	reference.Each(t, "reported", func(c struct {
		described
		Took            reference.Float
		Quotes, Candles []string
		Report          string
	}) error {
		m, err := c.market()
		var quotes []heard
		for _, one := range c.Quotes {
			moment, rest, _ := strings.Cut(one, " ")
			at, wrong := strconv.ParseInt(moment, 10, 64)
			n, wrongToo := numbersOf(rest)
			err = errors.Join(err, wrong, wrongToo)
			quote := capital.Quote{Bid: n[1], Ask: n[2]}
			if !bars.IsMissing(n[0]) {
				quote.Quoted = time.UnixMilli(int64(n[0]))
			}
			quotes = append(quotes, heardAt(time.Unix(0, at), quote))
		}
		var candles []capital.Candle
		for _, one := range c.Candles {
			n, wrong := numbersOf(one)
			err = errors.Join(err, wrong)
			candles = append(candles, capital.Candle{
				At: time.Unix(int64(n[0]), 0), Bid: bars.OHLC{Open: n[1], High: n[2], Low: n[3], Close: n[4]},
				Ask: bars.OHLC{Open: n[5], High: n[6], Low: n[7], Close: n[8]}, Volume: n[9],
			})
		}
		if err != nil {
			return err
		}
		if says := report(m, "wss://api-streaming-capital.example/connect", quotes, float64(c.Took), candles); says != c.Report {
			return reference.Different("the report", says, c.Report)
		}
		return nil
	})
}

func TestTheProbeSearchesAsPythonDoes(t *testing.T) {
	reference.Each(t, "found", func(c struct {
		Term  string
		Found []described
		Says  string
	}) error {
		var found []capital.Market
		for _, one := range c.Found {
			m, err := one.market()
			if err != nil {
				return err
			}
			found = append(found, m)
		}
		if says := foundFor(c.Term, found); says != c.Says {
			return reference.Different("the search", says, c.Says)
		}
		return nil
	})
}

// A question that cannot be answered costs no request: the exit code is that of a command used wrongly.
func TestTheProbeIsAskedOneThing(t *testing.T) {
	for _, one := range []struct {
		arguments []string
		code      int
		says      string
	}{
		{nil, 2, "one of the arguments --search --epic --history is required"},
		{[]string{"--search", "a", "--epic", "US100"}, 2, "and one only"},
		{[]string{"--epic", "US100", "--environment", "paper"}, 2, "argument --environment: invalid choice: 'paper' (choose from 'demo', 'live')"},
		{[]string{"--epic", "US100", "more"}, 2, "unrecognized arguments: more"},
		{[]string{"--epic", "US100", "--minutes", "long"}, 2, `invalid value "long" for flag -minutes`},
		{[]string{"--history", "US100", "--epic", "US100"}, 2, "and one only"},
		{[]string{"--history", "US100, DE40"}, 2, "' DE40' is not a name of Capital.com's, such as US100"},
		{[]string{"--history", "A,B,C,D,E,F"}, 2, "5 instruments at most"},
		{[]string{"--help"}, 0, "either --search, --epic or --history"},
		{[]string{"--epic", "US100"}, 2, "No login: set the Capital.com login in the admin's Credentials (read in the feed's container), or CAPITAL_IDENTIFIER, CAPITAL_PASSWORD in the environment."},
	} {
		t.Setenv("CAPITAL_API_KEY", "a key")
		t.Setenv("CAPITAL_IDENTIFIER", "")
		t.Setenv("CAPITAL_PASSWORD", "")
		t.Setenv("WATA_CONFIG_PATH", "")
		var out, wrong bytes.Buffer
		if code := Probe(context.Background(), one.arguments, &out, &wrong); code != one.code || !strings.Contains(wrong.String(), one.says) || out.Len() > 0 {
			t.Errorf("%q: exit code %d, %q", one.arguments, code, wrong.String())
		}
	}
}
