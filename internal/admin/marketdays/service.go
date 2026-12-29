// Package marketdays is the console's Market days: what each session of the index was, kept beside the backtests and
// computed behind the pages; what the configurations' runs, and the live rules, made of each; and the days that
// resemble one. Nothing here trades, and what was tested stays tested on the days it was.
package marketdays

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/daykind"
	"github.com/IOITI/wata/internal/admin/daynotes"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/research/experiments"
)

const (
	folder            = "market_days"
	tick              = 300 * time.Second
	perPass           = 20
	retryDays         = 14
	settleSeconds     = 120
	previousCloseDays = 7
	listingSeconds    = 60
	todaySeconds      = 60
	realSeconds       = 60
	keptAnswers       = 48
	keptSessions      = 12_000
)

// Described is an index as the pages of the data describe it.
type Described struct {
	Description any
	First, Last int64 // the seconds of its first and last bar
}

// Reader gives the index's prices.
type Reader interface {
	// Described is nil for an index nothing is recorded of.
	Described(ctx context.Context, asset Asset) (*Described, error)
	// Minutes are the minute bars of a period, at the middle.
	Minutes(ctx context.Context, asset Asset, start, end float64) ([]daykind.Bar, error)
}

// Runs are the console's backtests, as far as the market days read them.
type Runs interface {
	Days(id string) ([]*pyjson.Object, error)
	Trades(id string) ([]*pyjson.Object, error)
	Signals(id string) ([]*pyjson.Object, error)
	SettingsOf(id string) (*pyjson.Object, error)
	Paper(withReports bool) *pyjson.Object
}

// Options are what the service is made of.
type Options struct {
	// Backtests is the folder of the backtests, in which the market days have theirs.
	Backtests  string
	ConfigPath string
	Reader     Reader
	// Runs is nil while backtests are off, and Configurations with it.
	Runs Runs
	// Configurations lists the backtests' configurations, each with every run of it: {"items": […]}.
	Configurations func(context.Context) (*pyjson.Object, error)
	// Rules are the signal rules as they are kept; nil for none.
	Rules func() ([]*pyjson.Object, error)
	// Positions are those opened from the signals of rules between two moments; nil when they cannot be read.
	Positions func(ctx context.Context, rules []string, from, to time.Time) ([]*pyjson.Object, error)
	// LockBox is the days kept for a candidate's last check, nil for none.
	LockBox func() *experiments.LockBox
	// Kept is what the recurring failures read elsewhere in the console.
	Kept  Kept
	Clock func() time.Time
	News  *market.NewsCalendar
	Days  *market.DaysCalendar
	Log   *slog.Logger
	// Redact gives a text without any secret.
	Redact func(string) string
}

// Service keeps what each session was and answers the pages.
type Service struct {
	Options
	folder string
	store  featureStore
	// Notes are what was written of days.
	Notes *daynotes.Notes

	settingsMu sync.Mutex
	wake       chan struct{}

	mu        sync.Mutex // guards what follows
	typed     cache[[]*pyjson.Object]
	analyses  cache[*analysis]
	prepared  cache[*daykind.Prepared]
	matrices  cache[*pyjson.Object]
	real      cache[timed[*pyjson.Object]]
	results   cache[*pyjson.Object]
	made      cache[map[string]*made]
	today     map[string]timed[*daykind.Kept]
	listing   *timed[[]*pyjson.Object]
	paper     *timed[*pyjson.Object]
	pending   map[string]int
	forgotten map[string]int // of the sessions told again to be computed, those since an index's were last read
	computing bool
	said      string
}

type timed[T any] struct {
	at    float64
	value T
}

// cache keeps answers in the order they came, the oldest dropped first. The service's lock guards it.
type cache[V any] struct {
	keys []string
	kept map[string]V
}

func (c *cache[V]) get(key string) (V, bool) {
	value, there := c.kept[key]
	return value, there
}

func (c *cache[V]) put(key string, value V) {
	if c.kept == nil {
		c.kept = map[string]V{}
	}
	if _, there := c.kept[key]; !there {
		c.keys = append(c.keys, key)
	}
	c.kept[key] = value
}

func (c *cache[V]) drop() {
	delete(c.kept, c.keys[0])
	c.keys = c.keys[1:]
}

// remember puts a value, one dropped first when the cache is full.
func (c *cache[V]) remember(key string, value V) {
	if len(c.keys) >= keptAnswers {
		c.drop()
	}
	c.put(key, value)
}

// within puts a value, the oldest dropped until all of them hold this much; the one put stays, whatever it holds.
func (c *cache[V]) within(most int, key string, value V, size func(V) int) {
	c.put(key, value)
	held := 0
	for _, one := range c.kept {
		held += size(one)
	}
	for held > most && len(c.keys) > 1 {
		held -= size(c.kept[c.keys[0]])
		c.drop()
	}
}

func (c *cache[V]) clear() { c.keys, c.kept = nil, nil }

func read[V any](s *Service, c *cache[V], key string) (V, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return c.get(key)
}

func keep[V any](s *Service, c *cache[V], key string, value V) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.remember(key, value)
}

