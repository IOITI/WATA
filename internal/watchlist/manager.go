package watchlist

import (
	"context"
	"crypto/sha1" //nolint:gosec // it names a subscription, and hides nothing
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/stream"
	"github.com/IOITI/wata/internal/turbo"
)

// settings is where the configuration says how the turbos are kept ready.
const settings = "trade.config.watchlist_manager"

type direction = turbo.Direction

// fields are what Saxo tells of a turbo followed: its quote, and what the trader needs to order it.
var fields = []string{"Quote", "DisplayAndFormat", "InstrumentPriceDetails", "Commissions"}

// turbos finds them, and chooses: a finder.Finder.
type turbos interface {
	Candidates(ctx context.Context, s finder.Search) (*finder.Candidates, error)
	Choose(s finder.Search, rows []*pyjson.Object, known finder.Known, by finder.Subscribed) (*pyjson.Object, error)
}

// prices are those that Saxo tells as they change: a stream.Stream.
type prices interface {
	Run(ctx context.Context)
	Stop(ctx context.Context)
	Follow(ctx context.Context, wanted []stream.Subscription) error
	Follows(reference string) bool
	Subscriptions() (active, wanted int)
}

// manager keeps the turbo to buy of each index and direction. They are all searched again every few minutes, as the index
// moves away from them, and chosen again among those found at each of their quotes.
type manager struct {
	turbos turbos
	stream prices
	log    *slog.Logger

	exchange    string
	targets     []target
	every       int // seconds from a search of them all to the next
	oldAfter    int // seconds without a price after which a turbo is said to be old
	searchFirst bool

	mu       sync.Mutex
	kept     []*entry          // in the order they were first found
	followed map[string]target // whose prices come by a subscription, by its reference
	began    time.Time         // the last search of them all
	ended    time.Time
	failed   *pyjson.Object // why some could not be found in it
}

// target is what is kept ready: an index, one way.
type target struct {
	index      string
	underlying any // Saxo's number for it, as config.json has it
	direction  direction
}

// entry is what is known of a target.
type entry struct {
	target

	best     *pyjson.Object // the turbo to buy, nil while there is none
	searched time.Time      // when its turbos were found
	priced   time.Time      // when a price of theirs last came
	known    finder.Known
	wanted   []stream.Subscription
	quoted   []quoted
	context  string // of the stream that last told a price
}

// quoted are the turbos whose prices come by one subscription, each once, as Saxo last told them.
type quoted struct {
	by    string // its reference
	rows  []*pyjson.Object
	asked bool // Saxo told them, or refused to: from then on, it tells them or they are left out
}

func newManager(c *config.Config, from turbos, log *slog.Logger) *manager {
	every := c.Whole(settings+".refresh_interval_seconds", 300)
	m := &manager{
		turbos: from, log: logging.Named(log, "src.watchlist_manager.manager"), exchange: c.Text("trade.config.turbo_preference.exchange_id", ""),
		every: every, oldAfter: c.Whole(settings+".stale_after_seconds", every+30),
		searchFirst: c.On(settings+".startup_refresh", true), followed: map[string]target{}, failed: &pyjson.Object{},
	}
	var ways []direction
	for _, one := range c.Section(settings).List("directions") {
		ways = append(ways, direction(pytext.Str(one)))
	}
	if len(ways) == 0 {
		ways = turbo.Directions[:]
	}
	for index, underlying := range c.Rule("allowed_indices").In("indice_ids").All() {
		for _, way := range ways {
			m.targets = append(m.targets, target{index, underlying, way})
		}
	}
	return m
}

// run keeps the turbos ready for as long as serve answers those who ask for them, which it begins once they were searched.
func (m *manager) run(ctx context.Context, serve func() error) error {
	if m.searchFirst {
		err := m.refresh(ctx)
		if ctx.Err() != nil {
			return nil //nolint:nilerr // asked to stop, whatever that cut short
		}
		if err != nil {
			return err
		}
	}
	// Until the last answer is given, after the end of ctx.
	keeping, end := context.WithCancel(context.WithoutCancel(ctx))
	defer end()
	var running sync.WaitGroup
	running.Go(func() { m.stream.Run(keeping) })
	running.Go(func() { m.refreshing(keeping) })
	err := serve()
	end()
	m.stream.Stop(context.WithoutCancel(ctx))
	running.Wait()
	return err
}

