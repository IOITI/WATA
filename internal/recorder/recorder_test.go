package recorder

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/saxo/stream"
)

// moment is something that happened, in milliseconds since the recorder's start.
type moment struct {
	at   int64
	what string
}

func (m *moment) UnmarshalJSON(written []byte) error {
	return json.Unmarshal(written, &[]any{&m.at, &m.what})
}
func (m moment) String() string { return fmt.Sprintf("%d ms: %s", m.at, m.what) }

// diary keeps what happens, and when.
type diary struct {
	began time.Time
	mu    sync.Mutex
	held  []moment
}

func (d *diary) now() int64 { return time.Since(d.began).Milliseconds() }

func (d *diary) note(what string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.held = append(d.held, moment{d.now(), what})
}

// line is a handler that writes what is said to a log in a diary, for one logger.
type line struct {
	*diary
	name string
}

func (l line) Enabled(context.Context, slog.Level) bool { return true }
func (l line) WithGroup(string) slog.Handler            { return l }
func (l line) WithAttrs(attributes []slog.Attr) slog.Handler {
	return line{l.diary, attributes[0].Value.String()}
}

func (l line) Handle(_ context.Context, r slog.Record) error {
	level := r.Level.String()
	if r.Level == slog.LevelWarn {
		level = "WARNING"
	}
	l.note(level + " " + l.name + " " + r.Message)
	return nil
}

// configured is a configuration with these values, by their paths.
func configured(t *testing.T, settings *pyjson.Object) *config.Config {
	t.Helper()
	c, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	for path, value := range settings.All() {
		c.Lay(path, value)
	}
	return c
}

// life is a recorder's, as Python lived it.
type life struct {
	Plot        string   `json:"plot"`
	Began       string   `json:"began"`
	Lasts       int64    `json:"lasts"`
	Settings    string   `json:"settings"`
	Pool        []wanted `json:"pool"`
	Underlyings []int    `json:"underlyings"`
	Before      []int    `json:"before"`
	Finds       []struct {
		failure

		Takes int64 `json:"takes"`
		Found []int `json:"found"`
	} `json:"finds"`
	Follows []struct {
		failure

		Takes int64 `json:"takes"`
		Tells bool  `json:"tells"`
	} `json:"follows"`
	Windows []struct {
		From  int64    `json:"from"`
		Until int64    `json:"until"`
		Of    []string `json:"of"`
		How   string   `json:"how"`
	} `json:"windows"`
	Short  [][2]int64 `json:"short"`
	Shapes []string   `json:"shapes"`
	Trains []struct {
		From  int64  `json:"from"`
		Until int64  `json:"until"`
		Step  int64  `json:"step"`
		Type  string `json:"type"`
		UICs  []*int `json:"uics"`
		First int    `json:"first"`
	} `json:"trains"`
	Writes    int64            `json:"writes"`
	Dropped   []string         `json:"dropped"`
	Diary     []moment         `json:"diary"`
	Written   []any            `json:"written"`
	Describes int              `json:"describes"`
	Described map[string]int64 `json:"described"`
}

// around is what a recorder talks to, by the script of its life.
type around struct {
	*diary

	t       *testing.T
	life    *life
	r       *recorder
	finds   int
	follows int
	wanted  []stream.Subscription
	// Written by the loop that looks for the turbos and by the one that writes.
	written   []string
	describes int
	described map[string]int64
}

func wait(ctx context.Context, ms int64) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Duration(ms) * time.Millisecond):
		return ctx.Err()
	}
}

// asked is the time something asked takes, and how it fails.
func (a *around) asked(ctx context.Context, what string, takes int64) error {
	how := ""
	for _, one := range a.life.Windows {
		if now := a.now(); how == "" && one.From <= now && now < one.Until && slices.Contains(one.Of, what) {
			how = one.How
		}
	}
	switch how {
	case "hangs":
		takes = 3_600_000
	case "slow":
		takes = 3010
	}
	if err := wait(ctx, takes); err != nil {
		return err
	}
	switch how {
	case "disk":
		return syscall.EIO
	case "denied":
		return syscall.EACCES
	}
	return nil
}

func (a *around) write(what string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.written = append(a.written, fmt.Sprintf("%d %s", a.now(), what))
}

// numberOf is the number the database gives an instrument.
func numberOf(i instrument) int64 {
	types := []string{"WarrantOpenEndKnockOut", "MiniFuture", "CfdOnIndex", "StockIndex"}
	return i.UIC%1000*10 + int64(slices.Index(types, i.AssetType))
}

func (a *around) InstrumentsRecordedSince(ctx context.Context, since time.Time) (before []instrument, err error) {
	a.note("reads since " + pytime.ISO(since.UTC()))
	for _, at := range a.life.Before {
		one := a.life.Pool[at].instrument()
		one.ID = numberOf(one)
		before = append(before, one)
	}
	return before, a.asked(ctx, "reads", 0)
}

