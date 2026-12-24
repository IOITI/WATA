// Package tools is what Claude's endpoint offers: the Python's tools (src/admin/mcp_server/tools), their list as that
// server writes it, and what each does.
package tools

import (
	_ "embed"
	"sync"

	"github.com/IOITI/wata/internal/admin/endpoint/protocol"
	"github.com/IOITI/wata/internal/pyjson"
)

// offer.json is the server's list of tools, its instructions and its prompt, as the Python writes them: made again by
// conformance/reference/endpoint.py, and held to it by a test. A tool's description and schema are part of what an AI
// agent's conversation was begun with, so they are copied and never written again.
//
//go:embed offer.json
var offerText []byte

// Offered is what the server says of itself and of its tools.
type Offered struct {
	Name, Title, Instructions string
	Prompts                   []protocol.Prompt
	Tools                     []*pyjson.Object // each as it is listed, in the order they are listed
}

// Offer reads it. What it gives is shared: nothing of it may be changed.
var Offer = sync.OnceValue(func() *Offered {
	read, err := pyjson.Unmarshal(offerText)
	if err != nil {
		panic("tools: offer.json is no JSON: " + err.Error()) // the file is built in
	}
	o := read.(*pyjson.Object)
	offered := &Offered{Name: o.Text("name"), Title: o.Text("title"), Instructions: o.Text("instructions"), Tools: o.Objects("tools")}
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
