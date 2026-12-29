package backtests

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/backtest"
	"github.com/IOITI/wata/internal/backtest/calibration"
	"github.com/IOITI/wata/internal/backtest/settings"
	"github.com/IOITI/wata/internal/backtest/simulated"
	"github.com/IOITI/wata/internal/backtest/sweep"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// What a run replays: a Pine script's alerts, the signals WATA received, or those a rule raised live.
const (
	pineSource    = "pine"
	journalSource = "journal"
	raisedSource  = "ta_signals"
)

// The turbos a run trades: those that were recorded, or turbos made up from an index.
const (
	recorded = "recorded"
	modelled = "modelled"
)

// replayRule is the id of the rule that a Pine script runs as in a run.
const replayRule = "replay00000a"

// NoEntrySignal refuses a replay of the signals WATA received over days that had none of entry.
const NoEntrySignal = "WATA received no signal of entry in that period"

// signalDelay is how many seconds after its bar closed a signal reaches the trader: a script's has the engine's time to
// go through, the others have had it already.
func signalDelay(source string) pynum.Number {
	if source == pineSource {
		return pynum.Real(3)
	}
	return pynum.Real(0.5)
}

// By is who asked for a run through an agent, and for what. Its zero value is the operator.
type By struct {
	Maker      string // "claude"
	Through    string // the name of a token of the MCP endpoint, or "agent:<conversation>" for the admin's AI agent
	Experiment string
	LockBox    *pyjson.Object
}

// on writes it in a request, after what is there. The operator is not said.
func (b *By) on(request *pyjson.Object) *pyjson.Object {
	for _, one := range []struct{ key, value string }{
		{"made_by", b.Maker}, {"made_via", b.Through}, {"experiment", b.Experiment},
	} {
		if one.value != "" {
			request.Set(one.key, one.value)
		}
	}
	if b.LockBox != nil {
		request.Set("lockbox", b.LockBox)
	}
	return request
}

// Orders are WATA's own measured over some days, which a run on measured fills draws its own from.
type Orders struct {
	From, To pytime.Date
	Samples  simulated.Samples
}

func (o *Orders) object() *pyjson.Object {
	return pyjson.Obj("from", o.From.String(), "to", o.To.String(), "samples", calibration.Object(o.Samples))
}

// missing says what there are too few of them to draw from, under these settings.
func (o *Orders) missing(s *settings.Settings) []string {
	var samples simulated.Samples
	if o != nil {
		samples = o.Samples
	}
	return samples.Missing(simulated.PricedAtFill(s, samples))
}

// Given is what was read for a run before it is asked for, and who asks.
type Given struct {
	Signals   []*pyjson.Object // those WATA received, or those the rule raised, for the runs of them
	Positions []*pyjson.Object // WATA's own of the same days, to set the run beside; nil when they are not known
	Orders    *Orders
	Capital   *float64 // the account it starts with, unless its changes say another; nil for the backtests' own
	By        By
}

// draft is a run that was asked for, as its folder is about to be written.
type draft struct {
	request  *pyjson.Object
	settings *pyjson.Object // settings.json
	sources  []pinned
	// What it is made with besides, each nil when there is none: the measure its turbos are made up from, WATA's orders
	// that its fills are drawn from, the signals it replays, those WATA received or those a rule raised, WATA's positions
	// of its days, and the trades of the run that a model check sets beside its own.
	model, orders, journal, raised, positions, trades any
	// from is the run it is made from, "" for none: its sources are copied, and with whole, what is nil here too.
	from  folder
	whole bool
}

// pinned is a version of a script with its source, as a run keeps it.
type pinned struct {
	pin  pine.Pin
	text string
}

// Create asks for a run, or for a sweep: checked, written in its folder, and put in the line. It gives the run.
func (r *Runs) Create(body *pyjson.Object, given Given) (*pyjson.Object, error) {
	r.changing.Lock()
	defer r.changing.Unlock()
	if err := r.checkRoom(); err != nil {
		return nil, err
	}
	run, err := r.check(body, &given)
	if err != nil {
		return nil, err
	}
	given.By.on(run.request)
	made, err := r.queue(run)
	if err != nil {
		return nil, err
	}
	if paper := run.request.In("paper"); paper != nil {
		err = r.indexPaper(paper, made.Text("id"))
	}
	return made, err
}