func (a *around) MakeRecorderMonths(ctx context.Context, today pytime.Date) error {
	a.note("months " + today.String())
	return a.asked(ctx, "months", 0)
}

func (a *around) KeepRecorderInstrument(ctx context.Context, i instrument, seenAt time.Time) (int64, error) {
	a.mu.Lock()
	a.describes++
	a.mu.Unlock()
	if err := a.asked(ctx, "describes", 0); err != nil {
		return 0, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.described[fmt.Sprintf("%d %s", i.UIC, i.AssetType)] = seenAt.Sub(a.began).Milliseconds()
	return numberOf(i), nil
}

func (a *around) DropRecorderMonths(ctx context.Context, today pytime.Date, keep int) ([]string, error) {
	a.note(fmt.Sprintf("drops %s %d", today, keep))
	return a.life.Dropped, a.asked(ctx, "drops", 0)
}

func (a *around) WriteRecorderBucket(ctx context.Context, bucket bars.Bucket[int64]) error {
	if len(bucket.Bars) > 0 {
		var rows []string
		for _, bar := range bucket.Bars {
			row := fmt.Sprintf("%d:", bar.Key)
			for _, side := range []bars.OHLC{bar.Bid, bar.Ask} {
				for _, price := range []float64{side.Open, side.High, side.Low, side.Close} {
					if bars.IsMissing(price) {
						row += " -"
					} else {
						row += " " + pynum.Repr(price)
					}
				}
			}
			rows = append(rows, fmt.Sprintf("%s %d %d", row, bar.Updates, bar.DelayedMinutes))
		}
		a.write(fmt.Sprintf("bars %d %s", bucket.Start, strings.Join(rows, ", ")))
		if err := a.asked(ctx, "bars", a.life.Writes); err != nil {
			return err
		}
	}
	ok := 0
	if bucket.FeedOK {
		ok = 1
	}
	a.write(fmt.Sprintf("covers %d %d %d %d", bucket.Start, ok, bucket.Instruments, len(bucket.Bars)))
	return a.asked(ctx, "coverage", 0)
}

func (a *around) KeepVolumes(ctx context.Context, volumes []postgres.DayVolume) error {
	var rows []string
	for _, one := range volumes {
		rows = append(rows, fmt.Sprintf("%d: %d %s", one.Instrument, one.At, pynum.Repr(one.Total)))
	}
	a.write("volumes " + strings.Join(rows, ", "))
	return a.asked(ctx, "volumes", 0)
}

func (a *around) find(ctx context.Context) (found []instrument, err error) {
	told := a.life.Finds[min(a.finds, len(a.life.Finds)-1)]
	a.finds++
	a.note("finds")
	if err := wait(ctx, told.Takes); err != nil {
		return nil, err
	}
	for _, at := range told.Found {
		found = append(found, a.life.Pool[at].instrument())
	}
	return found, told.orNil()
}

func (a *around) Subscriptions() (active, wanted int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	active, wanted = len(a.wanted), len(a.wanted)
	for _, one := range a.life.Short {
		if now := a.now(); one[0] <= now && now < one[1] {
			return max(active-1, 0), wanted
		}
	}
	return active, wanted
}

func (a *around) Follow(ctx context.Context, wanted []stream.Subscription) error {
	a.mu.Lock()
	a.wanted = wanted
	told := a.life.Follows[min(a.follows, len(a.life.Follows)-1)]
	a.follows++
	a.mu.Unlock()
	all := []any{}
	for _, one := range wanted {
		all = append(all, []any{one.Reference, one.AssetType, one.UICs, one.FieldGroups})
	}
	a.note("follows " + jsonOf(all))
	if err := wait(ctx, told.Takes); err != nil {
		return err
	}
	if told.Tells {
		for _, one := range wanted {
			var rows []*pyjson.Object
			for _, uic := range one.UICs {
				rows = append(rows, a.quote(&uic, uic))
			}
			_ = a.r.take(ctx, stream.Prices{Of: one, ContextID: "ctx-1", Rows: rows})
		}
	}
	return told.orNil()
}

// quote is what is told of an instrument: one of the shapes of this life.
func (a *around) quote(uic *int, shape int) *pyjson.Object {
	row := objectOf(a.t, a.life.Shapes[shape%len(a.life.Shapes)])
	row.Set("Uic", nil)
	if uic != nil {
		row.Set("Uic", int64(*uic))
	}
	return row
}

func (a *around) tell(ctx context.Context, text string) error {
	a.note("tells " + text)
	return a.asked(ctx, "tells", 0)
}

// comesTo is what is written, each forty lines of it by what they come to.
func comesTo(written []string) string {
	sums := []string{fmt.Sprint(len(written))}
	for some := range slices.Chunk(written, 40) {
		sum := sha256.Sum256([]byte(strings.Join(some, "\n")))
		sums = append(sums, hex.EncodeToString(sum[:])[:16])
	}
	return strings.Join(sums, " ")
}

func (l *life) relive(t *testing.T) error {
	begins, err := time.Parse(time.RFC3339, l.Began)
	if err != nil {
		return err
	}
	time.Sleep(time.Until(begins))
	settings, err := history.RecorderFrom(configured(t, objectOf(t, l.Settings)))
	if err != nil {
		return err
	}
	a := &around{diary: &diary{began: time.Now()}, t: t, life: l, described: map[string]int64{}}
	var underlyings []instrument
	for _, at := range l.Underlyings {
		underlyings = append(underlyings, l.Pool[at].instrument())
	}
	a.r = newRecorder(settings, underlyings, slog.New(line{a.diary, "root"}))
	a.r.tables, a.r.prices, a.r.find, a.r.tell = a, a, a.find, a.tell

	ctx, stop := context.WithTimeout(t.Context(), time.Duration(l.Lasts)*time.Millisecond)
	defer stop()
	var quotes sync.WaitGroup
	for _, train := range l.Trains {
		quotes.Go(func() {
			for turn, at := 0, train.From; at < train.Until; turn, at = turn+1, at+train.Step {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Until(a.began) + time.Duration(at)*time.Millisecond + 500*time.Microsecond):
				}
				var rows []*pyjson.Object
				for place, uic := range train.UICs {
					rows = append(rows, a.quote(uic, train.First+turn+place))
				}
				_ = a.r.take(ctx, stream.Prices{Of: stream.Subscription{Reference: "pr", AssetType: train.Type}, ContextID: "ctx-1", Rows: rows})
			}
		})
	}
	a.r.run(ctx)
	a.note("stopped")
	quotes.Wait()

	for i, one := range a.held {
		if i >= len(l.Diary) || one != l.Diary[i] {
			want := "nothing more"
			if i < len(l.Diary) {
				want = l.Diary[i].String()
			}
			return reference.Different(fmt.Sprintf("%s, line %d of its diary", l.Plot, i), one.String(), want)
		}
	}
	if len(a.held) < len(l.Diary) {
		return reference.Different(l.Plot+", after its diary", "nothing more", l.Diary[len(a.held)].String())
	}
	return errors.Join(
		same(l.Plot+", written", comesTo(a.written), strings.Trim(fmt.Sprint(l.Written), "[]")),
		same(l.Plot+", described", fmt.Sprint(a.describes, a.described), fmt.Sprint(l.Describes, l.Described)),
	)
}

