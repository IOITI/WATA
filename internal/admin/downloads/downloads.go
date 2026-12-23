// Package downloads is the Dukascopy history the Data pages offer: which days of an instrument are there, their download,
// and keeping the newest days fetched without anyone asking.
//
// A download is the downloader run as a child process: one at a time whatever the instrument, which is also all
// Dukascopy's server tolerates, at the lowest priority. What it remembers is kept as files beside the prices, under
// dukascopy/_fetch: the download in progress and its output, the switch (keep.json) and what the keeper learnt
// (keeper.json: when it may ask again, and the days the server has no more of, never asked for again).
package downloads

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/providers"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/history/fetch"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The states of a download.
const (
	idle        = "idle"
	running     = "running"
	done        = "done"
	failed      = "failed"
	interrupted = "interrupted"
	incomplete  = "incomplete" // ended with days still missing: the usual end of one
	stopped     = "stopped"
)

const (
	coverageMostDays = 366
	fetchMostDays    = 92
	fetchTimeout     = 6 * time.Hour
	outputTailLines  = 40

	keepDefaultDays = 120
	keepMostDays    = 730
	// Days asked for in one download: the newest that are missing.
	keepChunkDays = 5
	keepTick      = 60 * time.Second
	// Between two downloads that went well: nothing here is in a hurry. After the operator stopped one, longer: it is not
	// started again behind their back for a while. After the server stopped answering, longer still, and twice as long
	// each time it does again.
	keepPause      = 300
	keepAfterStop  = 3600
	keepBackoff    = 1800
	keepBackoffMax = 12 * 3600
	// A day older than this for which the server has nothing is not asked for again.
	giveUpAfterDays = 3
	// The days kept on the disk: 0 for every day; never fewer than the days kept up to date.
	retainMostDays = 3650
	retainEvery    = 3600 // seconds
)

// What the keeper remembers, copied once from where the former backtester kept it.
var remembered = []string{"keep.json", "keeper.json"}

// Running is a download under way.
type Running interface {
	Ended() <-chan struct{}
	Exit() process.Exit
	Terminate()
	Kill()
}

// Launch starts the downloader with its arguments, its output added to a file.
type Launch func(arguments []string, output string) (Running, error)

// Program is a Launch of a command, run from a folder: WATA's downloader, or the Python one while both live side by side
// (python -u -m src.price_history.dukascopy).
func Program(folder string, command ...string) Launch {
	return func(arguments []string, output string) (Running, error) {
		child, err := process.Start(append(slices.Clone(command), arguments...), folder, output)
		if err != nil {
			return nil, err
		}
		return child, nil
	}
}

// Downloads are the Dukascopy history of a folder of prices.
type Downloads struct {
	History *providers.History
	Launch  Launch
	Publish func(kind string, data *pyjson.Object)
	Log     *slog.Logger
	// Config is the configuration as it is on the disk now: it may have been edited since the admin started.
	Config func() (*pyjson.Object, error)
	Now    func() time.Time // the clock, pytime.Now without one

	mu       sync.Mutex
	task     chan struct{} // closed once the download under way has been written down; nil before the first
	child    Running
	asked    bool // the operator asked the download under way to stop
	closed   bool
	retained float64
}

func (d *Downloads) seconds() float64 {
	now := pytime.Now
	if d.Now != nil {
		now = d.Now
	}
	return float64(now().UnixMicro()) / 1e6
}

func today(now float64) pytime.Date {
	return pytime.DateOf(time.UnixMicro(int64(now * 1e6)).UTC())
}

func utc(moment float64) string {
	return time.UnixMicro(int64(math.RoundToEven(moment * 1e6))).UTC().Format(pytime.Zulu)
}

func (d *Downloads) file(name string) string {
	return filepath.Join(d.History.Root(), providers.Dukascopy, "_fetch", name)
}

func (d *Downloads) folder() string {
	return filepath.Join(d.History.Root(), providers.Dukascopy, "_fetch")
}

