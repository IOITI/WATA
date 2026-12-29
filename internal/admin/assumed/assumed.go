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
