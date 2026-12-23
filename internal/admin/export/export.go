// Package export writes each finished day of what WATA recorded and did as files beside the price history, for a research
// machine to pull and load into a database of its own: under research/days/<day>/, a gzip CSV per table as COPY writes
// the rows of that day, the backtest settings and the trade section of the configuration without addresses nor secrets,
// and a manifest written last. A day is written once it is over, while the market is closed. No table of credentials, no
// token and no body of a request is ever among them. Off until the operator switches it on.
package export

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/editor"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest/recorded"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	format       = 1
	folder       = "research"
	daysFolder   = "days"
	settingsFile = "settings.json"
	manifestFile = "manifest.json"

	defaultKeepDays = 30
	mostKeepDays    = 365
	tickEvery       = 15 * time.Minute
	// copyWithin is what a day of one table may take, through one connection: generous, but not without end.
	copyWithin = 15 * time.Minute
)

var dayName = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// Database copies the rows of a query as CSV with its header, false while its table is not made yet.
type Database interface {
	CopyCSV(ctx context.Context, w io.Writer, query string, within time.Duration) (present bool, err error)
}

// table is one written each day: its rows of the day by moment, or all of them when it has none.
type table struct {
	name    string
	moment  string // the SQL expression of the moment a row belongs to
	columns []string
	byDate  bool // the moment is a date, compared with the day itself
}

// requestKept are the columns of the requests to Saxo that are written: what was sent and answered stays on the server.
var requestKept = []string{
	"request_id", "requested_at", "answered_at", "recorded_by", "operation", "purpose", "position_id",
	"signal_uuid", "action", "reason", "instrument_uic", "asset_type", "instrument_name", "instrument_symbol",
	"instrument_currency", "buy_sell", "amount", "order_type", "price_seen", "outcome", "order_id",
	"http_status", "error_code", "error_message",
}

var tables = []table{
	{name: "price_instrument"},
	{name: "price_bar_10s", moment: "ts"},
	{name: "price_recorder_coverage", moment: "ts"},
	{name: "price_volume", moment: "ts"},
	{name: "capital_instrument"},
	{name: "capital_bar_10s", moment: "ts"},
	{name: "capital_coverage", moment: "ts"},
	{name: "signal_journal", moment: "COALESCE(received_timestamp, decided_at, signal_timestamp)"},
	{name: "ta_signal", moment: "COALESCE(raised_at, bar_closed_at)"},
	{name: "turbo_data_position", moment: "execution_time_open"},
	{name: "position_worst", moment: "updated_at"},
	{name: "turbo_data_order", moment: "order_time"},
	{name: "order_execution", moment: "sent_at"},
	{name: "order_request", moment: "requested_at", columns: requestKept},
	{name: "account_balance_history", moment: "date_day", byDate: true},
}

// query is that of a table's rows of a day. Its values are the server's own, written where COPY takes no argument.
func (t table) query(start, end time.Time, day pytime.Date) string {
	selected := "*"
	if len(t.columns) > 0 {
		selected = strings.Join(t.columns, ", ")
	}
	said := "SELECT " + selected + " FROM " + t.name
	switch {
	case t.moment == "":
		return said
	case t.byDate:
		return said + " WHERE " + t.moment + " = '" + day.String() + "'"
	}
	moment := func(at time.Time) string { return "'" + at.UTC().Format("2006-01-02 15:04:05+00") + "'" }
	return said + " WHERE " + t.moment + " >= " + moment(start) + " AND " + t.moment + " < " + moment(end)
}

// Export writes the days.
type Export struct {
	Prices     string // the folder of the price history
	ConfigPath string
	Version    string
	DB         Database
	Log        *slog.Logger
	Now        func() time.Time // the clock when nil

	mu        sync.Mutex
	exporting *pytime.Date
	lastError string
}

func (e *Export) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return pytime.Now()
}

func (e *Export) root() string     { return filepath.Join(e.Prices, folder) }
func (e *Export) daysRoot() string { return filepath.Join(e.root(), daysFolder) }

func (e *Export) under() (day *pytime.Date, lastError string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.exporting, e.lastError
}

func (e *Export) note(set func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	set()
}