// check reads what is asked for: the run it makes, or why it is refused.
func (r *Runs) check(body *pyjson.Object, given *Given) (*draft, error) {
	if body == nil {
		return nil, refuse.Invalidf("A backtest is asked for with its source, period and settings")
	}
	first, last, err := checkPeriod(body)
	if err != nil {
		return nil, err
	}
	turbos, model, err := r.checkTurbos(body.Get("turbos"))
	if err != nil {
		return nil, err
	}
	if limit := r.limitOf(turbos); last.Sub(first) >= limit {
		return nil, refuse.Invalidf("A period of %d days at most", limit)
	}
	live, err := r.Live(given.Capital)
	if err != nil {
		return nil, err
	}
	if first.After(r.today()) {
		return nil, refuse.Invalidf("Nothing was recorded in the future")
	}
	indice, _ := body.Get("indice").(string)
	if !slices.Contains(live.Indices, indice) {
		return nil, refuse.Invalidf("The indice is one the trader takes: %s", cmp.Or(strings.Join(live.Indices, ", "), "none"))
	}
	if model != nil && model.Get("indice") != indice {
		return nil, refuse.Invalidf("The turbos were measured for %s, not %s", pytext.Str(model.Get("indice")), indice)
	}
	kind := body.In("source").Text("kind")
	replayed, err := r.checkSource(body, kind, indice, given)
	if err != nil {
		return nil, err
	}
	trading, changes, err := checkChanges(body.Get("changes"), live, kind)
	if err != nil {
		return nil, err
	}
	trials, entries, err := checkTrials(body, &trading, kind)
	if err != nil {
		return nil, err
	}
	if err := checkOwnRules(&trading, body.In("changes"), trials); err != nil {
		return nil, err
	}
	name, err := checkText(body.Get("name"), "The name", LongestName, false)
	if err != nil {
		return nil, err
	}
	tags, err := tagsOf(body.Get("tags"))
	if err != nil {
		return nil, err
	}
	what := "run"
	if pyjson.Truthy(trials) {
		what = "sweep"
	}
	run := replayed.draft
	run.request = pyjson.Obj(
		"format", 1, "kind", what, "name", cmp.Or(name, replayed.name), "tags", tags,
		"from", first.String(), "to", last.String(), "indice", indice, "source", replayed.source, "chart", replayed.chart,
		"changes", changes.Kept, "baseline", entries, "sweep", trials, "turbos", turbos, "asked_at", r.stamp(),
	)
	if err := checkPaper(body.Get("paper"), run.request); err != nil {
		return nil, err
	}
	run.settings = pyjson.Obj("settings", trading.Object(), "changed", changes.Kept, "live_before", changes.Before)
	if model != nil {
		// The measure a run is made with goes with it: a later one does not change what it found.
		run.model = model
	}
	if drawsFills(run.request, &trading) {
		if short := given.Orders.missing(&trading); len(short) > 0 {
			return nil, refuse.NotPossiblef("A run on measured fills draws each order from WATA's own, and too few were measured "+
				"in the last months (%s; 10 of each at least): use fixed fills", strings.Join(short, ", "))
		}
		run.orders = given.Orders.object()
	}
	return &run, nil
}

func checkPeriod(body *pyjson.Object) (first, last pytime.Date, err error) {
	if first, err = checkDay(body.Get("from"), "The first day"); err != nil {
		return first, last, err
	}
	if last, err = checkDay(body.Get("to"), "The last day"); err != nil {
		return first, last, err
	}
	return first, last, checkOrder(first, last)
}

func checkOrder(first, last pytime.Date) error {
	if last.Before(first) {
		return refuse.Invalidf("The period ends before it starts")
	}
	return nil
}

func checkDay(given any, what string) (pytime.Date, error) {
	text, is := given.(string)
	day, err := pytime.ParseDate(text)
	if !is || err != nil {
		return day, refuse.Invalidf("%s is a day, YYYY-MM-DD", what)
	}
	return day, nil
}

// limitOf is how many days a run on these turbos may have.
func (r *Runs) limitOf(turbos string) int {
	if turbos == modelled {
		return r.LongestModelled()
	}
	return r.Longest
}

