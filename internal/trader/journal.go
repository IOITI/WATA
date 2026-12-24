package trader

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// What became of a signal.
const (
	executed = "executed" // a position was opened
	closed   = "closed"   // positions were sold
	refused  = "refused"  // a rule refused it
	failed   = "failed"   // something went wrong
	ignored  = "ignored"  // there was nothing to do
)

// writeWithin is how long a row of the journal has to be written, and those under way at a stop.
const writeWithin = 5 * time.Second

// journal keeps what the trader did with each signal, for the console: why was this one not traded? It is written beside
// what the trader does, which never waits for it, nor fails with it.
type journal struct {
	write   func(ctx context.Context, d postgres.Decision) error
	log     *slog.Logger
	noted   recent // the first outcome of a signal is the one that counts
	writing program.Background
}

func newJournal(write func(ctx context.Context, d postgres.Decision) error, log *slog.Logger) *journal {
	return &journal{write: write, log: logging.Named(log, "src.trade.signal_journal"), noted: recent{most: 512}}
}

// record notes what became of a signal, the position and the order it gave if it gave any.
func (j *journal) record(signal *pyjson.Object, outcome, reason, positionID, orderID string) {
	id, _ := signal.Get("signal_uuid").(string)
	if id == "" || !j.noted.first(id) {
		return
	}
	decision := postgres.Decision{
		SignalUUID: id, Action: signal.Text("action"), Index: signal.Text("indice"), Confidence: confidenceOf(signal),
		DecidedAt: pytime.Now(), Outcome: outcome, Reason: reason, PositionID: positionID, OrderID: orderID,
	}
	for _, one := range []struct {
		key string
		at  *time.Time
	}{{"signal_timestamp", &decision.SignalAt}, {"received_timestamp", &decision.ReceivedAt}, {"alert_timestamp", &decision.AlertAt}} {
		moment, err := postgres.Moment(signal.Text(one.key), one.key)
		if err != nil {
			j.failed(id, err)
			return
		}
		*one.at = moment
	}
	j.writing.Go(j.log, "Could not journal the outcome of signal "+id, func() {
		ctx, stop := context.WithTimeout(context.Background(), writeWithin)
		defer stop()
		if err := j.write(ctx, decision); err != nil {
			j.failed(id, err)
		}
	})
}

func (j *journal) failed(id string, err error) {
	j.log.Warn(fmt.Sprintf("Could not journal the outcome of signal %s: %s", id, broker.Repr(err)))
}

// wait gives the rows under way a time to be written in, at a stop.
func (j *journal) wait() { j.writing.Wait(writeWithin) }

// confidenceOf is a signal's, nil when it says none.
func confidenceOf(signal *pyjson.Object) *float64 {
	if confidence, is := pyjson.Number(signal.Get("confidence")); is {
		return &confidence
	}
	return nil
}