// written are the days written whole, their manifest there, oldest first.
func (e *Export) written() []pytime.Date {
	entries, err := os.ReadDir(e.daysRoot())
	if err != nil {
		return nil
	}
	var days []pytime.Date
	for _, entry := range entries {
		if !dayName.MatchString(entry.Name()) {
			continue
		}
		day, err := pytime.ParseDate(entry.Name())
		if err != nil {
			continue
		}
		if found, err := os.Stat(filepath.Join(e.daysRoot(), entry.Name(), manifestFile)); err == nil && found.Mode().IsRegular() {
			days = append(days, day)
		}
	}
	slices.SortFunc(days, pytime.Date.Compare)
	return days
}

// switched is what the operator set: off and thirty days until then.
func (e *Export) switched() (enabled bool, keepDays int64) {
	saved, err := jsonfile.Object(filepath.Join(e.root(), settingsFile))
	if err != nil {
		saved = nil
	}
	keepDays = defaultKeepDays
	if days, is := pyjson.Whole(saved.Get("keep_days")); is && days >= 1 && days <= mostKeepDays {
		keepDays = days
	}
	return saved.Get("enabled") == true, keepDays
}

// Update sets the switch and the days kept, each when given, and says the status after.
func (e *Export) Update(enabled *bool, keepDays *int64) (*pyjson.Object, error) {
	on, days := e.switched()
	if enabled != nil {
		on = *enabled
	}
	if keepDays != nil {
		if *keepDays < 1 || *keepDays > mostKeepDays {
			return nil, refuse.Invalidf("The days kept are 1 to %d", mostKeepDays)
		}
		days = *keepDays
	}
	if err := os.MkdirAll(e.root(), 0o755); err != nil { //nolint:gosec // pulled by the research machine
		return nil, err
	}
	saved := pyjson.Obj("enabled", on, "keep_days", days)
	if err := jsonfile.Write(filepath.Join(e.root(), settingsFile), saved, pyjson.Style{Indent: 2}); err != nil {
		return nil, err
	}
	return e.Status(), nil
}

// clock is the trading timezone, on which days are counted, whatever the hours are written in.
func (e *Export) clock() (name string, zone *time.Location, err error) {
	config, err := jsonfile.Object(e.ConfigPath)
	if err != nil {
		return "", nil, err
	}
	name = tradingZone(config)
	zone, err = pytime.Zone(name)
	return name, zone, err
}

func tradingZone(config *pyjson.Object) string {
	general := config.In("trade").In("config").In("general")
	if !general.Has("timezone") {
		return "Europe/Paris"
	}
	return general.Text("timezone")
}

// marketOpen says whether WATA may be trading: its hours (market_hours, in their timezone) on a weekday. Unknown counts as
// open.
func (e *Export) marketOpen(now time.Time) bool {
	config, err := jsonfile.Object(e.ConfigPath)
	if err != nil {
		return true
	}
	rules, _ := config.In("trade").Get("rules").([]any)
	for _, one := range rules {
		rule, is := one.(*pyjson.Object)
		if !is || rule.Get("rule_type") != "market_hours" {
			continue
		}
		hours := rule.In("rule_config")
		name := tradingZone(config)
		if pyjson.Truthy(hours.Get("timezone")) {
			name = hours.Text("timezone")
		}
		zone, err := pytime.Zone(name)
		start, startRead := hour(hours.Get("trading_start_hour"))
		end, endRead := hour(hours.Get("trading_end_hour"))
		if err != nil || !startRead || !endRead {
			return true
		}
		local := now.In(zone)
		weekday := local.Weekday() != time.Saturday && local.Weekday() != time.Sunday
		return weekday && start <= int64(local.Hour()) && int64(local.Hour()) < end
	}
	return true
}

// hour reads a whole number as Python's int() does: a text that is one, and a number cut at its point.
func hour(value any) (int64, bool) {
	if text, is := value.(string); is {
		n, err := strconv.ParseInt(pytext.Strip(text), 10, 64)
		return n, err == nil
	}
	n, is := pyjson.Real(value)
	return int64(n), is
}

