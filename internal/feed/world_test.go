package feed

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// script is what happens around the feed. Its moments are in seconds from the feed's start, itself so many after the start of
// a test's clock.
type script struct {
	How           string
	Starts, Lasts reference.Float
	Environment   string
	Instruments   [][2]string
	Minutes       bool
	DayFiles      bool `json:"day_files"`
	QuoteFiles    bool `json:"quote_files"`
	Months        int
	DaysKept      int `json:"days_kept"`
	QuoteDaysKept int `json:"quote_days_kept"`
	AlertAfter    int `json:"alert_after"`
	Dropped       []string
	Quotes        []string
	Stream        []struct {
		From        reference.Float
		Since       *reference.Float
		Connections int
		LastBreak   *string `json:"last_break"`
		Answers     map[string]string
	}
	Refused []struct {
		From, Until reference.Float
		Code        string
	}
	Descriptions map[string]struct {
		Name, Type, Currency, Zone *string
		Decimals                   *int
	}
	Statuses  map[string][]string
	Faults    []failure
	FirstBars []*int64 `json:"first_bars"`
	Before    []act
	Acts      []act
	Looks     []reference.Float
}

// failure is something that goes wrong for a while.
type failure struct {
	Whom               string
	From, Until, Takes reference.Float
	Kind, Text         string
}

// act is something done to the files.
type act struct {
	At                  reference.Float
	What, Path, Content string
}

// how long each thing takes when nothing is wrong with it.
var takes = map[string]time.Duration{
	"partitions": 3110, "drops": 3730, "instrument": 6170, "bars": 1310, "minutes": 7330, "state": 2390, "first bar": 4310,
	"day": 5930, "market": 53170, "markets": 47330, "prices": 61730, "sends": 710, "tells": 11170,
}

// noted is a line that something of the world wrote.
type noted struct {
	at   time.Duration
	what string
}

// world is all that the feed talks to, as a script says it is.
type world struct {
	script
	folder string
	begun  time.Time // when the feed did
	base   time.Time // the start of the test's clock

	mu    sync.Mutex
	notes map[string][]noted
	lock  *os.File
}

func newWorld(s script, folder string) *world {
	return &world{script: s, folder: folder, begun: time.Now(), base: time.Unix(946_684_800, 0), notes: map[string][]noted{}}
}

// now is since the feed began, to the hundredth of a millisecond.
func (w *world) now() time.Duration { return time.Since(w.begun).Round(10 * time.Microsecond) }

func in(from, until reference.Float, now time.Duration) bool {
	return float64(from) <= now.Seconds() && now.Seconds() < float64(until)
}

// at does something at a moment of the script.
func (w *world) at(moment reference.Float, do func()) {
	wakes := w.base.Add(time.Duration(pynum.RoundInt((float64(w.Starts) + float64(moment)) * 1e9)))
	time.AfterFunc(time.Until(wakes), do)
}

func (w *world) note(whom string, what ...any) {
	text := strings.ReplaceAll(string(pyjson.MustMarshal(what, pyjson.Style{})), w.folder, "PRICES")
	w.mu.Lock()
	defer w.mu.Unlock()
	w.notes[whom] = append(w.notes[whom], noted{w.now(), text})
}

func (w *world) asked(ctx context.Context, whom, what string, said ...any) error {
	w.note(whom, append([]any{what}, said...)...)
	now := w.now()
	wrong := failure{}
	if i := slices.IndexFunc(w.Faults, func(f failure) bool { return f.Whom == whom && in(f.From, f.Until, now) }); i >= 0 {
		wrong = w.Faults[i]
	}
	if pause.For(ctx, takes[what]*time.Microsecond+time.Duration(float64(wrong.Takes)*1e9)) != nil {
		return ctx.Err()
	}
	return wrong.error()
}

