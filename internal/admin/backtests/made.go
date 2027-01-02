package backtests

import (
	"cmp"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/autopsy"
	"github.com/IOITI/wata/internal/admin/configurations"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest"
	"github.com/IOITI/wata/internal/backtest/reconciliation"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/sweep"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// What a run says of what it was made for, for whoever made it from another. Such a run is of its own kind: it is no trial
// of the experiment journal, and most are never judged themselves.
const (
	nightlyKey    = "nightly"     // a configuration's nightly run: {"configuration"}
	forwardKey    = "forward"     // a forward check's: {"check"}, its candidate under forward_of
	calibratedKey = "calibrated"  // made again with what WATA's live trades measured: {"rule", "values"}, of calibrated_of
	sizesKey      = "sizes_of"    // the run it is another bar size of: a strategy of its own, judged as any
	switchedOfKey = "switched_of" // the run it is the twin of, one rule of its own put on or off: a strategy of its own too
	switchedKey   = "switched"    // what it changed of that one: {"rule", "as", "values"}
)

// ownAlone are what a run made from another never takes of it: who asked for it, and what it was made for. It is an
// ordinary run, no day on paper, nor a favourite (the operator chose the run it comes from), nor the run that made its
// own again, nor a configuration's nightly run, which the next one replaces.
var ownAlone = []string{
	"made_by", "made_via", "experiment", "lockbox", "paper", "favourite", "remade_from", nightlyKey, forwardKey, "forward_of",
	calibratedKey, "calibrated_of", "decomposes", sizesKey, switchedOfKey, switchedKey,
}

// derived is what a run made from another keeps of its request, more keys being left out.
func derived(request *pyjson.Object, more ...string) *pyjson.Object {
	kept := request.Clone()
	for _, key := range append(more, ownAlone...) {
		kept.Delete(key)
	}
	return kept
}

// queue writes the folder of a run and puts it in the line: the run as it stands there, whatever becomes of it at once.
// changing is held.
func (r *Runs) queue(run *draft) (*pyjson.Object, error) {
	var random [3]byte
	if _, err := io.ReadFull(r.Random, random[:]); err != nil {
		return nil, err
	}
	id := r.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(random[:])
	made := folder(filepath.Join(r.runsRoot(), id))
	if err := r.write(made, run); err != nil {
		_ = os.RemoveAll(string(made))
		return nil, err
	}
	stands := r.line.join(made, run.request.Text("made_by"), run.request.Text(sizesKey))
	r.line.wake()
	return r.whole(made, stands), nil
}

func (r *Runs) write(made folder, run *draft) error {
	if err := os.MkdirAll(made.file(sourcesFolder), 0o755); err != nil { //nolint:gosec // read by the services beside
		return err
	}
	for _, one := range run.sources {
		name := fmt.Sprintf("%s-v%d.pine", one.pin.ID, one.pin.Version)
		if err := os.WriteFile(made.file(filepath.Join(sourcesFolder, name)), []byte(one.text), 0o644); err != nil { //nolint:gosec // as the folder
			return err
		}
	}
	if run.from != "" {
		if err := os.CopyFS(made.file(sourcesFolder), os.DirFS(run.from.file(sourcesFolder))); err != nil {
			return err
		}
	}
	for _, one := range []struct {
		name   string
		value  any
		copied bool // from the run it is made from, when nothing else is given
	}{
		{modelFile, run.model, true},
		{executionFile, run.orders, true},
		{journalFile, run.journal, false},
		{positionsFile, run.positions, true},
		{raisedFile, run.raised, true},
		{reconciliation.RecordedTradesFile, run.trades, false},
		{settingsFile, run.settings, false},
		{statusFile, pyjson.Obj("state", string(Queued), "created_at", r.stamp()), false},
		{requestFile, run.request, false}, // last: a folder without its request is no run
	} {
		if one.value == nil && one.copied && run.whole {
			one.value = read(run.from.file(one.name))
		}
		if one.value == nil {
			continue
		}
		if err := write(made.file(one.name), one.value); err != nil {
			return err
		}
	}
	return nil
}

var errUnread = refuse.NotPossiblef("What was asked of this backtest cannot be read")

// asks reads what a run was asked: its request, and the file of its settings.
func (r *Runs) asks(id string) (run folder, request, file *pyjson.Object, err error) {
	if run, err = r.folder(id); err != nil {
		return "", nil, nil, err
	}
	if request, file = run.request(), run.object(settingsFile); request == nil || file == nil {
		return "", nil, nil, errUnread
	}
	return run, request, file, nil
}

// madeByItself refuses any run but a finished one of one combination, no day on paper nor made from another. what is what
// it is wanted for.
func (f folder) madeByItself(request *pyjson.Object, what string) error {
	if request.Get("kind") != "run" || pyjson.Truthy(request.Get("paper")) || configurations.BaseOf(request) != "" || f.state() != Done {
		return refuse.NotPossiblef("Only a finished run of one combination, made by itself, is %s", what)
	}
	return nil
}

// Again is how a finished run is asked again over other days: as a configuration's nightly run, or as a forward check's.
type Again struct {
	First, Last pytime.Date
	Name        string // the run's own unless given
	// Nightly names the configuration it is of, and Forward the check: one of the two.
	Nightly, Forward *pyjson.Object
	// Signals are those WATA received over those days, or those the rule raised, for a run of them, and Positions WATA's
	// own (nil when they are not known): those of the run it is made from are of its own days.
	Signals, Positions []*pyjson.Object
}

// Extend asks a finished run again over other days: its request, settings, sources, turbo model and measured fills as they
// were, its period and its name changed. Its settings stay those it was made with, whatever the configuration says now. A
// forward check judges a run on the days after it, and makes no entries at random: the run's own judge it.
func (r *Runs) Extend(template string, again *Again) (*pyjson.Object, error) {
	if (again.Nightly == nil) == (again.Forward == nil) {
		return nil, refuse.Invalidf("A run asked again over other days is a configuration's nightly run or a forward check's")
	}
	r.changing.Lock()
	defer r.changing.Unlock()
	from, request, file, err := r.asks(template)
	if err != nil {
		return nil, err
	}
	if err := from.madeByItself(request, "asked again over other days"); err != nil {
		return nil, err
	}
	if err := checkOrder(again.First, again.Last); err != nil {
		return nil, err
	}
	turbos := turbosOf(request)
	if limit := r.limitOf(turbos); again.Last.Sub(again.First) >= limit {
		return nil, refuse.Invalidf("A period of %d days at most", limit)
	}
	run := &draft{settings: file, from: from}
	source := request.In("source")
	switch source.Get("kind") {
	case journalSource:
		if source, err = receivedBy(again.Signals); err != nil {
			return nil, err
		}
		run.journal = keptRows(again.Signals)
		if again.Positions != nil {
			run.positions = keptRows(again.Positions)
		}
	case raisedSource:
		rule := source.Get("rule")
		if !pyjson.Truthy(rule) {
			rule = &pyjson.Object{}
		}
		rows := keptRows(again.Signals)
		run.raised, source = rows, raisedBy(rule, rows)
	}
	if err := run.takeModel(turbos); err != nil {
		return nil, err
	}
	run.orders = read(from.file(executionFile))
	if err := r.checkRoom(); err != nil {
		return nil, err
	}
	name, err := againName(again.Name, request, template)
	if err != nil {
		return nil, err
	}
	run.request = derived(request, "from_sweep").Set("name", name).
		Set("from", again.First.String()).Set("to", again.Last.String()).Set("source", source).Set("asked_at", r.stamp())
	if again.Nightly != nil {
		run.request.Set(nightlyKey, again.Nightly)
	} else {
		run.request.Set(forwardKey, again.Forward).Set("forward_of", template).Set("baseline", noEntries())
	}
	return r.queue(run)
}

// takeModel keeps the measure that the run it is made from was made with. One of turbos made up cannot do without.
func (d *draft) takeModel(turbos string) error {
	d.model = read(d.from.file(modelFile))
	if d.model == nil && turbos == modelled {
		return refuse.NotPossiblef("The turbo model this run was made with cannot be read")
	}
	return nil
}

func turbosOf(request *pyjson.Object) string { return cmp.Or(request.Text("turbos"), recorded) }

func noEntries() *pyjson.Object { return pyjson.Obj("repetitions", 0, "seed", 1) }

func againName(asked string, request *pyjson.Object, template string) (string, error) {
	name := cmp.Or(asked, request.Text("name"), template)
	return checkText(pytext.Head(name, LongestName), "The name", LongestName, true)
}

// Calibration is what WATA's live trades measured of a rule, for a run to be made again with.
type Calibration struct {
	Name    string         // the run's own unless given
	Changes *pyjson.Object // of its settings
	Orders  *Orders        // read again, for a run on measured fills
	Said    *pyjson.Object // the rule and the values, as the run says them
}

// Calibrate makes a finished run of a Pine script again over its own days with what WATA's live trades measured. It is a
// run of its configuration, never made again by itself, no trial, and makes no entries at random.
func (r *Runs) Calibrate(template string, measured *Calibration) (*pyjson.Object, error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	from, request, file, err := r.asks(template)
	if err != nil {
		return nil, err
	}
	if file.In("settings") == nil {
		return nil, errUnread
	}
	if err := from.madeByItself(request, "calibrated"); err != nil {
		return nil, err
	}
	if request.In("source").Get("kind") != pineSource {
		return nil, refuse.NotPossiblef("Only a replay of a Pine script is calibrated: the signals of the others are WATA's own")
	}
	before, err := settings.Read(file.In("settings"))
	if err != nil {
		return nil, err
	}
	trading, changes, err := before.With(measured.Changes)
	if err != nil {
		return nil, invalid(err)
	}
	run := &draft{from: from, settings: pyjson.Obj(
		"settings", trading.Object(),
		"changed", merged(file.In("changed"), changes.Kept),
		"live_before", merged(file.In("live_before"), changes.Before),
	)}
	if err := run.takeModel(turbosOf(request)); err != nil {
		return nil, err
	}
	if trading.Execution == settings.Measured {
		if short := measured.Orders.missing(&trading); len(short) > 0 {
			return nil, refuse.NotPossiblef("Too few of WATA's orders were measured to draw fills from (%s)", strings.Join(short, ", "))
		}
		run.orders = measured.Orders.object()
	}
	if err := r.checkRoom(); err != nil {
		return nil, err
	}
	name, err := againName(measured.Name, request, template)
	if err != nil {
		return nil, err
	}
	run.request = derived(request, "from_sweep").Set("name", name).
		// Its changes are said beside its template's: "Run again with changes" opens the form with both.
		Set("changes", merged(request.In("changes"), changes.Kept)).
		Set("asked_at", r.stamp()).
		Set(calibratedKey, measured.Said).Set("calibrated_of", template).Set("baseline", noEntries())
	return r.queue(run)
}

// merged is an object with the values of another over its own.
func merged(of, over *pyjson.Object) *pyjson.Object {
	all := of.Clone()
	for key, value := range over.All() {
		all.Set(key, value)
	}
	return all
}

// RunCell makes a combination of a sweep a run of its own, with its entries at random. A run keeps the titles of the inputs
// that it set apart from their defaults alone: whoever asks gives those it knows of the others, by their ids.
func (r *Runs) RunCell(id string, cell int, titles *pyjson.Object, by By) (*pyjson.Object, error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	if err := r.checkRoom(); err != nil {
		return nil, err
	}
	from, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	request, tried, file := from.request(), from.object(sweepFile), from.object(settingsFile)
	if request.Get("kind") != "sweep" || tried == nil || file == nil {
		return nil, refuse.NotPossiblef("Only a finished sweep has combinations to run")
	}
	cells := tried.Objects("cells")
	if cell < 0 || cell >= len(cells) {
		return nil, refuse.Invalidf("No such combination")
	}
	changes, source := request.In("changes").Clone(), request.In("source")
	var said []string
	values := cells[cell].List("values")
	for i, axis := range request.In("sweep").Objects("axes") {
		if i >= len(values) {
			break
		}
		name := axis.Text("name")
		if axis.Get("kind") == string(sweep.Setting) {
			changes.Set(name, values[i])
		} else {
			var input *pyjson.Object
			source, input = withInput(source, name, values[i], titles)
			name = cmp.Or(input.Text("title"), name)
		}
		said = append(said, name+" "+pytext.Str(values[i]))
	}
	before, err := settings.Read(file.In("settings"))
	if err != nil {
		return nil, err
	}
	trading, _, err := before.With(changes)
	if err != nil {
		return nil, invalid(err)
	}
	// An ordinary run, even made from a stress: it judges none, its verdict is its own.
	run := &draft{
		from: from, whole: true, journal: read(from.file(journalFile)),
		settings: file.Clone().Set("settings", trading.Object()).Set("changed", changes),
		request: derived(request, "stress_of", "noise_of").
			Set("kind", "run").Set("sweep", nil).Set("changes", changes).Set("source", source).
			Set("name", pytext.Head(fmt.Sprintf("%s (%s)", pytext.Str(request.Get("name")), strings.Join(said, ", ")), LongestName)).
			Set("baseline", pyjson.Obj("repetitions", backtest.Repetitions, "seed", backtest.Seed)).
			Set("asked_at", r.stamp()).Set("from_sweep", pyjson.Obj("id", id, "cell", cell)),
	}
	by.on(run.request)
	return r.queue(run)
}

// withInput is a source with another value for an input of its script, and that input. The inputs are in the order the script
// declares them.
func withInput(source *pyjson.Object, name string, value any, titles *pyjson.Object) (changed, input *pyjson.Object) {
	input = pyjson.Obj("id", name, "var", nil, "title", titleOf(titles, name), "value", value)
	inputs := slices.Clone(source.In("rule").Objects("inputs"))
	if at := slices.IndexFunc(inputs, func(one *pyjson.Object) bool { return one.Get("id") == name }); at >= 0 {
		if inputs[at].Text("title") != "" {
			input.Set("var", inputs[at].Get("var")).Set("title", inputs[at].Get("title"))
		}
		inputs = slices.Delete(inputs, at, at+1)
	}
	inputs = append(inputs, input)
	slices.SortStableFunc(inputs, func(a, b *pyjson.Object) int { return cmp.Compare(placeOf(a), placeOf(b)) })
	return source.Clone().Set("rule", source.In("rule").Clone().Set("inputs", inputs)), input
}

// titleOf is the title given for an input, nil for one that a rule would not take: the run goes by the input's id then.
func titleOf(titles *pyjson.Object, name string) any {
	checked, err := pine.CheckInputs([]any{pyjson.Obj("id", name, "title", titles.Get(name), "value", 0)})
	if err != nil {
		return nil
	}
	return pyjson.TextOrNull(checked[0].Title)
}

// placeOf is where the script declares an input: in_12 is its thirteenth.
func placeOf(input *pyjson.Object) (place int) {
	_, _ = fmt.Sscanf(input.Text("id"), "in_%d", &place) // checked as it was asked for
	return place
}

// ModelCheck makes a finished run on the recorded turbos again on turbos made up from the index, by the measure of now:
// the same signals on the same days, without entries at random. The trades of the run it checks are kept beside it, for
// its own to be paired with: how far the turbos made up are from the recorded ones.
func (r *Runs) ModelCheck(id string, by By) (*pyjson.Object, error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	if err := r.checkRoom(); err != nil {
		return nil, err
	}
	from, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	request, file, trades := from.request(), from.object(settingsFile), read(from.file(tradesFile))
	if request.Get("kind") != "run" || turbosOf(request) != recorded || from.state() != Done || file == nil || trades == nil {
		return nil, refuse.NotPossiblef("Only a finished run on the recorded turbos can be set beside made-up ones")
	}
	model, err := r.model()
	if err != nil {
		return nil, err
	}
	if model.Get("indice") != request.Get("indice") {
		return nil, refuse.NotPossiblef("The turbos were measured for %s, not %s", pytext.Str(model.Get("indice")), pytext.Str(request.Get("indice")))
	}
	run := &draft{
		from: from, whole: true, settings: file, model: model, trades: trades, journal: read(from.file(journalFile)),
		request: derived(request, "from_sweep", "stress_of").
			Set("turbos", modelled).Set("baseline", request.In("baseline").Clone().Set("repetitions", 0)).
			Set("name", nameOf("Model check", request, id)).Set("asked_at", r.stamp()).Set("model_check_of", id),
	}
	by.on(run.request)
	return r.queue(run)
}

func nameOf(what string, request *pyjson.Object, id string) string {
	name := request.Get("name")
	if !pyjson.Truthy(name) {
		name = id
	}
	return pytext.Head(what+": "+pytext.Str(name), LongestName)
}

// A stress makes a run again with every order filled later and at a worse price: seconds added to its orders' time, euros
// taken from each fill of a turbo, whose tick is 0.01. A fill-noise one moves each fill at random instead, by up to so many
// percent of its price, each level drawn four times.
var (
	stressLater = []pynum.Number{pynum.Whole(0), pynum.Whole(2), pynum.Whole(5), pynum.Whole(15)}
	stressWorse = []pynum.Number{pynum.Whole(0), pynum.Real(0.01), pynum.Real(0.02), pynum.Real(0.05)}
	noiseLevels = []any{0.1, 0.3, 0.5}
	noiseSeeds  = []any{int64(1), int64(2), int64(3), int64(4)}
)

// The kinds of stress.
const (
	Fills = "fills"
	Noise = "noise"
)

// Stress makes a finished run again as a sweep of its fills, its own first: how much of the result they hold.
func (r *Runs) Stress(id, kind string, by By) (*pyjson.Object, error) {
	if kind != Fills && kind != Noise {
		return nil, refuse.NotPossiblef("A stress is one of %s, %s", Fills, Noise)
	}
	r.changing.Lock()
	defer r.changing.Unlock()
	if err := r.checkRoom(); err != nil {
		return nil, err
	}
	from, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	request, file := from.request(), from.object(settingsFile)
	if request.Get("kind") != "run" || from.state() != Done || file == nil {
		return nil, refuse.NotPossiblef("Only a finished run can be stressed")
	}
	trading, err := settings.Read(file.In("settings"))
	if err != nil {
		return nil, err
	}
	what, of := "Stress", "stress_of"
	axes := []sweep.Axis{
		{Kind: sweep.Setting, Name: "order_seconds", Values: further(trading.OrderTime, stressLater)},
		{Kind: sweep.Setting, Name: "slippage", Values: further(trading.Slippage, stressWorse)},
	}
	if kind == Noise {
		what, of = "Fill noise", "noise_of"
		axes = []sweep.Axis{
			{Kind: sweep.Setting, Name: "fill_noise_percent", Values: noiseLevels},
			{Kind: sweep.Setting, Name: "fill_noise_seed", Values: noiseSeeds},
		}
	}
	asked := objects(axes)
	if _, err = sweep.Check(asked, nil); err == nil {
		err = checkAxes(axes, &trading)
	}
	if err != nil {
		return nil, refuse.NotPossiblef("This run cannot be stressed: %w", err)
	}
	run := &draft{
		from: from, whole: true, settings: file, journal: read(from.file(journalFile)),
		request: derived(request).Set("kind", "sweep").Set("baseline", nil).Set("name", nameOf(what, request, id)).
			Set("sweep", pyjson.Obj("axes", asked, "held_out", sweep.HeldOut, "walk_forward", nil, "trials_before", 0)).
			Set("asked_at", r.stamp()).Set(of, id),
	}
	by.on(run.request)
	return r.queue(run)
}

// further are a setting's value with more added to it, each to a millionth.
func further(value pynum.Number, more []pynum.Number) []any {
	all := make([]any, len(more))
	for i, by := range more {
		sum := pynum.Round(value.Float()+by.Float(), 6)
		if value.IsWhole() && by.IsWhole() {
			all[i] = int64(sum)
		} else {
			all[i] = sum
		}
	}
	return all
}

// capsOff is every cap of the day off: no target, no level above or under which the entries stop, no breaker, no cooldown,
// no number of entries. With no loss for the day, orders that are sized to it are whole: that switch stays as the run has it,
// for the two to count their days alike.
func capsOff() *pyjson.Object {
	return pyjson.Obj(
		"no_entry_above_day_profit", 10_000.0, "max_day_loss", -100.0, "day_profit_target", 10_000.0,
		"max_trades_per_day", 0, "max_consecutive_losses", 0, "max_drawdown_from_day_best_percent", 0.0,
		"cooldown_after_loss_minutes", 0,
	)
}

// WithoutCaps makes a finished run again on the same days and signals with every cap of the day off, its entries at random
// as they were: its twin, which says what the caps made of its entries. It is of a configuration of its own.
func (r *Runs) WithoutCaps(id string, by By) (*pyjson.Object, error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	if err := r.checkRoom(); err != nil {
		return nil, err
	}
	from, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	request, file := from.request(), from.object(settingsFile)
	if request.Get("kind") != "run" || pyjson.Truthy(request.Get("paper")) || pyjson.Truthy(request.Get("decomposes")) ||
		from.state() != Done || file == nil {
		return nil, refuse.NotPossiblef("Only a finished run of one combination, not a twin itself, is made again without its caps")
	}
	trading, err := settings.Read(file.In("settings"))
	if err != nil {
		return nil, err
	}
	if _, _, err := trading.With(capsOff()); err != nil {
		return nil, refuse.NotPossiblef("This run cannot be made without its caps: %w", err)
	}
	run := &draft{
		from: from, whole: true, journal: read(from.file(journalFile)),
		settings: file.Clone().Set("settings", merged(file.In("settings"), capsOff())).Set("changed", merged(file.In("changed"), capsOff())),
		request:  derived(request).Set("name", nameOf("Without the day's caps", request, id)).Set("asked_at", r.stamp()).Set("decomposes", id),
	}
	by.on(run.request)
	return r.queue(run)
}

// TwinUnderWay is the twin of a run without the day's caps that waits or is made; "" when none is.
func (r *Runs) TwinUnderWay(id string) string {
	for _, other := range r.newest() {
		if other.request().Get("decomposes") == id && r.IsActive(other.id()) {
			return other.id()
		}
	}
	return ""
}

// TwinOf is the newest finished twin of a run without the day's caps; "" while there is none.
func (r *Runs) TwinOf(id string) string {
	for _, other := range r.newest() {
		if other.request().Get("decomposes") == id && other.state() == Done {
			return other.id()
		}
	}
	return ""
}

const (
	decompositionFile    = "decomposition.json"
	decompositionVersion = 1
)

// Decomposition is where a run's result comes from, beside its newest finished twin without the day's caps, and the tail
// that those caps hide: kept beside the run once worked out, and made again for a newer twin. It is nil without a twin.
func (r *Runs) Decomposition(id string) (*pyjson.Object, error) {
	run, err := r.folder(id)
	if err != nil {
		return nil, err
	}
	other := r.TwinOf(id)
	if other == "" {
		return nil, nil
	}
	kept := run.object(decompositionFile)
	if version, is := pyjson.Number(kept.Get("version")); is && version == decompositionVersion && kept.Get("twin") == other {
		return kept, nil
	}
	twin, err := r.folder(other)
	if err != nil {
		return nil, err
	}
	trading, err := settings.Read(run.settings())
	if err != nil {
		return nil, err
	}
	days, err := r.Days(id)
	if err != nil {
		return nil, err
	}
	twinDays, err := r.Days(other)
	if err != nil {
		return nil, err
	}
	twinTrades, err := r.Trades(other)
	if err != nil {
		return nil, err
	}
	trades, err := r.Trades(id)
	if err != nil {
		return nil, err
	}
	found := merged(
		pyjson.Obj("version", decompositionVersion, "twin", other),
		autopsy.Decomposition(run.object(summaryFile), run.object(baselineFile), twin.object(summaryFile), twin.object(baselineFile)),
	).Set("tail", autopsy.Tail(days, twinDays, twinTrades, &trading, autopsy.TailSeed(id), trades))
	return found, write(run.file(decompositionFile), found)
}

// keptRows are rows of the database as a file of a run keeps them: a moment is a time of UTC, a day its date, and so in what
// a row holds in turn (a signal that was sent has what the trader made of it).
func keptRows(rows []*pyjson.Object) []*pyjson.Object {
	all := make([]*pyjson.Object, len(rows))
	for i, row := range rows {
		all[i] = plainRow(row)
	}
	return all
}

func plainRow(row *pyjson.Object) *pyjson.Object {
	kept := &pyjson.Object{}
	for key, value := range row.All() {
		kept.Set(key, plain(value))
	}
	return kept
}

func plain(value any) any {
	switch value := value.(type) {
	case time.Time:
		return strings.Replace(pytime.ISO(value.UTC()), "+00:00", "Z", 1)
	case pytime.Date:
		return value.String()
	case *pyjson.Object:
		return plainRow(value)
	case []any:
		kept := make([]any, len(value))
		for i, one := range value {
			kept[i] = plain(one)
		}
		return kept
	}
	return value
}