// due are the finished days of the last kept days not written yet, oldest first. Today is left to tomorrow.
func (e *Export) due(now time.Time) []pytime.Date {
	_, zone, err := e.clock()
	if err != nil {
		return nil
	}
	today := pytime.DateOf(now.In(zone))
	written := e.written()
	_, keepDays := e.switched()
	var days []pytime.Date
	for back := int(keepDays); back > 0; back-- {
		if day := today.Add(-back); !slices.Contains(written, day) {
			days = append(days, day)
		}
	}
	return days
}

// The states of the export.
const (
	off       = "off"
	waiting   = "waiting_for_close"
	upToDate  = "up_to_date"
	due       = "due"
	exporting = "exporting"
)

// Status is what the pages and Claude are told of the export.
func (e *Export) Status() *pyjson.Object {
	enabled, keepDays := e.switched()
	written := e.written()
	now := e.now()
	writing, lastError := e.under()
	state := due
	switch {
	case !enabled:
		state = off
	case writing != nil:
		state = exporting
	case len(e.due(now)) == 0:
		state = upToDate
	case e.marketOpen(now):
		state = waiting
	}
	var under, first, last, problem any
	if writing != nil {
		under = writing.String()
	}
	size := int64(0)
	if len(written) > 0 {
		first, last, size = written[0].String(), written[len(written)-1].String(), bytesUnder(e.daysRoot())
	}
	if lastError != "" {
		problem = lastError
	}
	return pyjson.Obj(
		"enabled", enabled, "keep_days", keepDays, "state", state, "exporting", under, "days", len(written),
		"first", first, "last", last, "bytes", size, "error", problem, "location", folder+"/"+daysFolder,
		"limits", pyjson.Obj("keep_days", mostKeepDays),
	)
}

func bytesUnder(path string) (total int64) {
	_ = filepath.WalkDir(path, func(at string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil //nolint:nilerr // what cannot be read is not counted
		}
		if found, err := os.Stat(at); err == nil && !found.IsDir() {
			total += found.Size()
		}
		return nil
	})
	return total
}

// counted writes through to a file, counting the lines.
type counted struct {
	to    io.Writer
	lines int
}

func (c *counted) Write(chunk []byte) (int, error) {
	c.lines += bytes.Count(chunk, []byte("\n"))
	return c.to.Write(chunk)
}

func digestOf(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = file.Close() }()
	digest := sha256.New()
	size, err := io.Copy(digest, file)
	return hex.EncodeToString(digest.Sum(nil)), size, err
}