func (f failure) error() error {
	switch f.Kind {
	case "disk":
		return &fs.PathError{Op: "write", Path: "somewhere", Err: syscall.EIO}
	case "denied", "away":
		return syscall.EACCES
	case "time":
		return context.DeadlineExceeded
	case "other":
		return errors.New(f.Text)
	case "capital":
		return capitalSays{f.Text, []error{&capital.Error{Code: "None"}}}
	case "refused":
		return capitalSays{f.Text, []error{&capital.Error{Code: "error.x"}, capital.ErrLoginRefused}}
	case "slow":
		return capitalSays{f.Text, []error{&capital.Error{Code: "None"}, capital.ErrSlowDown}}
	case "slow, said":
		return capitalSays{f.Text, []error{&capital.Error{Code: "error.too-many.requests"}, capital.ErrSlowDown}}
	}
	return nil
}

// capitalSays is an error of Capital.com's client with words of one's own.
type capitalSays struct {
	text string
	is   []error
}

func (c capitalSays) Error() string   { return c.text }
func (c capitalSays) Unwrap() []error { return c.is }

// sinceTheBase is a moment as the notes have it.
func (w *world) sinceTheBase(at time.Time) string {
	return pynum.Fixed(at.Sub(w.base).Round(10*time.Microsecond).Seconds(), 5)
}

// The database.

func (w *world) MakeCapitalMonths(ctx context.Context, today pytime.Date) error {
	return w.asked(ctx, "store", "partitions", today.String())
}

func (w *world) DropCapitalMonths(ctx context.Context, today pytime.Date, keep int) ([]string, error) {
	return w.Dropped, w.asked(ctx, "store", "drops", today.String(), keep)
}

func (w *world) KeepCapitalInstrument(ctx context.Context, i postgres.CapitalInstrument, seenAt time.Time) (int64, error) {
	hours := any(nil)
	if i.OpeningHours != nil {
		hours = i.OpeningHours
	}
	err := w.asked(ctx, "store", "instrument", i.Epic, i.Label, orNone(i.Name), orNone(i.Type), orNone(i.Currency), pyjson.OrNull(i.Decimals), hours, w.sinceTheBase(seenAt))
	return int64(1 + slices.IndexFunc(w.Instruments, func(one [2]string) bool { return one[0] == i.Epic })), err
}

func prices4(p bars.OHLC) []any {
	return []any{orMissing(p.Open), orMissing(p.High), orMissing(p.Low), orMissing(p.Close)}
}

func orMissing(price float64) any {
	if bars.IsMissing(price) {
		return nil
	}
	return price
}

func (w *world) WriteCapitalBucket(ctx context.Context, bucket bars.Bucket[int64]) error {
	rows := []any{}
	for _, bar := range bucket.Bars {
		rows = append(rows, slices.Concat([]any{bar.Key}, prices4(bar.Bid), prices4(bar.Ask), []any{bar.Updates, bar.DelayedMinutes}))
	}
	return w.asked(ctx, "store", "bars", bucket.Start-w.base.Unix(), bucket.FeedOK, bucket.Instruments, rows)
}

func (w *world) KeepCapitalMinutes(ctx context.Context, minutes []postgres.CapitalMinute) error {
	rows := []any{}
	for _, one := range minutes {
		rows = append(rows, slices.Concat([]any{one.Instrument, one.Start - w.base.Unix()}, prices4(one.Bid), prices4(one.Ask), []any{orMissing(one.Volume)}))
	}
	return w.asked(ctx, "store", "minutes", rows)
}

func (w *world) WriteFeedState(ctx context.Context, s postgres.FeedState) error {
	return w.asked(ctx, "store", "state", s.State, s.Detail, s.Version, s.Environment, w.sinceTheBase(s.UpdatedAt), w.sinceTheBase(s.StartedAt), s.Figures)
}

func (w *world) FirstCapitalBar(ctx context.Context, instrument int64) (at time.Time, there bool, err error) {
	err = w.asked(ctx, "store", "first bar", instrument)
	if first := w.FirstBars[instrument-1]; first != nil {
		at, there = w.base.Add(time.Duration(*first)*time.Second), true
	}
	return at, there, err
}