// New is the service of the market days.
func New(options Options) *Service {
	kept := filepath.Join(options.Backtests, folder)
	return &Service{
		Options: options, folder: kept, store: featureStore{folder: filepath.Join(kept, "features")},
		Notes: daynotes.New(kept, options.Redact, options.Clock), wake: make(chan struct{}, 1),
		today: map[string]timed[*daykind.Kept]{}, pending: map[string]int{}, forgotten: map[string]int{},
	}
}

func (s *Service) now() float64 { return pytime.Timestamp(s.Clock()) }

// Wake has the sessions that are missing computed now.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// RunFinished forgets the list of configurations and the paper days, which a run that ended may change.
func (s *Service) RunFinished() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listing, s.paper = nil, nil
}

// Keep computes the missing sessions, a few at a time, until ctx ends.
func (s *Service) Keep(ctx context.Context) {
	for ctx.Err() == nil {
		left, err := s.CatchUp(ctx, perPass)
		if err != nil && ctx.Err() == nil {
			said := fmt.Sprintf("%s: %s", kindOf(err), err)
			s.mu.Lock()
			again := said == s.said
			s.said = said
			s.mu.Unlock()
			if !again {
				s.Log.Warn(fmt.Sprintf("Market days: the sessions could not be computed (%s)", said))
			}
		}
		wait, woken := time.Second, s.wake
		if err != nil || left == 0 {
			wait = tick
		} else {
			woken = nil
		}
		select {
		case <-ctx.Done():
		case <-woken:
		case <-time.After(wait):
		}
	}
}

// kindOf is the name Python gives the class of an error.
func kindOf(err error) string {
	var named interface{ Kind() string }
	switch {
	case IsUnreadable(err):
		return "Unreadable"
	case errors.As(err, &named):
		return named.Kind()
	}
	return "Exception"
}

func (s *Service) usDay(session pytime.Date) (us string, earlyClose float64, name any) {
	if s.Days != nil {
		if day, is := s.Days.Closed(session); is {
			return daykind.USClosed, 0, day.Name
		}
		if day, is := s.Days.EarlyClose(session); is {
			return daykind.EarlyClose, day.Close, day.Name
		}
	}
	return daykind.USOpenDay, 0, nil
}

// span is the minutes a session is read from, and its early close.
func (s *Service) span(session pytime.Date, windows []daykind.Window) (start, end, early float64, err error) {
	_, early, _ = s.usDay(session)
	closing := daykind.USClose(session, early)
	start, end = closing-30*60, closing
	for _, window := range windows {
		from, to, is, err := window.Bounds(session, early)
		if err != nil {
			return 0, 0, 0, err
		}
		if is {
			start, end = min(start, from), max(end, to)
		}
	}
	return start, end, early, nil
}

// sessionsOf are an index's sessions, none when its file cannot be read.
func (s *Service) sessionsOf(asset Asset) (*pyjson.Object, error) {
	sessions, err := s.store.sessions(asset)
	if IsUnreadable(err) {
		return &pyjson.Object{}, nil
	}
	return sessions, err
}

func (s *Service) previous(session pytime.Date, sessions *pyjson.Object, others []Asset) (*pyjson.Object, error) {
	held := []*pyjson.Object{sessions}
	for _, other := range others {
		of, err := s.sessionsOf(other)
		if err != nil {
			return nil, err
		}
		held = append(held, of)
	}
	for i, of := range held {
		for back := 1; back <= previousCloseDays; back++ {
			day := session.Add(-back).String()
			closed := of.In(day).In("close")
			if closed.Len() == 0 {
				continue
			}
			found := pyjson.Obj("close", closed.Get("price"), "session", day)
			if i > 0 {
				found.Set("asset", others[i-1].Ref())
			}
			return found, nil
		}
	}
	return nil, nil
}

func (s *Service) entry(ctx context.Context, asset Asset, session pytime.Date, windows []daykind.Window,
	sessions *pyjson.Object, others []Asset, upto *float64,
) (*pyjson.Object, error) {
	us, early, name := s.usDay(session)
	start, end, _, err := s.span(session, windows)
	if err != nil {
		return nil, err
	}
	until := end
	if upto != nil {
		until = min(end, *upto)
	}
	found, err := s.Reader.Minutes(ctx, asset, start, until)
	if err != nil {
		return nil, err
	}
	previous, err := s.previous(session, sessions, others)
	if err != nil {
		return nil, err
	}
	entry, err := daykind.Session{
		Day: session, Windows: windows, Previous: previous, US: us, EarlyClose: early, Upto: upto,
	}.Entry(found)
	if err != nil {
		return nil, err
	}
	entry.Set("windows_digest", daykind.WindowsDigest(windows))
	if pyjson.Truthy(name) {
		entry.Set("us_name", name)
	}
	return entry, nil
}

// whole says whether a session needs nothing more.
func whole(entry *pyjson.Object, minCoverage float64) bool {
	if entry.Get("us") == daykind.USClosed {
		return true
	}
	for _, features := range entry.In("windows").All() {
		if of, is := features.(*pyjson.Object); is && daykind.Complete(of, minCoverage) {
			return true
		}
	}
	return false
}