func TestARecorderLivesAsPythons(t *testing.T) {
	reference.Each(t, "lives", func(l life) (err error) {
		synctest.Test(t, func(t *testing.T) { err = l.relive(t) })
		return err
	}, reference.Renamed{Was: "python -m src.price_recorder.probe", Is: "wataprices probe"})
}

// A total that could not be written waits, unless a newer one came meanwhile; an instrument that left and is found again
// has a new total, even the same.
func TestTheTotalsKeptForLater(t *testing.T) {
	a, b := key{uic: 1}, key{uic: 2}
	var v volumes
	all := func(key) bool { return true }
	at := time.Unix(100, 0)
	v.note(a, 100, at)
	v.note(b, 5, at)
	taken := v.take(all)
	v.note(a, 140, at)
	v.giveBack(taken)
	if got := v.take(all); got[a].total != 140 || got[b].total != 5 || len(got) != 2 {
		t.Errorf("waiting: %v", got)
	}
	v.retain(func(of key) bool { return of == b })
	v.note(a, 140, at)
	v.note(b, 5, at)
	if got := v.take(all); got[a].total != 140 || len(got) != 1 {
		t.Errorf("found again: %v", got)
	}
}

// The turbos are not quoted overnight: at the open, the silence is counted from there and not from the evening before.
func TestTheMorningIsNotCountedFromTheEveningBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		settings, err := history.RecorderFrom(configured(t, objectOf(t, `{"trade.config.price_recorder": {"enabled": true, "alert_after_seconds": 300},
			"trade.config.general.timezone": "Europe/Paris",
			"trade.rules": [{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 8, "trading_end_hour": 22}}]}`)))
		if err != nil {
			t.Fatal(err)
		}
		var told []string
		r := newRecorder(settings, nil, slog.New(slog.DiscardHandler))
		r.tell = func(_ context.Context, text string) error { told = append(told, text); return nil }
		heard := func(clock string, want int) {
			t.Helper()
			at, err := time.Parse(time.RFC3339, clock)
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Until(at))
			r.beHeard(t.Context())
			if len(told) != want {
				t.Errorf("at %s: told %v, want %d message(s)", clock, told, want)
			}
		}
		heard("2026-10-12T21:59:00+02:00", 0)
		heard("2026-10-13T03:00:00+02:00", 0)
		heard("2026-10-13T08:00:00+02:00", 0)
		heard("2026-10-13T08:04:50+02:00", 0)
		heard("2026-10-13T08:05:00+02:00", 1)
	})
}
