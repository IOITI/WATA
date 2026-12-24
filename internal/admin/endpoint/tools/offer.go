// Package tools is what Claude's endpoint offers: the Python's tools (src/admin/mcp_server/tools), their list as that
// server writes it, and what each does.
package tools

import (
	_ "embed"
	"slices"
	"sync"

	"github.com/IOITI/wata/internal/admin/endpoint/protocol"
	"github.com/IOITI/wata/internal/admin/toolbox"
	"github.com/IOITI/wata/internal/pyjson"
)

// offer.json is what the server says of itself, its instructions and its prompt, as the Python writes them: made again by
// conformance/reference/endpoint.py, and held to it by a test. The list of its tools is package toolbox's, which the AI
// agent reads too.
//
//go:embed offer.json
var offerText []byte

// Offered is what the server says of itself and of its tools.
type Offered struct {
	Name, Title, Instructions string
	Prompts                   []protocol.Prompt
	Tools                     []*pyjson.Object // each as it is listed, in the order they are listed
}

// onTheWire is a tool as tools/list writes it: its own keys and its annotations' in the order of their names, its
// schema as the server holds it.
func onTheWire(tool *pyjson.Object) *pyjson.Object {
	byName := func(object *pyjson.Object) *pyjson.Object {
		ordered := &pyjson.Object{}
		for _, key := range slices.Sorted(object.Keys()) {
			ordered.Set(key, object.Get(key))
		}
		return ordered
	}
	written := byName(tool)
	if annotations := written.In("annotations"); annotations != nil {
		written.Set("annotations", byName(annotations))
	}
	return written
}

// Offer reads it. What it gives is shared: nothing of it may be changed.
var Offer = sync.OnceValue(func() *Offered {
	read, err := pyjson.Unmarshal(offerText)
	if err != nil {
		panic("tools: offer.json is no JSON: " + err.Error()) // the file is built in
	}
	o := read.(*pyjson.Object)
	offered := &Offered{Name: o.Text("name"), Title: o.Text("title"), Instructions: o.Text("instructions")}
	listed, err := toolbox.Listed()
	if err != nil {
		panic("tools: the list of tools does not read: " + err.Error()) // the file is built in
	}
	for _, one := range listed {
		offered.Tools = append(offered.Tools, onTheWire(one))
	}
	for _, one := range o.Objects("prompts") {
		offered.Prompts = append(offered.Prompts, protocol.Prompt{
			Name: one.Text("name"), Title: one.Text("title"), Description: one.Text("description"), Text: one.Text("text"),
		})
	}
	return offered
})

// List is the tools as tools/list writes them.
func (o *Offered) List() []any {
	list := make([]any, len(o.Tools))
	for i, one := range o.Tools {
		list[i] = one
	}
	return list
}

// Tool is one of them by its name, nil for none.
func (o *Offered) Tool(name string) *pyjson.Object {
	for _, one := range o.Tools {
		if one.Text("name") == name {
			return one
		}
	}
	return nil
}