func (w *world) CapitalBars(ctx context.Context, instrument int64, from, until time.Time) (rows bars.Rows, err error) {
	begins, ends := from.Unix()-w.base.Unix(), until.Unix()-w.base.Unix()
	err = w.asked(ctx, "store", "day", instrument, begins, ends)
	for number := range (from.Unix()/86_400*7 + instrument) % 4 * 3 {
		bid := float64(100*instrument) + float64(float64(number)*0.25)
		ask := bid + 0.7
		if number%5 == 4 {
			ask = bars.Missing()
		}
		third := float64(0.1 * float64(number%3))
		rows.Add(from.Unix()+number*70, bars.OHLC{Open: bid, High: bid + 0.5, Low: bid - 0.25, Close: bid + third}, bars.OHLC{Open: ask, High: ask, Low: ask, Close: ask}, number%6)
	}
	return rows, err
}

// Capital.com.

func (w *world) Refusal() string {
	now := w.now()
	for _, refused := range w.Refused {
		if in(refused.From, refused.Until, now) {
			return refused.Code
		}
	}
	return ""
}

func (w *world) status(epic string) *string {
	now, is := w.now().Seconds(), ""
	for _, change := range w.Statuses[epic] {
		from, status, _ := strings.Cut(change, " ")
		if begins, _ := strconv.ParseFloat(from, 64); begins <= now {
			is = status
		}
	}
	if is == "-" {
		return nil
	}
	return &is
}

func aWeek(zone *string) *pyjson.Object {
	if zone == nil {
		return nil
	}
	week := pyjson.Obj()
	for _, day := range []string{"mon", "tue", "wed", "thu"} {
		week.Set(day, []any{"00:00 - 21:59", "23:05 - 00:00"})
	}
	return week.Set("fri", []any{"00:00 - 21:59"}).Set("sat", []any{}).Set("sun", []any{"23:05 - 00:00"}).Set("zone", *zone)
}

func (w *world) Market(ctx context.Context, epic string) (capital.Market, error) {
	err := w.asked(ctx, "rest", "market", epic)
	said := w.Descriptions[epic]
	return capital.Market{Epic: epic, Status: w.status(epic), Name: said.Name, Type: said.Type, Currency: said.Currency, Decimals: said.Decimals, OpeningHours: aWeek(said.Zone)}, err
}

func (w *world) Markets(ctx context.Context, epics []string) (map[string]capital.Market, error) {
	err := w.asked(ctx, "rest", "markets", epics)
	markets := map[string]capital.Market{}
	for _, epic := range epics {
		if status := w.status(epic); status != nil {
			markets[epic] = capital.Market{Epic: epic, Status: status}
		}
	}
	return markets, err
}

func (w *world) Minutes(ctx context.Context, epic string, from, to time.Time, most int) (candles []capital.Candle, err error) {
	err = w.asked(ctx, "rest", "prices", epic, pytime.ISO(from), pytime.ISO(to), most)
	for number := from.Unix() / 60; number <= time.Now().Unix()/60; number++ { // the one in progress with the others
		bid := 20000 + float64(number*7%13)/4
		one := capital.Candle{At: time.Unix(number*60, 0), Bid: bars.OHLC{Open: bid, High: bid + 1.25, Low: bid - 0.5, Close: bid + 0.25}, Ask: bars.OHLC{Open: bid + 0.75, High: bid + 2, Low: bid + 0.25, Close: bid + 1}}
		if number%11 == 0 {
			one.Ask.High = bars.Missing()
		}
		if one.Volume = float64(number % 17 * 10); number%5 == 0 {
			one.Volume = bars.Missing()
		}
		candles = append(candles, one)
	}
	return candles, err
}

// Its stream.

func (w *world) stream() capital.Status {
	now, is := w.now().Seconds(), capital.Status{}
	for _, change := range w.Stream {
		if float64(change.From) > now {
			break
		}
		is = capital.Status{Connections: change.Connections, Answers: change.Answers}
		if change.Since != nil {
			is.Since = w.begun.Add(time.Duration(float64(*change.Since) * 1e9))
		}
		if change.LastBreak != nil {
			is.LastBreak = *change.LastBreak
		}
	}
	return is
}

// RabbitMQ and Telegram.

func (w *world) Send(ctx context.Context, key string, message []byte, _ time.Duration) error {
	return w.asked(ctx, "live", "sends", key, string(message))
}