// checkTurbos reads which turbos a run trades, with the measure that those made up are made of.
func (r *Runs) checkTurbos(given any) (turbos string, model *pyjson.Object, err error) {
	if !pyjson.Truthy(given) {
		return recorded, nil, nil
	}
	switch given {
	case recorded:
		return recorded, nil, nil
	case modelled:
		model, err = r.model()
		return modelled, model, err
	}
	return "", nil, refuse.Invalidf("The turbos are the recorded ones or made up from the index")
}

// replayed is what the signals of a run make of it: what its request says of them, the asset and the bars its days are
// drawn on, and a name for it.
type replayed struct {
	draft
	source, chart *pyjson.Object
	name          string
}

func (r *Runs) checkSource(body *pyjson.Object, kind, indice string, given *Given) (*replayed, error) {
	source := body.In("source")
	switch kind {
	case pineSource:
		return r.checkPine(source, indice)
	case raisedSource:
		rule := source.In("rule")
		if !pyjson.Truthy(rule.Get("id")) {
			return nil, refuse.Invalidf("The signals a rule raised are named by the rule")
		}
		named, err := ruleNamed(rule)
		if err != nil {
			return nil, err
		}
		chart, err := checkChart(body.Get("chart"))
		if err != nil {
			return nil, err
		}
		rows := keptRows(given.Signals)
		return &replayed{
			draft: draft{raised: rows}, source: raisedBy(named, rows), chart: chart,
			name: "Paper: " + cmp.Or(named.Text("name"), named.Text("id")),
		}, nil
	case journalSource:
		said, err := receivedBy(given.Signals)
		if err != nil {
			return nil, err
		}
		chart, err := checkChart(body.Get("chart"))
		if err != nil {
			return nil, err
		}
		run := &replayed{draft: draft{journal: keptRows(given.Signals)}, source: said, chart: chart, name: "Signals WATA received"}
		if given.Positions != nil {
			run.positions = keptRows(given.Positions)
		}
		return run, nil
	}
	return nil, refuse.Invalidf("The signals are a Pine script's, those WATA received, or those a rule raised")
}

// ruleNamed is how a request names the rule that raised its signals, or that a script was taken from.
func ruleNamed(rule *pyjson.Object) (*pyjson.Object, error) {
	name, err := checkText(rule.Get("name"), "The rule's name", 80, false)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("id", pytext.Head(pytext.Str(rule.Get("id")), 12), "name", name), nil
}

// receivedBy is what a replay of the signals WATA received says of them. One of no entry is refused.
func receivedBy(signals []*pyjson.Object) (*pyjson.Object, error) {
	entries := 0
	for _, signal := range signals {
		if entersOn(signal) {
			entries++
		}
	}
	if entries == 0 {
		return nil, refuse.NotPossiblef(NoEntrySignal)
	}
	return pyjson.Obj("kind", journalSource, "signals", len(signals), "entries", entries), nil
}

// entersOn says whether a signal asks for a position.
func entersOn(signal *pyjson.Object) bool {
	action := signal.Get("action")
	return action == "long" || action == "short"
}

// raisedBy is what a run of the signals a rule raised says of them, with the versions of its script that raised them: a
// rule changed meanwhile has several.
func raisedBy(rule any, signals []*pyjson.Object) *pyjson.Object {
	said := pyjson.Obj("kind", raisedSource, "signals", len(signals), "rule", rule)
	var versions []int64
	for _, signal := range signals {
		if version, is := pyjson.Whole(signal.Get("script_version")); is && !slices.Contains(versions, version) {
			versions = append(versions, version)
		}
	}
	if len(versions) > 0 {
		slices.Sort(versions)
		all := make([]any, len(versions))
		for i, version := range versions {
			all[i] = version
		}
		said.Set("versions", all)
	}
	return said
}