// Adopt takes over, once, the switch and the days settled by the former backtester: what it learnt of the server holds.
func (d *Downloads) Adopt(legacy string) {
	if legacy == "" {
		return
	}
	for _, name := range remembered {
		from, to := filepath.Join(legacy, name), d.file(name)
		if _, err := os.Stat(to); err == nil {
			continue
		}
		if about, err := os.Stat(from); err != nil || !about.Mode().IsRegular() {
			continue
		}
		content, err := os.ReadFile(from) //nolint:gosec // a file of the console's own
		if err == nil {
			if err = os.MkdirAll(filepath.Dir(to), 0o777); err == nil { //nolint:gosec // as Python makes them
				err = os.WriteFile(to, content, 0o644) //nolint:gosec // read by the services beside
			}
		}
		if err != nil {
			d.Log.Warn(fmt.Sprintf("Could not take over %s: %s", from, pytext.OSError(err)))
		}
	}
}

// object is what a file of the downloads holds; an empty one when it is not there or is no object.
func (d *Downloads) object(name string) *pyjson.Object {
	object, err := jsonfile.Object(d.file(name))
	if err != nil || object == nil {
		return &pyjson.Object{}
	}
	return object
}

func (d *Downloads) write(name string, value *pyjson.Object) error {
	return jsonfile.Write(d.file(name), value, pyjson.Style{Indent: 2})
}

// instrument is the label asked for (the history kept up to date when none is) and the Dukascopy symbol fetched for it. A
// label that is not one of the instruments is refused before any path or command is made of it.
func (d *Downloads) instrument(label string) (string, string, error) {
	if label == "" {
		label = fetch.DefaultLabel
	}
	symbol, is := d.History.SymbolOf(label)
	if !is {
		return "", "", refuse.Invalidf("No Dukascopy instrument %s", pytext.Repr(label))
	}
	return label, symbol, nil
}

func openHours(day pytime.Date) []time.Time {
	var hours []time.Time
	for hour := range 24 {
		if at := day.At(hour, 0, 0, time.UTC); !fetch.MarketClosed(at) {
			hours = append(hours, at)
		}
	}
	return hours
}

type dayState struct {
	day             pytime.Date
	state           string
	hours, expected int
}

// days is what there is of each day: "ready", "partial" (written, but hours of it were not there yet when it was),
// "incomplete" (some hours, not enough to write it), "missing", "closed" (the market was), or "unavailable" (the source has
// nothing for it). A day the source was found to have no more of is settled: not asked for again. Days are only settled
// for the history kept up to date.
func (d *Downloads) days(first, last pytime.Date, label string) ([]dayState, error) {
	label, symbol, err := d.instrument(label)
	if err != nil {
		return nil, err
	}
	ready := map[pytime.Date]bool{}
	for _, day := range d.History.Days(label) {
		ready[day] = true
	}
	var settled *pyjson.Object
	if label == fetch.DefaultLabel {
		settled, _ = d.object("keeper.json").Get("settled").(*pyjson.Object)
	}
	source := fetch.Source{Root: d.History.Root(), Symbol: symbol, Label: label}
	var days []dayState
	for day := first; !last.Before(day); day = day.Add(1) {
		open := openHours(day)
		kept := 0
		for _, hour := range open {
			if _, err := os.Stat(source.RawPath(hour)); err == nil {
				kept++
			}
		}
		given := settled != nil && settled.Has(day.String())
		state := "missing"
		switch {
		case ready[day]:
			state = "partial"
			if kept == len(open) || given {
				state = "ready"
			}
		case len(open) == 0:
			state = "closed"
		case given:
			state = "unavailable"
		case kept > 0:
			state = "incomplete"
		}
		days = append(days, dayState{day, state, kept, len(open)})
	}
	return days, nil
}

// Coverage is which days of a period have prices, of a label (the history kept up to date when empty).
func (d *Downloads) Coverage(first, last pytime.Date, label string) (*pyjson.Object, error) {
	if last.Before(first) || !last.Before(first.Add(coverageMostDays)) {
		return nil, refuse.Invalidf("A period of %d days at most", coverageMostDays)
	}
	label, symbol, err := d.instrument(label)
	if err != nil {
		return nil, err
	}
	ready := d.History.Days(label)
	states, err := d.days(first, last, label)
	if err != nil {
		return nil, err
	}
	listed := make([]*pyjson.Object, len(states))
	for i, one := range states {
		listed[i] = pyjson.Obj("day", one.day.String(), "state", one.state, "hours", one.hours, "hours_expected", one.expected)
	}
	var from, to any
	if len(ready) > 0 {
		from, to = ready[0].String(), ready[len(ready)-1].String()
	}
	keep, err := d.KeepStatus()
	if err != nil {
		return nil, err
	}
	return pyjson.Obj(
		"from", first.String(), "to", last.String(), "label", label, "symbol", symbol, "days", listed,
		"ready", pyjson.Obj("count", len(ready), "first", from, "last", to),
		"fetch", d.Status(), "keep", keep,
	), nil
}

