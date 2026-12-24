package pine

import (
	"cmp"
	"iter"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Mode says what becomes of the signals of a rule.
type Mode string

const (
	Off    Mode = "off"    // the engine does not run it
	Shadow Mode = "shadow" // they are journaled and never sent: a new rule's
	Live   Mode = "live"   // they are journaled, and sent to the trader
)

// Modes are all of them.
var Modes = []Mode{Off, Shadow, Live}

// Action is what an alert of a script becomes.
type Action string

const (
	Ignore  Action = "ignore"
	Long    Action = "long"
	Short   Action = "short"
	Close   Action = "close-position"
	Message Action = "message" // what its message says, which is written as TradingView's alerts are for WATA
)

// Actions are all of them.
var Actions = []Action{Ignore, Long, Short, Close, Message}

// MaxHistoryDays is the longest history a rule's run may begin with.
const MaxHistoryDays = 30

const (
	maxName      = 80
	maxTitle     = 120
	maxInputs    = 200
	maxAlerts    = 100
	maxInputText = 1000
)

var (
	idPattern       = regexp.MustCompile(`^[0-9a-f]{12}\n?$`)
	inputPattern    = regexp.MustCompile(`^in_([0-9]{1,4})\n?$`)
	variablePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,79}\n?$`)
)

// Rule is a signal rule: a version of a script run on the bars of an asset with inputs of its own, and what the alerts of
// the script become.
type Rule struct {
	ID, Name  string
	Asset     Asset
	Side      bars.Side
	Bars      Bars
	Script    Pin
	Libraries []Pin // those the script imports, a library after the ones it imports itself
	Inputs    []Input
	Alerts    []Mapping
	// AlertCalls is what the calls of alert() become, which have no title: they are all ignored, or all read as messages.
	AlertCalls Action
	// ConfidencePlot is the title of the plot whose value is the confidence of an entry; "" for none.
	ConfidencePlot string
	// Indice is WATA's name of the market traded.
	Indice string
	// HistoryDays are the days of bars before each day of the engine; nil for as many as the engine gives any rule.
	HistoryDays *int
	Mode        Mode
	// MadeBy is who made it through an agent; "" for the operator.
	MadeBy string
	// When it was made, changed, put in its mode, and when what it runs last changed ("" when it never did).
	CreatedAt, UpdatedAt, ModeChangedAt, RunChangedAt string
	// Kept is the rule as rules.json has it, whatever more it says, not to be changed; nil for a rule made by the code.
	Kept *pyjson.Object
}

// Pin is the version of a script that a rule runs, as it was when the rule was saved. A library is pinned by its name too.
type Pin struct {
	Name    string
	ID      string
	Version int
	SHA256  string
}

// Input is the value a rule gives to an input of its script: a number, a text, true or false.
type Input struct {
	ID              string // in_0 for the first one the script declares
	Variable, Title string // to be read by people; "" when not known
	Value           any
}

// Mapping is what the alertcondition() of a title becomes.
type Mapping struct {
	Title  string
	Action Action
}

// Object is the asset as rules.json has it.
func (a Asset) Object() *pyjson.Object { return pyjson.Obj("provider", a.Provider, "key", a.Key) }

// Object is the pin as rules.json has it.
func (p Pin) Object() *pyjson.Object {
	object := &pyjson.Object{}
	if p.Name != "" {
		object.Set("name", p.Name)
	}
	return object.Set("id", p.ID).Set("version", p.Version).Set("sha256", p.SHA256)
}

// Object is the input as rules.json has it.
func (i Input) Object() *pyjson.Object {
	return pyjson.Obj("id", i.ID, "var", orNull(i.Variable), "title", orNull(i.Title), "value", i.Value)
}

// Object is the mapping as rules.json has it.
func (m Mapping) Object() *pyjson.Object {
	return pyjson.Obj("title", m.Title, "action", string(m.Action))
}

func orNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func objects[T interface{ Object() *pyjson.Object }](of []T) []any {
	// A list as a file read has it: a rule just saved is read, compared and listed as one read back.
	all := make([]any, len(of))
	for i, one := range of {
		all[i] = one.Object()
	}
	return all
}

// Acts says whether an alert of the rule can become a signal.
func (r *Rule) Acts() bool {
	return r.AlertCalls == Message ||
		slices.ContainsFunc(r.Alerts, func(mapped Mapping) bool { return mapped.Action != Ignore })
}

// Uses says whether the rule runs the script of that id, or pins it as a library.
func (r *Rule) Uses(script string) bool {
	return r.Script.ID == script ||
		slices.ContainsFunc(r.Libraries, func(library Pin) bool { return library.ID == script })
}

// Users are the names of the rules that use a script.
func Users(rules []Rule, script string) []string {
	var names []string
	for _, rule := range rules {
		if rule.Uses(script) {
			names = append(names, rule.Name)
		}
	}
	return names
}

// CheckAsset reads the asset given to a rule: one with live bars in WATA, which are Capital.com's.
func CheckAsset(given any) (Asset, error) {
	object, is := given.(*pyjson.Object)
	if !is {
		return Asset{}, invalid("A rule needs an asset")
	}
	provider, err := oneOf(object.Get("provider"), "The asset's provider", Capital)
	if err != nil {
		return Asset{}, err
	}
	key, _ := object.Get("key").(string)
	if !epicPattern.MatchString(key) {
		return Asset{}, invalid("The asset is named by its Capital.com epic, such as US100")
	}
	return Asset{provider, key}, nil
}

// CheckBars reads the bars given to a rule, a backtest or a replay. A length has one name: 120S is 2.
func CheckBars(given any) (Bars, error) {
	object, is := given.(*pyjson.Object)
	if !is {
		return Bars{}, invalid("A rule needs its bars: of time or range")
	}
	kind, err := oneOf(object.Get("type"), "The bars", TimeBars, RangeBars)
	if err != nil {
		return Bars{}, err
	}
	if kind == TimeBars {
		timeframe, _ := object.Get("timeframe").(string)
		seconds, is := TimeframeSeconds(timeframe)
		if !is {
			return Bars{}, invalid("Bars of time are %d seconds to a day, named as Pine names them: 10S, 45S, 90S, 1, 5, 60", bars.Seconds)
		}
		return Bars{Kind: TimeBars, Timeframe: TimeframeName(seconds)}, nil
	}
	ticks, is := pyjson.Whole(object.Get("ticks"))
	if !is || ticks < 1 || ticks > maxRangeTicks {
		return Bars{}, invalid("Range bars are 1 to %d ticks", maxRangeTicks)
	}
	return Bars{Kind: RangeBars, Ticks: int(ticks)}, nil
}

// CheckHistoryDays reads the days of history given to a rule, nil when it has none of its own.
func CheckHistoryDays(given any) (*int, error) {
	if given == nil {
		return nil, nil
	}
	days, is := pyjson.Whole(given)
	if !is || days < 0 || days > MaxHistoryDays {
		return nil, invalid("A rule's history is 0 to %d days of bars before each day, or the engine's", MaxHistoryDays)
	}
	own := int(days)
	return &own, nil
}

// CheckInputs reads the inputs given to a rule, and puts them in the order the script declares them.
func CheckInputs(given any) ([]Input, error) {
	list, is := given.([]any)
	if given != nil && !is || len(list) > maxInputs {
		return nil, invalid("A rule sets %d inputs at most", maxInputs)
	}
	inputs := make([]Input, 0, len(list))
	for _, one := range list {
		object, is := one.(*pyjson.Object)
		if !is {
			return nil, invalid("An input is an object with its id and value")
		}
		id, _ := object.Get("id").(string)
		if !inputPattern.MatchString(id) {
			return nil, invalid("An input is named by its id in the script, such as in_0")
		}
		if slices.ContainsFunc(inputs, func(before Input) bool { return before.ID == id }) {
			return nil, invalid("The input %s is set twice", id)
		}
		input, err := checkInput(id, object)
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, input)
	}
	slices.SortStableFunc(inputs, func(a, b Input) int { return cmp.Compare(a.place(), b.place()) })
	return inputs, nil
}

func checkInput(id string, given *pyjson.Object) (Input, error) {
	input := Input{ID: id, Value: given.Get("value")}
	if variable := given.Get("var"); variable != nil {
		input.Variable, _ = variable.(string)
		if !variablePattern.MatchString(input.Variable) {
			return Input{}, invalid("The variable of the input %s is not a Pine name", id)
		}
	}
	switch value := input.Value.(type) {
	case string:
		if pytext.Len(value) > maxInputText {
			return Input{}, invalid("The input %s is %d characters at most", id, maxInputText)
		}
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return Input{}, invalid("The input %s is not a number", id)
		}
	default:
		if !pyjson.IsInt(value) {
			return Input{}, invalid("The input %s is a number, a text or true/false", id)
		}
	}
	title := given.Get("title")
	if text, is := title.(string); title == nil || is && pytext.Strip(text) == "" {
		return input, nil
	}
	var err error
	input.Title, err = words(title, "The title of the input "+id, maxTitle)
	return input, err
}

// place is where the script declares it.
func (i Input) place() int {
	place, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(i.ID, "in_")))
	return place
}

// CheckAlerts reads what a rule makes of the alertcondition() calls of its script, by their titles.
func CheckAlerts(given any) ([]Mapping, error) {
	list, is := given.([]any)
	if given != nil && !is || len(list) > maxAlerts {
		return nil, invalid("A rule maps %d alerts at most", maxAlerts)
	}
	alerts := make([]Mapping, 0, len(list))
	for _, one := range list {
		object, is := one.(*pyjson.Object)
		if !is {
			return nil, invalid("An alert is an object with its title and action")
		}
		title, err := checkTitle(object.Get("title"), "An alert")
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(alerts, func(before Mapping) bool { return before.Title == title }) {
			return nil, invalid("The alert %s is mapped twice", pytext.Repr(title))
		}
		action, err := oneOf(object.Get("action"), "The action of "+pytext.Repr(title), Actions...)
		if err != nil {
			return nil, err
		}
		alerts = append(alerts, Mapping{title, action})
	}
	return alerts, nil
}

// checkTitle reads a title the script writes. It is kept as it is: what the script raises is matched to it exactly.
func checkTitle(given any, what string) (string, error) {
	title, _ := given.(string)
	if pytext.Strip(title) == "" || pytext.Len(title) > maxTitle {
		return "", invalid("%s is named by its title in the script, %d characters at most", what, maxTitle)
	}
	return title, nil
}

// WithInputs is the rule with other values for some of its inputs. The others stay as they are.
func (r *Rule) WithInputs(changed ...Input) Rule {
	inputs := slices.DeleteFunc(slices.Clone(r.Inputs), func(input Input) bool {
		return slices.ContainsFunc(changed, func(one Input) bool { return one.ID == input.ID })
	})
	rule := *r
	rule.Inputs = append(inputs, changed...)
	return rule
}

// ReadRule reads a rule as rules.json keeps it, and a run of a backtest. Its store checked it when it was saved: what is not
// as a store writes it is left out.
func ReadRule(object *pyjson.Object) Rule {
	text := func(of *pyjson.Object, key string) string {
		found, _ := of.Get(key).(string)
		return found
	}
	asset, _ := object.Get("asset").(*pyjson.Object)
	shape, _ := object.Get("bars").(*pyjson.Object)
	ticks, _ := pyjson.Whole(shape.Get("ticks"))
	script, _ := object.Get("script").(*pyjson.Object)
	rule := Rule{
		ID: text(object, "id"), Name: text(object, "name"),
		Asset: Asset{text(asset, "provider"), text(asset, "key")},
		Side:  bars.Side(text(object, "side")),
		Bars:  Bars{text(shape, "type"), text(shape, "timeframe"), int(ticks)}, Script: readPin(script),
		AlertCalls: Action(text(object, "alert_calls")), ConfidencePlot: text(object, "confidence_plot"),
		Indice: text(object, "indice"), Mode: Mode(text(object, "mode")), MadeBy: text(object, "made_by"),
		CreatedAt: text(object, "created_at"), UpdatedAt: text(object, "updated_at"),
		ModeChangedAt: text(object, "mode_changed_at"), RunChangedAt: text(object, "run_changed_at"),
		Kept: object,
	}
	for library := range each(object, "libraries") {
		rule.Libraries = append(rule.Libraries, readPin(library))
	}
	for input := range each(object, "inputs") {
		rule.Inputs = append(rule.Inputs, Input{text(input, "id"), text(input, "var"), text(input, "title"), input.Get("value")})
	}
	for mapped := range each(object, "alerts") {
		rule.Alerts = append(rule.Alerts, Mapping{text(mapped, "title"), Action(text(mapped, "action"))})
	}
	if days, is := pyjson.Whole(object.Get("history_days")); is {
		own := int(days)
		rule.HistoryDays = &own
	}
	return rule
}

func readPin(object *pyjson.Object) Pin {
	name, _ := object.Get("name").(string)
	id, _ := object.Get("id").(string)
	version, _ := pyjson.Whole(object.Get("version"))
	sha256, _ := object.Get("sha256").(string)
	return Pin{name, id, int(version), sha256}
}

// each goes through the objects of a list.
func each(object *pyjson.Object, key string) iter.Seq[*pyjson.Object] {
	return func(yield func(*pyjson.Object) bool) {
		list, _ := object.Get(key).([]any)
		for _, one := range list {
			if found, is := one.(*pyjson.Object); is && !yield(found) {
				return
			}
		}
	}
}