func (m *manager) refreshing(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(m.every) * time.Second):
		}
		if err := fault.Try(func() error { return m.refresh(ctx) }); err != nil && ctx.Err() == nil {
			m.log.Error("Watchlist refresh loop failed: " + fault.Told(err))
		}
	}
}

// refresh searches the turbos of every target again, and follows the prices of those found. A target whose search fails
// keeps the turbos it had, whose prices go on coming.
func (m *manager) refresh(ctx context.Context) error {
	m.mu.Lock()
	m.began = pytime.Now()
	m.mu.Unlock()
	found, errs := make([]*entry, len(m.targets)), make([]error, len(m.targets))
	var searching sync.WaitGroup
	for i, one := range m.targets {
		searching.Go(func() { errs[i] = fault.Try(func() (err error) { found[i], err = m.search(ctx, one); return err }) })
	}
	searching.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	wanted, warm := m.keep(found, errs)
	if len(m.targets) == 0 {
		m.log.Warn("Watchlist refresh skipped because no allowed indices were configured.")
		return nil
	}
	if err := m.stream.Follow(ctx, wanted); err != nil {
		if ctx.Err() == nil {
			m.areAsked()
		}
		return err
	}
	m.log.Info(fmt.Sprintf("Watchlist refresh completed: %d/%d entries warm.", warm, len(m.targets)))
	return nil
}

// search finds the turbos of a target.
func (m *manager) search(ctx context.Context, of target) (*entry, error) {
	found, err := m.turbos.Candidates(ctx, m.asks(of))
	if err != nil {
		return nil, err
	}
	now := pytime.Now()
	e := &entry{target: of, best: found.Best, searched: now, priced: now, known: found.Known}
	rows := map[int]*pyjson.Object{}
	for _, row := range found.Rows {
		if uic, is := pyjson.Whole(row.Get("Uic")); is {
			rows[int(uic)] = row
		}
	}
	for _, group := range found.Groups {
		one := quoted{by: of.reference(group.AssetType)}
		for i, uic := range group.UICs {
			if !slices.Contains(group.UICs[:i], uic) {
				one.rows = append(one.rows, rows[uic])
			}
		}
		e.quoted = append(e.quoted, one)
		if len(group.UICs) > 0 {
			e.wanted = append(e.wanted, stream.Subscription{Reference: one.by, AssetType: group.AssetType, UICs: group.UICs, FieldGroups: fields})
		}
	}
	return e, nil
}

func (m *manager) asks(of target) finder.Search {
	return finder.Search{Exchange: m.exchange, Underlying: of.underlying, Direction: of.direction}
}

// reference names the subscription to the prices of a target's turbos of one type, the same at each start.
func (t target) reference(assetType string) string {
	name := fmt.Sprintf("%s:%s:%s", t.index, t.direction, assetType)
	return fmt.Sprintf("wl-%s-%.1s-%.5x", t.index, t.direction, sha1.Sum([]byte(name))) //nolint:gosec // as above
}

// keep takes what the searches of the targets found, and says why the others found nothing. It gives the subscriptions
// wanted, and how many targets have turbos.
func (m *manager) keep(found []*entry, errs []error) (wanted []stream.Subscription, warm int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failed = &pyjson.Object{}
	for i, one := range m.targets {
		if err := errs[i]; err != nil {
			m.failed.Set(one.index+":"+string(one.direction), saxo.Kind(err)+": "+err.Error())
			m.log.Warn(fmt.Sprintf("Watchlist refresh failed for indice=%s direction=%s underlying=%s: %v", one.index, one.direction, pytext.Str(one.underlying), err))
			continue
		}
		if before := m.of(one); before != nil {
			*before = *found[i]
		} else {
			m.kept = append(m.kept, found[i])
		}
	}
	m.ended = pytime.Now()
	for _, e := range m.kept {
		for _, one := range e.wanted {
			m.followed[one.Reference] = e.target
			wanted = append(wanted, one)
		}
	}
	return wanted, len(m.kept)
}

// of is what is kept of a target, nil when nothing ever was. m.mu is held.
func (m *manager) of(one target) *entry {
	at := slices.IndexFunc(m.kept, func(e *entry) bool { return e.index == one.index && e.direction == one.direction })
	if at < 0 {
		return nil
	}
	return m.kept[at]
}

