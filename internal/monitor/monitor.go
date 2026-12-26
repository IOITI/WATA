// Package monitor is the position monitor: it watches the positions WATA holds, sells them when a threshold, the end of
// the day or a US release says so, and keeps WATA's rows true to what Saxo holds.
//
// Several things go on at once, each at its own pace:
//
//   - Saxo's stream tells the positions with their prices, about once a second: each is judged on its new quote, and what is
//     to be sold is sold at once (look);
//   - every second, what comes with time rather than with a price: the sales to be tried again, the end of the day, a
//     release ahead, a position judged on the index between two quotes of its own (keepFlat);
//   - every half minute, and as soon as a position leaves the stream, WATA's rows are set against what Saxo says it holds:
//     what was sold behind WATA's back is closed, what WATA bought and lost is found again (reconcile);
//   - every five seconds, whether the stream still brings prices; Saxo is asked for them while it does not (watchStream);
//   - and what the admin and the trader ask over the queue: a position to sell, the report of the day (operations).
//
// What is to be sold is an intent, tried until Saxo no longer lists the position, whoever decided it and whoever sold it.
package monitor

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/broker"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/turbo"
)

const (
	// tablesWithin is how long a sale may be held back by a table that is slow, and tablesRest how long the tables are left
	// alone after one did not answer: what they said last stands for them.
	tablesWithin = time.Second
	tablesRest   = 5 * time.Second
	// unpricedFor is how many seconds a position may be without a price before the operator hears of it.
	unpricedFor = 30

	// What the lines have always been said under: those of the service, and those of the sales.
	mainLog  = "__main__"
	salesLog = "src.trade.async_services"
)

// monitor is what is known of the positions held, and what is to be done with them.
//
// Whatever is done with them holds mu from its beginning to its end, but while it waits for something outside: Saxo, a
// table, a message (aside). So two of the things that go on at once never judge or sell a position in the middle of one
// another, and none waits for another's network.
type monitor struct {
	settings *settings
	broker   *broker.Broker
	records  *broker.Records // of the orders sent
	sales    *broker.Sales   // which holds what keeps a position from being sold twice
	rows     rows
	stream   source
	index    *index // nil when positions are judged on Saxo's quotes alone
	say      func(ctx context.Context, text string) error
	report   func(ctx context.Context) error
	results  string // the folder where each result seen is written down
	main     *slog.Logger
	log      *slog.Logger

	left chan struct{} // holds one once a position left the stream

	mu       sync.Mutex
	stopping bool
	inHand   sync.WaitGroup // the sales under way; none is added once stopping

	// What the stream told last.
	told      bool // it told something at all
	latest    positions
	listed    ids // those it told, whatever was dropped from latest since
	updatedAt float64
	// A position that the stream did not tell of was seen to be held then, 0 for none.
	heldSince float64
	// The stream has been silent since then, 0 while it is not, and the operator was told.
	silentSince float64
	silenceSaid bool

	// What the tables said last.
	managed   []postgres.OpenPosition
	known     bool
	today     *float64 // the day's result, in percent
	restUntil time.Time
	best      unsaved
	worst     unsaved

	watched map[string]*watched
	intents intents
	toSell  table // where they are kept
	// Until then, in seconds since 1970, a sale is looked for at Saxo before each of the monitor's own: 0 where WATA has one
	// server.
	looksFirst float64
	lost       map[string]float64 // the positions at Saxo without a row, and since when
	foreign    map[string]bool    // those among them that WATA did not buy, as it was said
	matched    map[string]bool    // the purchases without an answer whose position was found
	// saidSold are the positions sold elsewhere whose loss was noted, and whether their end was said, while their row is not
	// written: neither is made again.
	saidSold map[string]bool
}

// source is Saxo's stream (stream.Stream).
type source interface {
	Connected() bool
	LastHeard() time.Time
	Forget(ids ...string) []string
}

// rows are WATA's tables (postgres.DB).
type rows interface {
	broker.Tables
	broker.Rows
	broker.Days
	KeepBest(ctx context.Context, positionID string, percent float64) error
	KeepWorst(ctx context.Context, positionID string, percent float64) error
	RecordPosition(ctx context.Context, p postgres.Position) error
	SaleReasons(ctx context.Context, positionIDs []string) (map[string]string, error)
	Purchases(ctx context.Context, orderIDs []string) (map[string]postgres.Purchase, error)
	UnansweredPurchases(ctx context.Context, since time.Time) ([]postgres.Unanswered, error)
	ReplaceLiveValues(ctx context.Context, values []postgres.LiveValue) error
	ToSell(ctx context.Context) ([]postgres.ToSell, error)
	ReplaceToSell(ctx context.Context, wanted []postgres.ToSell) error
}

// watched is what is kept of a position for as long as WATA manages it.
type watched struct {
	best  *float64 // the best result it reached, in percent; nil while its row was not read
	worst float64  // the worst, 0 until it falls under its open
	live  *postgres.LiveValue

	unpriced     float64 // since when Saxo gives no price of it, 0 while it gives one
	unpricedSaid bool

	fresh   turbo.Fresh
	waiting float64 // since when it waits for a quote newer than its purchase

	quote   quote // Saxo's last of it, from which it is estimated between two
	between turbo.Between
	level   *float64 // where its turbo is knocked out, 0 when its name does not say; nil until it is read
}

type quote struct {
	bid, ask float64
	asked    bool // an ask came with it
}

// watching is what is kept of a position, from now on when nothing was.
func (m *monitor) watching(id string) *watched {
	one := m.watched[id]
	if one == nil {
		one = &watched{}
		m.watched[id] = one
	}
	return one
}

// forgetOthers drops what was kept of the positions that WATA no longer manages.
func (m *monitor) forgetOthers(managed []postgres.OpenPosition) {
	held := make(map[string]bool, len(managed))
	for _, one := range managed {
		held[one.ID] = true
	}
	gone := func(id string) bool { return !held[id] }
	maps.DeleteFunc(m.watched, func(id string, _ *watched) bool { return gone(id) })
	m.best.forget(gone)
	m.worst.forget(gone)
}

// aside does something that is waited for while the others go on: what was read before it may have changed after it.
func (m *monitor) aside(do func()) {
	m.mu.Unlock()
	defer m.mu.Lock()
	do()
}

// tell sends a message to the operator, and waits for it to be taken.
func (m *monitor) tell(ctx context.Context, text string) (err error) {
	m.aside(func() { err = m.say(ctx, text) })
	return err
}

// tellBeside sends one that no sale is to wait for.
func (m *monitor) tellBeside(ctx context.Context, text string) {
	ctx = context.WithoutCancel(ctx)
	m.sales.Beside("The operator could not be told", func() {
		if err := m.say(ctx, text); err != nil {
			m.log.Error("The operator could not be told: " + err.Error())
		}
	})
}

// positions are those Saxo lists, in its order.
type positions []saxo.Position

// of is the one of an id, nil when it is not listed.
func (all positions) of(id string) *saxo.Position {
	for i := len(all) - 1; i >= 0; i-- { // of two of an id, the last one told
		if all[i].ID == id {
			return &all[i]
		}
	}
	return nil
}

func (all positions) lists(id string) bool { return all.of(id) != nil }

// but are those listed that are not dropped.
func (all positions) but(dropped func(id string) bool) positions {
	kept := make(positions, 0, len(all))
	for _, one := range all {
		if !dropped(one.ID) {
			kept = append(kept, one)
		}
	}
	return kept
}

// now is the moment of a decision, in seconds since 1970.
func now() float64 { return pytime.Timestamp(time.Now()) }
