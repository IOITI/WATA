package causes

import "github.com/IOITI/wata/internal/pyjson"

// Test is something to try against a cause: a hypothesis, which an experiment refutes or keeps.
type Test struct {
	ID, Name, Said string
	// Ready says that WATA has it: the others are named for what they will be.
	Ready bool
}

// Object is the test as a page and a tool have it.
func (t Test) Object() *pyjson.Object {
	return pyjson.Obj("id", t.ID, "name", t.Name, "said", t.Said, "ready", t.Ready)
}

var (
	limit = Test{"limit", "Entries with a limit", "Refuse the entry whose price ran away.", false}
	parts = Test{"two_parts", "Exits in two parts", "Sell a first part at a first target, the rest protected.", false}
	exits = Test{"exit_sweep", "A sweep of the exits", "The stop by the target, with days held out.", true}
	sizes = Test{"bar_sizes", "Other bar sizes", "The same run on smaller and larger bars.", false}
	other = Test{"partner", "A partner in a portfolio", "A configuration that made money on those sessions.", false}
	caps  = Test{"caps_off", "The run without the day's caps", "What the entries are worth without the day's target and limits.", true}
)

func setting(id, name, said string) Test { return Test{id, name, said, true} }

// fitting are the tests to start with, by cause. Nothing applies one by itself, and a cause without any is one that says
// nothing to correct.
var fitting = map[string][]Test{
	"late_entry":    {limit},
	"early_exit":    {parts, exits},
	"stop_tight":    {parts, exits},
	"stop_wide":     {parts, exits},
	"whipsaw":       {sizes, other},
	"overtrading":   {sizes, other},
	"against_trend": {sizes, other},
	"streak":        {other},
	"deep_drawdown": {other},
	"one_trade":     {caps},
	"gap":           {setting("hours", "The hours entries are taken in", "A later start leaves the open out.")},
	"release":       {setting("releases", "The window around US releases", "No entry around a release, and what is held sold before it.")},
	"spread":        {setting("max_spread", "The widest spread bought", "Turbos with a wider one are left out.")},
	"knock_out":     {setting("turbo_price", "The price range of the turbos", "A dearer turbo stands further from its knock-out level.")},
	"unpriced":      {setting("availability", "What Saxo quoted", "The recorder's page of what had no quote, and when.")},
	"no_signal":     {setting("script", "The script's own signals", "A day of the rule, drawn with its script.")},
}

// Fitting are the tests that fit a cause, as a page and a tool have them.
func Fitting(cause string) []*pyjson.Object {
	found := []*pyjson.Object{}
	for _, test := range fitting[cause] {
		found = append(found, test.Object())
	}
	return found
}