// takePrices chooses again the turbo to buy of a target, once the prices of some of its turbos have changed.
func (m *manager) takePrices(_ context.Context, told stream.Prices) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	one, is := m.followed[told.Of.Reference]
	if !is {
		return nil
	}
	e := m.of(one)
	at := slices.IndexFunc(e.quoted, func(q quoted) bool { return q.by == told.Of.Reference })
	if at < 0 {
		at = len(e.quoted)
		e.quoted = append(e.quoted, quoted{by: told.Of.Reference})
	}
	e.quoted[at].rows, e.quoted[at].asked = told.Rows, true
	e.priced, e.context = pytime.Now(), told.ContextID
	m.leaveOut(e)
	return m.choose(e)
}

// areAsked says that Saxo was asked for the prices of all the turbos kept: those it does not tell from then on are left out.
func (m *manager) areAsked() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.kept {
		for i := range e.quoted {
			e.quoted[i].asked = true
		}
	}
}

// leaveOut drops the turbos of a target whose prices Saxo no longer tells, their subscription having ended without another in
// its place, and says whether there were some: a turbo is not bought on the quote of long ago. m.mu is held.
func (m *manager) leaveOut(e *entry) (some bool) {
	for i, one := range e.quoted {
		if one.asked && len(one.rows) > 0 && !m.stream.Follows(one.by) {
			m.log.Warn(fmt.Sprintf("Saxo no longer tells the prices of %s (%s %s): its %d turbo(s) are left out until the next search.",
				one.by, e.index, e.direction, len(one.rows)))
			e.quoted[i].rows, some = nil, true
		}
	}
	return some
}

// choose chooses the turbo to buy of a target among those there are. m.mu is held.
func (m *manager) choose(e *entry) error {
	var rows []*pyjson.Object
	by := finder.Subscribed{ContextID: e.context, References: map[int64]string{}}
	for _, some := range e.quoted {
		for _, row := range some.rows {
			rows = append(rows, row)
			if uic, is := pyjson.Whole(row.Get("Uic")); is {
				by.References[uic] = some.by
			}
		}
	}
	best, err := m.turbos.Choose(m.asks(e.target), rows, e.known, by)
	if none := (*finder.NotFound)(nil); err != nil && !errors.As(err, &none) {
		return err
	}
	e.best = best
	return nil
}

// ready is the turbo to buy of an index, named, or by Saxo's number for it, with how old it is; nil when there is none.
func (m *manager) ready(index, underlying string, way direction) *pyjson.Object {
	if index == "" {
		at := slices.IndexFunc(m.targets, func(one target) bool { return pytext.Str(one.underlying) == underlying })
		if at < 0 {
			return nil
		}
		index = m.targets[at].index
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.of(target{index: index, direction: way})
	if e != nil && m.leaveOut(e) {
		if err := m.choose(e); err != nil {
			e.best = nil
		}
	}
	if e == nil || e.best == nil {
		return nil
	}
	ready := e.best.Clone()
	ready.Set("watchlist", pyjson.Obj(
		"source", "background-watchlist-manager",
		"indice", e.index,
		"underlying_uic", e.underlying,
		"direction", string(e.direction),
		"cached_at", dated(e.priced),
		"price_last_updated_at", dated(e.priced),
		"search_refreshed_at", dated(e.searched),
		"stale_after_seconds", m.oldAfter,
		"stale", m.isOld(e),
		"last_refresh_completed_at", dated(m.ended),
	))
	return ready
}

func (m *manager) isOld(e *entry) bool {
	return pytime.Now().Sub(e.priced) > time.Duration(m.oldAfter)*time.Second
}

// dated is a moment as those who ask read it, null when it never came.
func dated(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.Format(pytime.Zulu)
}

// state is how the turbos are kept, and whether some are.
func (m *manager) state() (ready bool, state *pyjson.Object) {
	active, wanted := m.stream.Subscriptions()
	m.mu.Lock()
	defer m.mu.Unlock()
	old := 0
	for _, e := range m.kept {
		if m.isOld(e) {
			old++
		}
	}
	ready = len(m.targets) == 0 || len(m.kept) > 0
	return ready, pyjson.Obj(
		"service", role,
		"ready", ready,
		"configured_targets", len(m.targets),
		"warm_entries", len(m.kept),
		"stale_entries", old,
		"active_stream_subscriptions", active,
		"desired_stream_subscriptions", wanted,
		"refresh_interval_seconds", m.every,
		"stale_after_seconds", m.oldAfter,
		"last_refresh_started_at", dated(m.began),
		"last_refresh_completed_at", dated(m.ended),
		"last_refresh_errors", m.failed,
	)
}
