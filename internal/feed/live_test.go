package feed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheBarInProgressIsPythons(t *testing.T) {
	reference.Each(t, "forming", func(c struct{ Taken [][3]json.RawMessage }) error {
		var bar forming
		for i, one := range c.Taken {
			var start int64
			var quote *[2]reference.Float
			var row []any
			if err := errors.Join(json.Unmarshal(one[0], &start), json.Unmarshal(one[1], &quote), json.Unmarshal(one[2], &row)); err != nil {
				return err
			}
			if quote == nil {
				bar.stop(start)
				continue
			}
			is := bar.take(start, bars.Quote{Bid: float64(quote[0]), Ask: float64(quote[1])})
			prices := fmt.Sprint(is.Start, is.Bid.Open, is.Bid.High, is.Bid.Low, is.Bid.Close, is.Ask.Open, is.Ask.High, is.Ask.Low, is.Ask.Close, is.Updates)
			if want := pricesOf(row); prices != want {
				return reference.Different(fmt.Sprint("quote ", i), prices, want)
			}
		}
		return nil
	})
}

// pricesOf are those of a row as Python wrote them, whose numbers are texts.
func pricesOf(row []any) string {
	numbers := make([]any, len(row))
	for i, one := range row {
		numbers[i] = one
		if text, is := one.(string); is {
			var x reference.Float
			_ = json.Unmarshal([]byte(`"`+text+`"`), &x)
			numbers[i] = float64(x)
		} else {
			numbers[i] = int64(one.(float64))
		}
	}
	return fmt.Sprint(numbers...)
}

// The chart is shown the bar as it forms, and the database the bar as it closed: they are the same.
func TestTheBarSeenFormingIsTheOneRecorded(t *testing.T) {
	const began = 1_792_051_200
	for seed := range uint64(25) {
		draw := rand.New(rand.NewPCG(seed, 0))
		var recorded bars.Builder[string]
		var live forming
		seen := map[int64]string{}
		at, bid := time.Unix(began, 0), 25000.0
		for range 400 {
			at = at.Add([]time.Duration{50, 300, 1200, 4000, 9900, 10}[draw.IntN(6)] * time.Millisecond)
			start := bars.StartOf(at)
			luck := draw.Float64()
			if luck < 0.05 {
				recorded.Unquoted("US100", at)
				live.stop(start)
				continue
			}
			quote := bars.Quote{Bid: bid, Ask: bid + 1} // the same again, one time in seven
			if luck < 0.85 {
				bid += []float64{-0.5, -0.25, 0.25, 0.5, 1}[draw.IntN(5)]
				quote = bars.Quote{Bid: bid, Ask: bid + []float64{0.8, 1, 1.2}[draw.IntN(3)]}
			}
			recorded.Quoted("US100", quote, at)
			seen[start] = fmt.Sprint(row(live.take(start, quote)))
		}
		compared := 0
		for _, bucket := range recorded.CloseUntil(at.Add(bars.Seconds * time.Second)) {
			for _, bar := range bucket.Bars {
				if last, was := seen[bar.Start]; was {
					if compared++; last != fmt.Sprint(row(bar)) {
						t.Fatalf("seed %d: the chart was shown %s last, and %v was recorded", seed, last, row(bar))
					}
				}
			}
		}
		if compared < 50 {
			t.Errorf("seed %d: only %d bars were compared", seed, compared)
		}
	}
}

// rabbits is a RabbitMQ of the tests.
type rabbits struct {
	sent []string
	err  error
}

func (r *rabbits) Send(_ context.Context, key string, message []byte, _ time.Duration) error {
	if r.err == nil {
		r.sent = append(r.sent, key+" "+string(message))
	}
	return r.err
}