// checkPine reads a run of a Pine script: the rule it runs as, and the sources to keep with it.
func (r *Runs) checkPine(source *pyjson.Object, indice string) (*replayed, error) {
	script := source.In("script")
	if script == nil {
		return nil, refuse.Invalidf("A Pine run names one of the scripts and its version")
	}
	version, _ := pyjson.Whole(script.Get("version"))
	rules := pine.NewRules(r.Scripts)
	pin, libraries, err := rules.Pin(script.Text("id"), int(version))
	if err != nil {
		return nil, refused(err)
	}
	of, err := r.Scripts.Script(pin.ID)
	if err != nil {
		return nil, refused(err)
	}
	asset, err := checkAsset(source.Get("asset"))
	if err != nil {
		return nil, err
	}
	bars, err := pine.CheckBars(source.Get("bars"))
	if err != nil {
		return nil, refused(err)
	}
	inputs, err := pine.CheckInputs(source.Get("inputs"))
	if err != nil {
		return nil, refused(err)
	}
	alerts, err := pine.CheckAlerts(source.Get("alerts"))
	if err != nil {
		return nil, refused(err)
	}
	side, err := checkSide(source)
	if err != nil {
		return nil, err
	}
	calls := valueOr(source, "alert_calls", string(pine.Ignore))
	if calls != string(pine.Ignore) && calls != string(pine.Message) {
		return nil, refuse.Invalidf("alert() calls are ignored or read as messages")
	}
	plot := source.Get("confidence_plot")
	if !pyjson.Truthy(plot) {
		plot = nil
	}
	if title, is := plot.(string); plot != nil && !is || pytext.Len(title) > 120 {
		return nil, refuse.Invalidf("The confidence plot is named by its title")
	}
	rule := pyjson.Obj(
		"id", replayRule, "name", of.Name, "asset", asset, "side", side, "bars", bars.Object(),
		"script", pin.Object(), "libraries", objects(libraries), "inputs", objects(inputs), "alerts", objects(alerts),
		"alert_calls", calls, "confidence_plot", plot, "indice", indice, "mode", "shadow",
	)
	runs := pine.ReadRule(rule)
	if err := rules.Verify(&runs); err != nil {
		return nil, refused(err)
	}
	run := &replayed{name: fmt.Sprintf("%s on %s", of.Name, asset.Text("key"))}
	for _, one := range append([]pine.Pin{pin}, libraries...) {
		text, err := r.Scripts.Source(one.ID, one.Version)
		if err != nil {
			return nil, refused(err)
		}
		run.sources = append(run.sources, pinned{one, text})
	}
	if !runs.Acts() {
		return nil, refuse.Invalidf("No alert of the script is made a signal: map one to an action")
	}
	var from any
	if named := source.In("from_rule"); named != nil {
		if from, err = ruleNamed(named); err != nil {
			return nil, err
		}
	}
	run.source = pyjson.Obj("kind", pineSource, "rule", rule, "from_rule", from)
	run.chart = pyjson.Obj("asset", asset, "side", side, "bars", bars.Object())
	return run, nil
}

// refused makes the refusal of a script or of a rule the request's.
func refused(err error) error {
	if errors.Is(err, pine.ErrInvalid) || errors.Is(err, pine.ErrNotFound) {
		return &refuse.Error{Kind: refuse.Invalid, Said: err.Error(), Cause: err}
	}
	return err
}

// invalid makes any error the request's.
func invalid(err error) error {
	return &refuse.Error{Kind: refuse.Invalid, Said: err.Error(), Cause: err}
}

// valueOr is what an object has under a key, and else what it is when nothing is said of it.
func valueOr(of *pyjson.Object, key string, otherwise any) any {
	if of.Has(key) {
		return of.Get(key)
	}
	return otherwise
}

func objects[T interface{ Object() *pyjson.Object }](of []T) []any {
	all := make([]any, len(of))
	for i, one := range of {
		all[i] = one.Object()
	}
	return all
}