// folderBytes is the size of everything under a folder; 0 when it is not there.
func folderBytes(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(at string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			if about, err := os.Stat(at); err == nil && !about.IsDir() {
				total += about.Size()
			}
		}
		return nil
	})
	return total
}

// Storage is the disk the prices take, of every instrument fetched.
func (d *Downloads) Storage() *pyjson.Object {
	prices := filepath.Join(d.History.Root(), providers.Dukascopy)
	days := 0
	for _, label := range d.History.Labels() {
		days += len(d.History.Days(label))
	}
	return pyjson.Obj(
		"days", days,
		// The ten-second bars that are read, and the hours as they were fetched, kept to complete a day.
		"bars_bytes", folderBytes(filepath.Join(prices, "bars")),
		"fetched_bytes", folderBytes(filepath.Join(prices, "raw")),
	)
}

// fetching says whether a download is under way. The caller holds the lock.
func (d *Downloads) fetching() bool {
	if d.task == nil {
		return false
	}
	select {
	case <-d.task:
		return false
	default:
		return true
	}
}

// Fetching says whether a download is under way.
func (d *Downloads) Fetching() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fetching()
}

// tail is the last lines of a file of output.
func tail(path string) []string {
	content, err := os.ReadFile(path) //nolint:gosec // a file of the console's own
	if err != nil {
		return []string{}
	}
	text := strings.ReplaceAll(strings.ReplaceAll(pytext.Decode(content), "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines[max(0, len(lines)-outputTailLines):]
}

// Status is the download under way, or the last one, with the last lines it printed.
func (d *Downloads) Status() *pyjson.Object {
	status := d.object("status.json")
	if status.Len() == 0 {
		status = pyjson.Obj("state", idle)
	}
	// Written by an admin that is no longer there.
	if status.Get("state") == running && !d.Fetching() {
		status.Set("state", interrupted)
	}
	lines := []string{}
	if status.Get("state") != idle {
		lines = tail(d.file("output.log"))
	}
	return status.Set("lines", lines)
}

// Start downloads the days of a period, of a label (the history kept up to date when empty). One download at a time,
// whatever the instrument: the server shuts out an address, not a symbol.
func (d *Downloads) Start(first, last pytime.Date, automatic bool, label string) (*pyjson.Object, error) {
	label, symbol, err := d.instrument(label)
	if err != nil {
		return nil, err
	}
	if err := d.start(first, last, automatic, label, symbol); err != nil {
		return nil, err
	}
	return d.Status(), nil
}

func (d *Downloads) start(first, last pytime.Date, automatic bool, label, symbol string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.seconds()
	switch {
	case last.Before(first):
		return refuse.Invalidf("The period ends before it starts")
	case !last.Before(first.Add(fetchMostDays)):
		return refuse.Invalidf("%d days at most are fetched at a time", fetchMostDays)
	case today(now).Before(last):
		return refuse.Invalidf("Prices of the future cannot be fetched")
	case d.fetching():
		return refuse.NotPossiblef("A download is already running: one at a time is all the server tolerates")
	}
	if err := os.MkdirAll(d.folder(), 0o777); err != nil { //nolint:gosec // as Python makes them
		return err
	}
	for _, name := range []string{"output.log", "report.json"} {
		_ = os.Remove(d.file(name))
	}
	err := d.write("status.json", pyjson.Obj(
		"state", running, "from", first.String(), "to", last.String(), "label", label, "symbol", symbol,
		"started_at", utc(now),
		// Started by the service itself, to keep the prices up to date.
		"automatic", automatic,
	))
	if err != nil {
		return err
	}
	d.asked = false
	arguments := []string{
		"--from", first.String(), "--to", last.String(), "--root", d.History.Root(), "--symbol", symbol, "--label", label,
		"--low-priority", "--report", d.file("report.json"),
	}
	task := make(chan struct{})
	d.task = task
	child, err := d.Launch(arguments, d.file("output.log"))
	d.child = child
	go d.follow(task, child, err, label)
	return nil
}

// follow waits for a download to end and writes down how it did.
func (d *Downloads) follow(task chan struct{}, child Running, launched error, label string) {
	state, code := failed, any(nil)
	if launched != nil {
		d.Log.Warn(fmt.Sprintf("The download of prices could not be run: %s", pytext.OSError(launched)))
	} else {
		select {
		case <-child.Ended():
		case <-time.After(fetchTimeout):
			child.Kill()
			<-child.Ended()
		}
		code = int(child.Exit())
	}
	d.mu.Lock()
	if d.closed {
		close(task)
		d.mu.Unlock()
		return
	}
	d.child = nil
	if launched == nil {
		// The downloader ends with 1 when days are still missing: that is not a failure of it.
		switch {
		case d.asked:
			state = stopped
		case code == 0:
			state = done
		case code == 1:
			state = incomplete
		}
	}
	status := d.object("status.json")
	err := d.write("status.json", status.Set("state", state).Set("exit_code", code).Set("finished_at", utc(d.seconds())))
	if err != nil {
		d.Log.Error(fmt.Sprintf("The download of prices could not be written down: %s", pytext.OSError(err)))
	}
	report, _ := jsonfile.Object(d.file("report.json"))
	if err := d.afterFetch(state, report, label); err != nil {
		d.Log.Warn(fmt.Sprintf("Could not note how the download of prices went: %s", err))
	}
	d.mu.Unlock()
	// A download the service started by itself is not news to whoever is on the page.
	if d.Publish != nil {
		d.Publish("prices_fetch_finished", pyjson.Obj("state", state, "automatic", pyjson.Truthy(status.Get("automatic")), "label", label))
	}
	close(task)
}

// Stop asks the download under way to stop.
func (d *Downloads) Stop() (*pyjson.Object, error) {
	d.mu.Lock()
	if d.child == nil {
		d.mu.Unlock()
		return nil, refuse.NotPossiblef("No download is running")
	}
	d.asked = true
	d.child.Terminate()
	d.mu.Unlock()
	return d.Status(), nil
}

// Close stops the download with the admin, which writes nothing more of it.
func (d *Downloads) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	if d.child != nil {
		d.child.Terminate()
	}
}

// ── prices kept up to date without anyone asking ──

type keepSettings struct {
	enabled      bool
	days, retain int
}

// whole is int() of a setting read from JSON.
func whole(value any) (int, error) {
	if text, is := value.(string); is {
		n, err := strconv.Atoi(pytext.Strip(text))
		return n, err
	}
	if on, is := value.(bool); is {
		if on {
			return 1, nil
		}
		return 0, nil
	}
	if x, is := pyjson.Real(value); is && !math.IsNaN(x) && !math.IsInf(x, 0) {
		return int(x), nil
	}
	return 0, errors.New("not a whole number: " + pytext.ReprOf(value))
}

func (d *Downloads) settings() (keepSettings, error) {
	kept := d.object("keep.json")
	found := keepSettings{enabled: pyjson.Truthy(kept.Get("enabled")), days: keepDefaultDays}
	var err error
	if kept.Has("days") {
		if found.days, err = whole(kept.Get("days")); err != nil {
			return found, err
		}
	}
	if kept.Has("retain_days") {
		found.retain, err = whole(kept.Get("retain_days"))
	}
	return found, err
}

// setKeeper changes what the service remembers of the downloads: when it may ask again, and the days that are settled.
func (d *Downloads) setKeeper(changes *pyjson.Object) error {
	if err := os.MkdirAll(d.folder(), 0o777); err != nil { //nolint:gosec // as Python makes them
		return err
	}
	kept := d.object("keeper.json")
	for key, value := range changes.All() {
		kept.Set(key, value)
	}
	return d.write("keeper.json", kept)
}

// SetKeep switches on or off the fetching of what is missing of the last days, and says how many days are kept on the disk
// (retain, 0 for all; as before when nil).
func (d *Downloads) SetKeep(enabled bool, days int, retain *int) (*pyjson.Object, error) {
	if days < 1 || days > keepMostDays {
		return nil, refuse.Invalidf("Between 1 and %d days can be kept up to date", keepMostDays)
	}
	if retain == nil {
		found, err := d.settings()
		if err != nil {
			return nil, err
		}
		retain = &found.retain
	}
	if *retain != 0 && (*retain < days || *retain > retainMostDays) {
		return nil, refuse.Invalidf("The days kept on the disk are 0 (all) or between the %d days kept up to date and %d: fewer would be downloaded again", days, retainMostDays)
	}
	d.mu.Lock()
	err := func() error {
		if err := os.MkdirAll(d.folder(), 0o777); err != nil { //nolint:gosec // as Python makes them
			return err
		}
		if err := d.write("keep.json", pyjson.Obj("enabled", enabled, "days", days, "retain_days", *retain)); err != nil {
			return err
		}
		// Asked by the operator: whatever wait was in progress is over.
		return d.setKeeper(pyjson.Obj("next_at", 0, "failures", 0))
	}()
	d.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return d.KeepStatus()
}

// marketOpen says whether WATA may be trading: its hours on a weekday. Unknown counts as open.
func (d *Downloads) marketOpen(now float64) bool {
	if d.Config == nil {
		return true
	}
	config, err := d.Config()
	if err != nil {
		return true
	}
	return MarketOpen(config, time.UnixMicro(int64(now*1e6)))
}

// MarketOpen says whether a moment is in WATA's hours (the market_hours rule, in its timezone, else the trading one) on a
// weekday. What cannot be read counts as open: the downloads, the research export and the paper days wait for it to be
// closed.
func MarketOpen(config *pyjson.Object, now time.Time) bool {
	trade, _ := config.Get("trade").(*pyjson.Object)
	if trade == nil {
		return true
	}
	rules, _ := trade.Get("rules").([]any)
	for _, one := range rules {
		rule, is := one.(*pyjson.Object)
		if !is || rule.Get("rule_type") != "market_hours" {
			continue
		}
		hours, _ := rule.Get("rule_config").(*pyjson.Object)
		if hours == nil {
			return true
		}
		name := hours.Get("timezone")
		if !pyjson.Truthy(name) {
			name = "Europe/Paris"
			if general := trade.In("config").In("general"); general != nil && general.Has("timezone") {
				name = general.Get("timezone")
			}
		}
		start, errStart := whole(hours.Get("trading_start_hour"))
		end, errEnd := whole(hours.Get("trading_end_hour"))
		text, isText := name.(string)
		if errStart != nil || errEnd != nil || !isText || text == "" {
			return true
		}
		zone, err := pytime.Zone(text)
		if err != nil {
			return true
		}
		local := now.In(zone)
		weekday := local.Weekday() != time.Saturday && local.Weekday() != time.Sunday
		return weekday && start <= local.Hour() && local.Hour() < end
	}
	return true
}

// missing are the days of the last so many that are not whole yet, oldest first. Today is left to tomorrow.
func (d *Downloads) missing(now float64, days int) ([]pytime.Date, error) {
	end := today(now)
	states, err := d.days(end.Add(-days), end.Add(-1), "")
	if err != nil {
		return nil, err
	}
	var found []pytime.Date
	for _, one := range states {
		if one.state == "missing" || one.state == "incomplete" || one.state == "partial" {
			found = append(found, one.day)
		}
	}
	return found, nil
}

// KeepStatus is the switch of the prices kept up to date and where the keeper is.
func (d *Downloads) KeepStatus() (*pyjson.Object, error) {
	settings, err := d.settings()
	if err != nil {
		return nil, err
	}
	keeper := d.object("keeper.json")
	now := d.seconds()
	missing, err := d.missing(now, settings.days)
	if err != nil {
		return nil, err
	}
	next, _ := pyjson.Real(keeper.Get("next_at"))
	failures := any(int64(0))
	if pyjson.Truthy(keeper.Get("failures")) {
		failures = keeper.Get("failures")
	}
	settled, _ := keeper.Get("settled").(*pyjson.Object)
	var state string
	switch {
	case !settings.enabled:
		state = "off"
	case d.Fetching():
		state = "fetching"
	case len(missing) == 0:
		state = "up_to_date"
	case now < next:
		// After the server stopped answering, or between two downloads.
		state = "pausing"
		if pyjson.Truthy(keeper.Get("failures")) {
			state = "backing_off"
		}
	case d.marketOpen(now):
		state = "waiting_for_close"
	default:
		state = "due"
	}
	var nextAt any
	if now < next {
		nextAt = utc(next)
	}
	settledCount := 0
	if settled != nil {
		settledCount = settled.Len()
	}
	return pyjson.Obj(
		"enabled", settings.enabled, "days", settings.days, "retain_days", settings.retain, "state", state,
		"missing", len(missing),
		// Days the source has no more of, which are not asked for again.
		"settled", settledCount, "failures", failures, "next_at", nextAt,
		"limits", pyjson.Obj("days", keepMostDays, "retain_days", retainMostDays),
	), nil
}

// KeepOnce starts the download of the newest days that are missing, when it is time to, and says what it found: the state
// KeepStatus gives.
func (d *Downloads) KeepOnce() (string, error) {
	status, err := d.KeepStatus()
	if err != nil {
		return "", err
	}
	state := pytext.Str(status.Get("state"))
	if state != "due" {
		return state, nil
	}
	days, _ := status.Get("days").(int)
	missing, err := d.missing(d.seconds(), days)
	if err != nil || len(missing) == 0 {
		return state, err
	}
	newest := missing[len(missing)-1]
	first := newest.Add(1 - keepChunkDays)
	if first.Before(missing[0]) {
		first = missing[0]
	}
	if _, err := d.Start(first, newest, true, ""); err != nil {
		return "", err
	}
	return "fetching", nil
}

// afterFetch notes what a download that ended says about the next one: when, and which days not to ask for again. The wait
// follows every download, since the server's patience is the same whatever was asked of it; the days settled are those of
// the history kept up to date only, or another instrument's missing day would mark the same day of that history unavailable
// for good. The caller holds the lock.
func (d *Downloads) afterFetch(state string, report *pyjson.Object, label string) error {
	now := d.seconds()
	keeper := d.object("keeper.json")
	var days []any
	if report != nil {
		days, _ = report.Get("days").([]any)
	}
	settled := &pyjson.Object{}
	if kept, is := keeper.Get("settled").(*pyjson.Object); is {
		settled = kept.Clone()
	}
	// A report that lacks what is read of a day fails where Python does: each value is read only when it is needed.
	if label == fetch.DefaultLabel {
		for _, one := range days {
			day, err := reading(one)
			if err != nil {
				return err
			}
			asked, err := pytime.ParseDate(pytext.Str(day.get("day")))
			if day.err != nil {
				return day.err
			}
			if err != nil {
				return err
			}
			// The server answered for every hour it was asked, and said it has no file for some of them: days after the
			// fact, they are not hours still to be published.
			if pyjson.Truthy(day.get("unpublished_hours")) && !pyjson.Truthy(day.get("unanswered_hours")) &&
				asked.Before(today(now).Add(-giveUpAfterDays)) && len(openHours(asked)) > 0 {
				settled.Set(pytext.Str(day.get("day")), day.get("status"))
			}
			if day.err != nil {
				return day.err
			}
		}
	}
	unanswered := false
	for _, one := range days {
		day, err := reading(one)
		if err != nil {
			return err
		}
		unanswered = pyjson.Truthy(day.get("unanswered_hours")) || day.get("status") == "not tried"
		if day.err != nil {
			return day.err
		}
		if unanswered {
			break
		}
	}
	failures, _ := pyjson.Whole(keeper.Get("failures"))
	var wait float64
	switch {
	case state == stopped:
		wait = keepAfterStop
	case unanswered || state == failed || report == nil:
		failures++
		wait = min(keepBackoff*math.Pow(2, float64(failures-1)), keepBackoffMax)
	default:
		failures, wait = 0, keepPause
	}
	return d.setKeeper(pyjson.Obj("next_at", now+wait, "failures", failures, "settled", settled))
}

// reportedDay is a day of the downloader's report, which remembers the first value it was asked for and did not have.
type reportedDay struct {
	object *pyjson.Object
	err    error
}

func reading(value any) (*reportedDay, error) {
	object, is := value.(*pyjson.Object)
	if !is {
		return nil, errors.New("the report holds a day that is not one")
	}
	return &reportedDay{object: object}, nil
}

func (r *reportedDay) get(key string) any {
	if r.err == nil && !r.object.Has(key) {
		r.err = errors.New(pytext.Repr(key))
	}
	return r.object.Get(key)
}

// RetainOnce removes the days older than retain_days, of every instrument: their bars and the hours fetched for them. Only
// while the market is closed and nothing is downloaded, at most once an hour. How many days of bars went.
func (d *Downloads) RetainOnce() (int, error) {
	settings, err := d.settings()
	if err != nil {
		return 0, err
	}
	now := d.seconds()
	d.mu.Lock()
	defer d.mu.Unlock()
	if settings.retain <= 0 || d.fetching() || now-d.retained < retainEvery || d.marketOpen(now) {
		return 0, nil
	}
	d.retained = now
	cutoff := today(now).Add(-settings.retain)
	removed, err := RemoveDaysBefore(filepath.Join(d.History.Root(), providers.Dukascopy), cutoff)
	if removed > 0 {
		d.Log.Info(fmt.Sprintf("Dukascopy: %d days before %s removed (kept: %d days)", removed, cutoff, settings.retain))
	}
	return removed, err
}

// Keep looks once a minute, until ctx ends, whether a download is due and whether old days are to go.
func (d *Downloads) Keep(ctx context.Context) {
	tick := time.NewTicker(keepTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		d.LookOnce()
	}
}

// LookOnce is one look of Keep.
func (d *Downloads) LookOnce() {
	if _, err := d.KeepOnce(); err != nil {
		d.Log.Warn(fmt.Sprintf("Could not keep the prices up to date: %s", pytext.OSError(err)))
	}
	if _, err := d.RetainOnce(); err != nil {
		d.Log.Warn(fmt.Sprintf("Could not remove the oldest Dukascopy days: %s", pytext.OSError(err)))
	}
}

// RemoveDaysBefore removes, under a Dukascopy folder (bars/<label>/<day>.csv.gz, raw/<symbol>/<YYYY>/<MM>/<DD>/), the days
// before a cutoff, then the folders they leave empty. How many day files went.
func RemoveDaysBefore(root string, cutoff pytime.Date) (int, error) {
	removed := 0
	for _, label := range names(filepath.Join(root, "bars")) {
		folder := filepath.Join(root, "bars", label)
		for _, name := range names(folder) {
			text, _, _ := strings.Cut(name, ".")
			day, err := pytime.ParseDate(text)
			if err != nil || !day.Before(cutoff) || !strings.HasSuffix(name, ".csv.gz") {
				continue
			}
			if err := os.Remove(filepath.Join(folder, name)); err != nil {
				return removed, err
			}
			removed++
		}
	}
	raw := filepath.Join(root, "raw")
	for _, symbol := range names(raw) {
		for _, year := range numbered(filepath.Join(raw, symbol)) {
			for _, month := range numbered(filepath.Join(raw, symbol, year)) {
				for _, day := range numbered(filepath.Join(raw, symbol, year, month)) {
					held, is := dateOf(year, month, day)
					at := filepath.Join(raw, symbol, year, month, day)
					if about, err := os.Lstat(at); is && held.Before(cutoff) && err == nil && about.IsDir() {
						_ = os.RemoveAll(at)
					}
				}
				_ = os.Remove(filepath.Join(raw, symbol, year, month)) // only when empty
			}
			removeEmpty(filepath.Join(raw, symbol, year))
		}
	}
	return removed, nil
}

func removeEmpty(folder string) {
	if about, err := os.Lstat(folder); err == nil && about.IsDir() {
		_ = os.Remove(folder)
	}
}

func dateOf(year, month, day string) (pytime.Date, bool) {
	y, errY := strconv.Atoi(year)
	m, errM := strconv.Atoi(month)
	n, errD := strconv.Atoi(day)
	if errY != nil || errM != nil || errD != nil || y < 1 || y > 9999 {
		return pytime.Date{}, false
	}
	date := pytime.NewDate(y, time.Month(m), n)
	return date, date.String() == fmt.Sprintf("%04d-%02d-%02d", y, m, n)
}

// names are those of a folder in order, none when it cannot be read.
func names(folder string) []string {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil //nolint:nilerr // none to speak of, as Python
	}
	found := make([]string, len(entries))
	for i, entry := range entries {
		found[i] = entry.Name()
	}
	return found
}

func numbered(folder string) []string {
	return slices.DeleteFunc(names(folder), func(name string) bool {
		return name == "" || strings.Trim(name, "0123456789") != ""
	})
}