func (w *world) tells(ctx context.Context, text string) error {
	return w.asked(ctx, "telegram", "tells", text)
}

// The log.

type notedLog struct {
	*world
	name string
}

func (l notedLog) Enabled(context.Context, slog.Level) bool { return true }
func (l notedLog) WithAttrs(attributes []slog.Attr) slog.Handler {
	return notedLog{l.world, attributes[0].Value.String()}
}
func (l notedLog) WithGroup(string) slog.Handler { return l }
func (l notedLog) Handle(_ context.Context, record slog.Record) error {
	level := strings.Replace(record.Level.String(), "WARN", "WARNING", 1)
	l.note("log", level, l.name, record.Message)
	return nil
}

// The disk.

func (w *world) does(a act) error {
	path := filepath.Join(w.folder, a.Path)
	switch a.What {
	case "a file":
		content, err := base64.StdEncoding.DecodeString(a.Content)
		return cmp.Or(err, os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, content, 0o644))
	case "a folder":
		return os.MkdirAll(path, 0o755)
	case "nothing":
		return os.Remove(path)
	case "unlocked":
		return w.lock.Close()
	}
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err == nil {
		w.lock, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	}
	return cmp.Or(err, syscall.Flock(int(w.lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
}

// files are those under the folder, each by what it holds.
func (w *world) files() (found []any, err error) {
	err = filepath.WalkDir(w.folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == w.folder {
			return err
		}
		name, err := filepath.Rel(w.folder, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if inside, err := os.ReadDir(path); err != nil || len(inside) > 0 {
				return err
			}
			found = append(found, []any{name, "folder", 0, []any{}, ""})
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		kind, some := "as it is", []any{}
		if strings.Contains(name, ".csv.gz") {
			if held, whole := unzipped(content); whole {
				kind, content = "unzipped", held
			}
		}
		lines := bytes.Split(content, []byte("\n"))
		if kind == "unzipped" {
			for _, line := range slices.Concat(lines[:min(2, len(lines))], lines[max(0, len(lines)-2):len(lines)-1]) {
				some = append(some, string(line))
			}
		}
		found = append(found, []any{name, kind, len(lines), some, digest(content)})
		return nil
	})
	return found, err
}

// unzipped is what the members of a gzip file hold, when nothing else than whole ones is there.
func unzipped(content []byte) (held []byte, whole bool) {
	if len(content) == 0 {
		return nil, true
	}
	members, err := gzip.NewReader(bytes.NewReader(content))
	if err != nil {
		return nil, false
	}
	held, err = io.ReadAll(members)
	return held, err == nil
}

func digest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])[:16]
}

// loginWas is where the Python sent to for a login that is refused. What is kept of its answers is shortened to digests: the
// words of today are put back to these before they are compared.
const loginWas = "CAPITAL_API_KEY, CAPITAL_IDENTIFIER and CAPITAL_PASSWORD in .env"

// told are the notes of someone in the order of their moments, as they are kept.
func (w *world) told(whom, how string) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	notes := slices.Clone(w.notes[whom])
	for i := range notes {
		notes[i].what = strings.ReplaceAll(notes[i].what, loginIs, loginWas)
	}
	slices.SortStableFunc(notes, func(a, b noted) int { return cmp.Or(cmp.Compare(a.at, b.at), strings.Compare(a.what, b.what)) })
	lines := make([]string, len(notes))
	for i, one := range notes {
		if lines[i] = pynum.Fixed(one.at.Seconds(), 5) + " " + one.what; how == "briefly" {
			first, _, _ := strings.Cut(strings.TrimPrefix(one.what, `["`), `"`)
			lines[i] = fmt.Sprintf("%s %s %s", pynum.Fixed(one.at.Seconds(), 5), first, digest([]byte(one.what)))
		}
	}
	if how != "by fifties" {
		return lines
	}
	var fifties []string
	for i := 0; i < len(lines); i += 50 {
		these := strings.Join(lines[i:min(i+50, len(lines))], "\n")
		fifties = append(fifties, pynum.Fixed(notes[i].at.Seconds(), 5)+" "+digest([]byte(these)))
	}
	return fifties
}