// The keys of the assets of the Data pages, by provider. One is matched before anything is looked for under it.
var assetKeys = map[string]struct {
	key  *regexp.Regexp
	none string
}{
	pine.Capital:   {regexp.MustCompile(`^[A-Z0-9][A-Z0-9_.]{0,63}$`), "No Capital.com instrument %s"},
	pine.Dukascopy: {regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`), "No Dukascopy history %s"},
	pine.Saxo:      {regexp.MustCompile(`^[1-9][0-9]{0,9}$`), "No recorded instrument %s"},
}

// checkAsset reads the asset a strategy runs on, or a run's days are drawn on.
func checkAsset(given any) (*pyjson.Object, error) {
	asset, _ := given.(*pyjson.Object)
	provider, _ := asset.Get("provider").(string)
	named, known := assetKeys[provider]
	key, is := asset.Get("key").(string)
	if !known || !is {
		return nil, refuse.Invalidf("The asset is one of the Data pages': capital/<epic>, dukascopy/<label> or saxo/<id>")
	}
	if !named.key.MatchString(key) {
		return nil, refuse.Invalidf(named.none, pytext.Repr(key))
	}
	return pyjson.Obj("provider", provider, "key", key), nil
}

func checkSide(of *pyjson.Object) (any, error) {
	side := valueOr(of, "side", "bid")
	if side != "bid" && side != "ask" {
		return nil, refuse.Invalidf("The price side is bid or ask")
	}
	return side, nil
}

func checkChart(asked any) (*pyjson.Object, error) {
	chart, is := asked.(*pyjson.Object)
	if !is {
		return nil, refuse.Invalidf("The run needs the asset its days are drawn on")
	}
	side, err := checkSide(chart)
	if err != nil {
		return nil, err
	}
	bars, err := pine.CheckBars(chart.Get("bars"))
	if err != nil {
		return nil, refused(err)
	}
	asset, err := checkAsset(chart.Get("asset"))
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("asset", asset, "side", side, "bars", bars.Object()), nil
}

// checkChanges reads what a run changes of the live settings.
func checkChanges(asked any, live settings.Settings, source string) (settings.Settings, settings.Changes, error) {
	changes, is := asked.(*pyjson.Object)
	if !is && pyjson.Truthy(asked) {
		return live, settings.Changes{}, refuse.Invalidf("The changes are given by setting name")
	}
	base, _, err := live.With(pyjson.Obj("signal_delay_seconds", signalDelay(source)))
	if err != nil {
		return live, settings.Changes{}, invalid(err)
	}
	trading, kept, err := base.With(changes)
	if err != nil {
		return live, settings.Changes{}, invalid(err)
	}
	return trading, kept, nil
}

// checkTrials reads the settings and the inputs a sweep tries, or the entries at random a run is set beside, null for a
// sweep. A sweep that asks for nothing is a run, and stays in its request as it was given.
func checkTrials(body *pyjson.Object, trading *settings.Settings, source string) (trials, entries any, err error) {
	tried := body.Get("sweep")
	if pyjson.Truthy(tried) {
		trials, err = checkSweep(tried, trading, source)
		return trials, nil, err
	}
	entries, err = checkEntries(body.Get("baseline"))
	return tried, entries, err
}

func checkSweep(given any, trading *settings.Settings, source string) (*pyjson.Object, error) {
	asked, is := given.(*pyjson.Object)
	if !is {
		return nil, refuse.Invalidf("A sweep names its axes")
	}
	var known func(string) bool
	if source == pineSource {
		known = func(string) bool { return true } // PineTS names the inputs in_0, in_1… in their order
	}
	axes, err := sweep.Check(asked.Get("axes"), known)
	if err != nil {
		return nil, invalid(err)
	}
	if err := checkAxes(axes, trading); err != nil {
		return nil, err
	}
	heldOut, is := pyjson.Number(asked.Get("held_out"))
	if !asked.Has("held_out") {
		heldOut, is = sweep.HeldOut, true
	}
	if !is || heldOut < sweep.LeastHeldOut || heldOut > sweep.MostHeldOut {
		return nil, refuse.Invalidf("The days held out are %s to %s of them", pynum.Percent(sweep.LeastHeldOut, 0), pynum.Percent(sweep.MostHeldOut, 0))
	}
	windows, err := checkWindows(asked.Get("walk_forward"))
	if err != nil {
		return nil, err
	}
	before, is := pyjson.Whole(asked.Get("trials_before"))
	if asked.Get("trials_before") != nil && (!is || before < 0 || before > 1_000_000) {
		return nil, refuse.Invalidf("The trials made before is a whole number")
	}
	return pyjson.Obj("axes", objects(axes), "held_out", heldOut, "walk_forward", windows, "trials_before", before), nil
}

// checkAxes tries each value of the axes.
func checkAxes(axes []sweep.Axis, trading *settings.Settings) error {
	for _, axis := range axes {
		for _, value := range axis.Values {
			var err error
			if axis.Kind == sweep.Setting {
				_, _, err = trading.With(pyjson.Obj(axis.Name, value))
			} else {
				_, err = pine.CheckInputs([]any{pyjson.Obj("id", axis.Name, "value", value)})
			}
			if err != nil {
				return invalid(err)
			}
		}
	}
	return nil
}

// checkWindows reads the windows of a walk-forward: days to choose on, then days to judge on. There are none for null.
func checkWindows(given any) (any, error) {
	asked, is := given.(*pyjson.Object)
	if given == nil || is && asked.Len() == 0 {
		return nil, nil
	}
	if !is {
		return nil, refuse.Invalidf("A walk-forward is its days to choose on and its days to judge on")
	}
	windows := &pyjson.Object{}
	for _, one := range []struct{ key, said string }{{"train_days", "train days"}, {"test_days", "test days"}} {
		days, is := pyjson.Whole(asked.Get(one.key))
		if !is || days < 1 || days > longestWindow {
			return nil, refuse.Invalidf("The walk-forward's %s are 1 to %d", one.said, longestWindow)
		}
		windows.Set(one.key, days)
	}
	return windows, nil
}

func checkEntries(given any) (*pyjson.Object, error) {
	asked, is := given.(*pyjson.Object)
	repetitions := valueOr(asked, "repetitions", int64(backtest.Repetitions))
	if times, whole := pyjson.Whole(repetitions); !is && pyjson.Truthy(given) || !whole || times < 0 || times > backtest.MostRepetitions {
		return nil, refuse.Invalidf("0 to %d repetitions with entries at random", backtest.MostRepetitions)
	}
	seed := valueOr(asked, "seed", int64(backtest.Seed))
	if number, is := pyjson.Whole(seed); !is || number < 0 {
		return nil, refuse.Invalidf("The seed of the random entries is a whole number")
	}
	return pyjson.Obj("repetitions", repetitions, "seed", seed), nil
}

// checkPaper reads whether a run is a day on paper, or the report of the days since it began: of the signals a rule raised,
// or of those WATA received under the live settings.
func checkPaper(asked any, request *pyjson.Object) error {
	if asked == nil {
		return nil
	}
	owner := ""
	switch source := request.In("source"); source.Get("kind") {
	case raisedSource:
		owner = source.In("rule").Text("id")
	case journalSource:
		owner = LivePaper
	}
	paper, _ := asked.(*pyjson.Object)
	day := request.Get("from")
	switch {
	case owner == "" || paper.Get("rule") != owner:
	case paper.Get("report") == true:
		request.Set("paper", pyjson.Obj("rule", owner, "report", true))
		return nil
	case paper.Get("day") == day && day == request.Get("to"):
		request.Set("paper", pyjson.Obj("rule", owner, "day", day))
		return nil
	}
	return refuse.Invalidf("A paper run is one day of the signals one rule raised, or of those WATA received")
}

// drawsFills says whether a run, or a combination of its sweep, draws its fills from WATA's own orders.
func drawsFills(request *pyjson.Object, s *settings.Settings) bool {
	return s.Execution == settings.Measured || triesMeasured(request)
}

// triesMeasured says whether a combination of a sweep draws its fills from WATA's own orders.
func triesMeasured(request *pyjson.Object) bool {
	return slices.ContainsFunc(request.In("sweep").Objects("axes"), func(axis *pyjson.Object) bool {
		return axis.Get("name") == "execution" && slices.Contains(axis.List("values"), any(settings.Measured))
	})
}

// checkText reads a text of a request, without the blanks around it.
func checkText(given any, what string, most int, needed bool) (string, error) {
	text, is := given.(string)
	if given != nil && !is {
		return "", refuse.Invalidf("%s is a text", what)
	}
	text = pytext.Strip(text)
	if needed && text == "" {
		return "", refuse.Invalidf("%s is needed", what)
	}
	if pytext.Len(text) > most {
		return "", refuse.Invalidf("%s is %d characters at most", what, most)
	}
	return text, nil
}

func tagsOf(given any) ([]string, error) {
	list, is := given.([]any)
	if given != nil && !is {
		return nil, refuse.Invalidf("Tags are texts")
	}
	tags := make([]string, len(list))
	for i, one := range list {
		if tags[i], is = one.(string); !is {
			return nil, refuse.Invalidf("Tags are texts")
		}
	}
	return checkTags(tags)
}

// checkTags reads the tags of a run: each once, in the order they are given.
func checkTags(given []string) ([]string, error) {
	tags, count, tooLong := []string{}, 0, false
	for _, tag := range given {
		if tag = pytext.Strip(tag); tag == "" {
			continue
		}
		count++
		tooLong = tooLong || pytext.Len(tag) > longestTag
		if !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	if count > mostTags || tooLong {
		return nil, refuse.Invalidf("%d tags at most, of %d characters at most each", mostTags, longestTag)
	}
	return tags, nil
}
