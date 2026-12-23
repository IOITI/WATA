package trader

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rabbit"
)

// handOverWithin is how long the queue is waited for: the trader handles one signal after the other.
const handOverWithin = 5 * time.Second

// handOver asks the position monitor to sell a position, and says whether it was asked: a close_position message in the
// queue of the operations, the one the console sends for the operator, with the reason of the sale. The monitor keeps the
// position to be sold until Saxo lists it no longer, and does nothing for a message over a minute old, which has waited while
// it was down.
func toMonitor(publish func(ctx context.Context, message []byte) error, log *slog.Logger) func(ctx context.Context, positionID, reason string) bool {
	log = logging.Named(log, "src.trade.ops_queue")
	return func(ctx context.Context, positionID, reason string) bool {
		message := pyjson.Obj(
			"action", "close_position", "position_id", positionID,
			"requested_at", time.Now().UTC().Format("2006-01-02T15:04:05Z"), "reason", reason,
		)
		ctx, stop := context.WithTimeout(ctx, handOverWithin)
		defer stop()
		if err := publish(ctx, pyjson.MustMarshal(message, pyjson.Style{})); err != nil {
			log.Error(fmt.Sprintf("Could not hand the sale of position %s to the position monitor: %s", positionID, wordsOf(err)))
			return false
		}
		log.Info(fmt.Sprintf("Sent to %s: %s", rabbit.Ops.Name, pytext.ReprOf(message)))
		return true
	}
}

// wordsOf is what kept RabbitMQ from taking a message, as Python writes the error.
func wordsOf(err error) string {
	kind := rabbit.Kind(err)
	if kind == "TimeoutError" {
		return kind + "()"
	}
	return fmt.Sprintf("<%s: (%s,)>", kind, pytext.Repr(err.Error())) // as its library's own errors show themselves
}
