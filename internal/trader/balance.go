package trader

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/pynum"
)

// balance is the cash there is to buy with, as Saxo last said, and whether an order may still be sized on it.
//
// An entry asks for it again, which takes some 45 ms of its way to an order. The one read between two signals may stand
// for it, where the operator says so (lasts), only while nothing can have moved cash since: it was read with nothing held
// before nor after in WATA's rows, no order of the trader's has gone since, and nothing is held now. The position monitor
// sells only what is held, and a position is held in the rows until its sale is written.
//
// Cash moved from outside WATA in those seconds is not known of: the order is then a little small, or refused for funds and
// sent again with fewer turbos, as any other.
type balance struct {
	read  func(ctx context.Context) (float64, error) // asks Saxo
	lasts float64                                    // how old, in seconds, one may be for an order; 0 when each asks

	mu     sync.Mutex
	power  float64
	at     time.Time // when it was read, zero for none
	drops  int       // how many times what was read was told to be of no use: one read across such a moment is not kept
	moves  int       // how many times orders of the trader's may have moved cash
	proven int       // moves at the reading that was made with nothing held, plus one; 0 while there is none
}

// refresh asks Saxo, and keeps the answer, unless a sale or a purchase went while Saxo was asked: it may be of before.
func (b *balance) refresh(ctx context.Context) (float64, error) {
	b.mu.Lock()
	drops := b.drops
	b.mu.Unlock()
	power, err := b.read(ctx)
	if err != nil {
		return 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.drops == drops {
		b.power, b.at = power, time.Now()
	}
	return power, nil
}

// now is what an order is sized on.
func (b *balance) now(ctx context.Context, log *slog.Logger) (float64, error) {
	b.mu.Lock()
	power, at := b.power, b.at
	b.mu.Unlock()
	if age := time.Since(at).Seconds(); !at.IsZero() && b.lasts > 0 && age <= b.lasts {
		log.Info(fmt.Sprintf("Using cached spending power %s (age=%.1fs)", pynum.Repr(power), age))
		return power, nil
	}
	return b.refresh(ctx)
}

// forget has the next order ask for it.
func (b *balance) forget() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.at = time.Time{}
	b.drops++
}

// moved says that an order of the trader's goes, or went: no reading stands.
func (b *balance) moved() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.moves++
	b.drops++
	b.proven = 0
}

// mark is taken before a reading, for prove.
func (b *balance) mark() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.moves
}

// prove says that a balance was read since a mark, with nothing held (flat) before it and after.
func (b *balance) prove(mark int, flat bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.proven = 0
	if flat && mark == b.moves {
		b.proven = b.moves + 1
	}
}

// stands says whether the last reading may size an order now, given that nothing is held as far as is known.
func (b *balance) stands(flat bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return flat && b.proven == b.moves+1
}