func TestPricesGoOutUnderTheirKeys(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		to := &rabbits{}
		p := newPublisher(to, slog.New(slog.DiscardHandler))
		bar := bars.OpenOn("US100", 1_792_051_200, bars.Quote{Bid: 25000, Ask: 25001})
		bar.Updates = 1
		p.quote(capital.Quote{Epic: "US100", Bid: 25000, Ask: 25001, Quoted: time.UnixMilli(1_792_051_200_200)}, 1_792_051_200_250, bar)
		p.quote(capital.Quote{Epic: "US100", Bid: 25000, Ask: 25001}, 1_792_051_200_251, bar)
		p.bar("US100", bar)
		p.state("US100", capital.Tradeable)
		p.state("US100", "CLOSED")
		ctx, stop := context.WithCancel(t.Context())
		go p.run(ctx)
		synctest.Wait()
		stop()

		const prices = `[1792051200,25000.0,25000.0,25000.0,25000.0,25001.0,25001.0,25001.0,25001.0,1]`
		want := []string{
			`capital.US100.quote {"type":"quote","ref":"capital/US100","t":1792051200200,"rx":1792051200250,"bid":25000.0,"ask":25001.0,"bar":` + prices + `}`,
			`capital.US100.quote {"type":"quote","ref":"capital/US100","t":null,"rx":1792051200251,"bid":25000.0,"ask":25001.0,"bar":` + prices + `}`,
			`capital.US100.bar {"type":"bar","ref":"capital/US100","bar":` + prices + `}`,
			`capital.US100.state {"type":"state","ref":"capital/US100","market":"open","status":"TRADEABLE"}`,
			`capital.US100.state {"type":"state","ref":"capital/US100","market":"closed","status":"CLOSED"}`,
		}
		if !slices.Equal(to.sent, want) {
			t.Errorf("sent %q", to.sent)
		}
		if did := p.figures(); did != (published{sent: 5}) {
			t.Errorf("figures %+v", did)
		}
	})
}

// A stream must never wait for RabbitMQ: what does not fit is dropped, the oldest kept.
func TestAPriceNeverWaitsForAPlace(t *testing.T) {
	p := newPublisher(&rabbits{}, slog.New(slog.DiscardHandler))
	for range mostWaiting + 3 {
		p.state("US100", capital.Tradeable)
	}
	if did := p.figures(); did.dropped != 3 || len(p.waiting) != mostWaiting {
		t.Errorf("%d dropped, %d waiting", did.dropped, len(p.waiting))
	}
}

func TestAPriceThatWaitedTooLongIsNotSentLate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		to := &rabbits{}
		p := newPublisher(to, slog.New(slog.DiscardHandler))
		p.state("US100", capital.Tradeable)
		time.Sleep(longestWait + time.Millisecond)
		p.state("US100", "CLOSED")
		ctx, stop := context.WithCancel(t.Context())
		go p.run(ctx)
		synctest.Wait()
		stop()
		if did := p.figures(); did.sent != 1 || did.dropped != 1 || len(to.sent) != 1 {
			t.Errorf("figures %+v, sent %q", did, to.sent)
		}
	})
}

// While RabbitMQ is away nothing waits for it: it is asked again five seconds later, by the first price that comes.
func TestRabbitMQIsLeftAloneOnceItFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		to := &rabbits{err: errors.New("away")}
		p := newPublisher(to, slog.New(slog.DiscardHandler))
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		go p.run(ctx)
		p.state("US100", capital.Tradeable)
		synctest.Wait()
		to.err = nil
		p.state("US100", capital.Tradeable)
		time.Sleep(leftAlone - time.Nanosecond)
		p.state("US100", capital.Tradeable)
		synctest.Wait()
		if did := p.figures(); did.dropped != 3 || !did.failing || did.sent != 0 || len(p.waiting) != 0 {
			t.Errorf("figures %+v, %d waiting", did, len(p.waiting))
		}
		time.Sleep(time.Nanosecond)
		p.state("US100", capital.Tradeable)
		synctest.Wait()
		if did := p.figures(); did.sent != 1 || did.failing || did.lastError == "" {
			t.Errorf("figures %+v once it answers", did)
		}
	})
}

// away is a RabbitMQ that takes nothing: what it is sent waits until that is given up.
type away struct{ asked int }

func (a *away) Send(ctx context.Context, _ string, _ []byte, _ time.Duration) error {
	a.asked++
	<-ctx.Done()
	return ctx.Err()
}

// The feed stops while RabbitMQ is taking a price: those that wait behind it are not offered, here as in the Python.
func TestNothingIsSentOnceTheFeedStops(t *testing.T) {
	for range 40 { // of a select whose cases are all ready, Go takes one at random
		synctest.Test(t, func(t *testing.T) {
			rabbit := &away{}
			p := newPublisher(rabbit, slog.New(slog.DiscardHandler))
			for range 5 {
				p.state("US100", "TRADEABLE")
			}
			ctx, stop := context.WithCancel(t.Context())
			time.AfterFunc(time.Second, stop)
			p.run(ctx)
			if rabbit.asked != 1 {
				t.Fatalf("%d prices were offered, all but one to a RabbitMQ that the feed had left", rabbit.asked)
			}
		})
	}
}