// due are the sessions to compute, the earliest first.
func (s *Service) due(described *Described, found *settings, sessions *pyjson.Object, others []Asset, now float64,
) ([]pytime.Date, error) {
	zone := found.windows[0].Timezone
	day, err := daykind.SessionOf(float64(described.First), zone)
	if err != nil {
		return nil, err
	}
	last, err := daykind.SessionOf(now, zone)
	if err != nil {
		return nil, err
	}
	today, digest := last.String(), found.digest()
	var due []pytime.Date
	for ; !last.Before(day); day = day.Add(1) {
		if !daykind.IsSession(day) {
			continue
		}
		start, end, _, err := s.span(day, found.windows)
		if err != nil {
			return nil, err
		}
		if end+settleSeconds > now || start >= float64(described.Last) {
			continue
		}
		entry, _ := sessions.Get(day.String()).(*pyjson.Object)
		version, _ := pyjson.Number(entry.Get("v"))
		switch {
		case entry == nil || version != daykind.FeaturesVersion || entry.Get("windows_digest") != digest:
			due = append(due, day)
		case !whole(entry, found.minCoverage) && entry.Get("tried") != today && last.Sub(day) <= retryDays:
			due = append(due, day)
		case entry.Get("previous") == nil && entry.Get("us") != daykind.USClosed:
			previous, err := s.previous(day, sessions, others)
			if err != nil {
				return nil, err
			}
			if previous != nil {
				due = append(due, day)
			}
		}
	}
	return due, nil
}

func without(assets []Asset, one Asset) []Asset {
	return slices.DeleteFunc(slices.Clone(assets), func(a Asset) bool { return a == one })
}

// CatchUp computes most of the missing sessions, the oldest first, and says how many are left.
func (s *Service) CatchUp(ctx context.Context, most int) (int, error) {
	s.mu.Lock()
	if s.computing {
		defer s.mu.Unlock()
		return s.pendingAll(), nil
	}
	s.computing = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.computing = false
		s.mu.Unlock()
	}()
	config, found, err := s.current()
	if err != nil {
		return 0, err
	}
	now, left := s.now(), most
	tracked := Tracked(config)
	for _, asset := range tracked {
		described, err := s.Reader.Described(ctx, asset)
		if err != nil {
			return 0, err
		}
		if described == nil {
			s.mu.Lock()
			delete(s.pending, asset.Ref())
			s.mu.Unlock()
			continue
		}
		s.mu.Lock()
		s.forgotten[asset.Ref()] = 0
		s.mu.Unlock()
		kept, err := s.store.sessions(asset)
		if err != nil {
			return 0, err
		}
		sessions := kept.Clone()
		others := without(tracked, asset)
		due, err := s.due(described, found, sessions, others, now)
		if err != nil {
			return 0, err
		}
		today, err := daykind.SessionOf(now, found.windows[0].Timezone)
		if err != nil {
			return 0, err
		}
		made := map[string]*pyjson.Object{}
		for _, session := range due[:min(len(due), max(0, left))] {
			entry, err := s.entry(ctx, asset, session, found.windows, sessions, others, nil)
			if err != nil {
				return 0, err
			}
			if !whole(entry, found.minCoverage) {
				entry.Set("tried", today.String())
			}
			made[session.String()] = entry
			sessions.Set(session.String(), entry)
		}
		if len(made) > 0 {
			if err := s.store.change(asset, made); err != nil {
				return 0, err
			}
		}
		left -= len(made)
		s.mu.Lock()
		// Those forgotten meanwhile still wait, where Python no longer says so.
		s.pending[asset.Ref()] = len(due) - len(made) + s.forgotten[asset.Ref()]
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.said = ""
	return s.pendingAll(), nil
}

func (s *Service) pendingAll() int {
	sum := 0
	for _, n := range s.pending {
		sum += n
	}
	return sum
}

// Recompute forgets the sessions of an index, of a period or all of them, so that they are computed again.
func (s *Service) Recompute(ref string, first, last *pytime.Date) (*pyjson.Object, error) {
	config, err := s.configured()
	if err != nil {
		return nil, err
	}
	asset, err := assetOf(config, ref)
	if err != nil {
		return nil, err
	}
	sessions, err := s.store.sessions(asset)
	if err != nil {
		return nil, err
	}
	chosen := map[string]*pyjson.Object{}
	for day := range sessions.Keys() {
		if (first == nil || day >= first.String()) && (last == nil || day <= last.String()) {
			chosen[day] = nil
		}
	}
	if err := s.store.change(asset, chosen); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.pending[asset.Ref()] = len(chosen)
	s.forgotten[asset.Ref()] += len(chosen)
	s.mu.Unlock()
	s.Wake()
	return pyjson.Obj("asset", asset.Ref(), "sessions", len(chosen)), nil
}

// listed are the objects a key holds, whether the list was read from a file or made here.
func listed(o *pyjson.Object, key string) []*pyjson.Object {
	if made, is := o.Get(key).([]*pyjson.Object); is {
		return made
	}
	return o.Objects(key)
}
