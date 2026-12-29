// Package assumed names what a run rests on that nobody recorded. The pages, Claude's tools and the AI agent say it in the
// same words.
package assumed

import "github.com/IOITI/wata/internal/pyjson"

// Model is something worked out and not recorded: a name, and a sentence that says what it would take to know.
type Model struct{ ID, Name, Said string }

// BarsUnderData are bars so small that the ten-second rows they are built from hold several of them.
var BarsUnderData = Model{
	"bars_under_data", "Bars under the data's resolution",
	"More than half of these bars end in the same ten seconds as another: the order of the prices inside those ten seconds is " +
		"not recorded, so their bars are a guess. They can be read, not kept, until bars are built from every quote.",
}

// LimitFill is a purchase with a limit: WATA has never sent one.
var LimitFill = Model{
	"limit_fill", "A limit order's fill",
	"WATA has never sent Saxo an order with a limit on a turbo, so how one is filled is not known. Here it is filled when a market " +
		"order would have paid no more than the limit: at once, or at a later quote recorded while it waited.",
}

// MadeUpTurbos are the turbos of a run on days that nobody recorded.
var MadeUpTurbos = Model{
	"made_up_turbos", "Made-up turbos",
	"One of its members was read on turbos made up from the index, not on those that were recorded.",
}

// SharedLimit is a day limit put on several runs that each ran without it.
var SharedLimit = Model{
	"shared_limit", "One day limit for all of them",
	"Each member ran alone, with its own limits. Here the trades opened after the account's day reached the shared limit are left " +
		"out, and nothing else moves: the sizes, and the signals each would then have taken, are not made again.",
}

// Object is the model as a page and a tool have it.
func (m Model) Object() *pyjson.Object { return pyjson.Obj("id", m.ID, "name", m.Name, "said", m.Said) }

// Objects are several of them, an empty list for none.
func Objects(models ...Model) []*pyjson.Object {
	found := make([]*pyjson.Object, len(models))
	for i, model := range models {
		found[i] = model.Object()
	}
	return found
}
