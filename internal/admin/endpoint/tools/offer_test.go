package tools

import (
	"testing"

	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/pyjson"
)

func TestTheServerSaysWhatItIs(t *testing.T) {
	offer := Offer()
	if offer.Name != "wata" || offer.Title == "" || len(offer.Instructions) < 1000 {
		t.Errorf("the server is %q, %q, and says %d characters of itself", offer.Name, offer.Title, len(offer.Instructions))
	}
	for _, prompt := range offer.Prompts {
		if prompt.Name == "" || prompt.Title == "" || prompt.Description == "" || prompt.Text == "" {
			t.Errorf("the prompt %q lacks something", prompt.Name)
		}
	}
	if len(offer.Prompts) == 0 {
		t.Error("the server offers no prompt")
	}
}

// As the wire has a tool: its keys and its annotations' in the order of their names, its schema as it is written.
func TestAToolIsListedAsTheWireHasIt(t *testing.T) {
	tool, err := pyjson.UnmarshalString(`{"name": "one", "title": "One", "inputSchema": {"type": "object", "properties": {}}, "annotations": {"title": "One", "readOnlyHint": true}, "description": "A tool."}`)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"annotations":{"readOnlyHint":true,"title":"One"},"description":"A tool.","inputSchema":{"type":"object","properties":{}},"name":"one","title":"One"}`
	if got := string(pyjson.MustMarshal(onTheWire(tool.(*pyjson.Object)), pyjson.Style{Compact: true})); got != want {
		t.Errorf("a tool is written\n%s, not\n%s", got, want)
	}
}

// Every tool listed has its function, and no function is of a tool that is not listed.
func TestEveryListedToolHasItsFunction(t *testing.T) {
	server := NewServer(&Research{}, &endpoint.Runner{})
	listed := map[string]bool{}
	for _, tool := range Offer().Tools {
		name := tool.Text("name")
		listed[name] = true
		if _, has := server.tools[name]; !has {
			t.Errorf("the tool %s has no function", name)
		}
	}
	for name := range server.tools {
		if !listed[name] {
			t.Errorf("the function %s is of no listed tool", name)
		}
	}
}