// copyTable writes a table's rows of a day into path. It gives nil while the table is not made.
func (e *Export) copyTable(ctx context.Context, query, path string) (*pyjson.Object, error) {
	file, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	// Neither a name nor a time in the header: the same rows give the same bytes.
	packed, err := gzip.NewWriterLevel(file, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	into := &counted{to: packed}
	present, err := e.DB.CopyCSV(ctx, into, query, copyWithin)
	if err := errors.Join(err, packed.Close(), file.Close()); err != nil && !errors.Is(err, os.ErrClosed) {
		return nil, err
	}
	if !present {
		return nil, os.Remove(path)
	}
	digest, size, err := digestOf(path)
	if err != nil {
		return nil, err
	}
	// The header is a line; a value holding a line break makes the count an upper bound.
	return pyjson.Obj("present", true, "lines", max(0, into.lines-1), "bytes", size, "sha256", digest), nil
}

// without is a configuration without the value at a path of keys; the one given is left as it was.
func without(config *pyjson.Object, keys []string) *pyjson.Object {
	kept := config.Clone()
	if len(keys) == 1 {
		kept.Delete(keys[0])
	} else if inside, is := kept.Get(keys[0]).(*pyjson.Object); is {
		kept.Set(keys[0], without(inside, keys[1:]))
	}
	return kept
}

// snapshot is what a research machine needs of the configuration: no address of a service, no secret.
func snapshot(config *pyjson.Object) *pyjson.Object {
	trade := config.In("trade")
	section := pyjson.Obj("trade", pyjson.Obj("rules", trade.Get("rules"), "config", trade.Get("config")))
	for _, path := range editor.Protected() {
		section = without(section, strings.Split(path, "."))
	}
	live := settings.Live(config, nil)
	return pyjson.Obj(
		"config", editor.Masked(section),
		"backtest", live.Object(),
		"error", nil,
	)
}

// Write writes a day whole, replacing what was written of it before, and gives its manifest.
func (e *Export) Write(ctx context.Context, day pytime.Date) (_ *pyjson.Object, err error) {
	name, zone, err := e.clock()
	if err != nil {
		return nil, err
	}
	begins, ends := recorded.Bounds(day, zone)
	start, end := time.Unix(begins, 0), time.Unix(ends, 0)
	final := filepath.Join(e.daysRoot(), day.String())
	part := final + ".part"
	if err := os.RemoveAll(part); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(part, 0o755); err != nil { //nolint:gosec // pulled by the research machine
		return nil, err
	}
	e.note(func() { e.exporting = &day })
	defer func() {
		e.note(func() { e.exporting = nil })
		if err != nil {
			_ = os.RemoveAll(part)
		}
	}()
	said := &pyjson.Object{}
	for _, one := range tables {
		written, err := e.copyTable(ctx, one.query(start, end, day), filepath.Join(part, one.name+".csv.gz"))
		if err != nil {
			return nil, err
		}
		if written == nil {
			written = pyjson.Obj("present", false)
		}
		said.Set(one.name, written)
	}
	config, err := jsonfile.Object(e.ConfigPath)
	if err != nil {
		return nil, err
	}
	if err := jsonfile.Write(filepath.Join(part, settingsFile), snapshot(config), pyjson.Style{Indent: 2}); err != nil {
		return nil, err
	}
	digest, _, err := digestOf(filepath.Join(part, settingsFile))
	if err != nil {
		return nil, err
	}
	manifest := pyjson.Obj(
		"format", format, "day", day.String(), "timezone", name, "start", recorded.UTC(float64(begins)),
		"end", recorded.UTC(float64(ends)), "tables", said, "settings_sha256", digest,
		"exported_at", e.now().UTC().Format(pytime.Zulu), "version", e.Version,
	)
	// Last: a folder without its manifest is not a day.
	if err := jsonfile.Write(filepath.Join(part, manifestFile), manifest, pyjson.Style{Indent: 2}); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(final); err != nil {
		return nil, err
	}
	return manifest, os.Rename(part, final)
}

// prune removes the days older than those kept, and what an interrupted export left.
func (e *Export) prune(now time.Time) {
	_, zone, err := e.clock()
	if err != nil {
		return
	}
	_, keepDays := e.switched()
	oldest := pytime.DateOf(now.In(zone)).Add(-int(keepDays))
	for _, day := range e.written() {
		if day.Compare(oldest) < 0 {
			_ = os.RemoveAll(filepath.Join(e.daysRoot(), day.String()))
		}
	}
	entries, err := os.ReadDir(e.daysRoot())
	if err != nil {
		return
	}
	if writing, _ := e.under(); writing != nil {
		return
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".part") {
			_ = os.RemoveAll(filepath.Join(e.daysRoot(), entry.Name()))
		}
	}
}

// Once writes the days that are due while the market stays closed, and says what it found (a state of Status).
func (e *Export) Once(ctx context.Context) string {
	if enabled, _ := e.switched(); !enabled {
		return off
	}
	e.prune(e.now())
	days := e.due(e.now())
	for _, day := range days {
		if e.marketOpen(e.now()) {
			return waiting
		}
		manifest, err := e.Write(ctx, day)
		if ctx.Err() != nil {
			return due
		}
		if err != nil {
			e.note(func() { e.lastError = fmt.Sprintf("%s: %s", day, err) })
			e.Log.Warn(fmt.Sprintf("Could not write the research files of %s: %s", day, err))
			return due
		}
		e.note(func() { e.lastError = "" })
		rows := int64(0)
		for _, value := range manifest.In("tables").All() {
			written, _ := value.(*pyjson.Object)
			n, _ := pyjson.Whole(written.Get("lines"))
			rows += n
		}
		e.Log.Info(fmt.Sprintf("Research files of %s written (%d rows)", day, rows))
	}
	return upToDate
}

// Keep looks every quarter of an hour whether a day is due, until ctx ends.
func (e *Export) Keep(ctx context.Context) {
	for {
		e.Once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(tickEvery):
		}
	}
}
