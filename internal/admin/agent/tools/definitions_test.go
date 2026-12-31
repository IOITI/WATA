package tools

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/toolbox"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// since are the tools that the Python never had.
var since = []string{"portfolio", "portfolio_save", "propose_portfolio", "docs_search", "docs_read"}

// What each state of the admin offers; the words of the definitions go on.
func TestWhichToolsAStateOffersIsPythons(t *testing.T) {
	reference.Each(t, "definitions", func(c struct {
		State  json.RawMessage `json:"state"`
		Names  []string        `json:"names"`
		Read   []string        `json:"read"`
		Review []string        `json:"review"`
	}) error {
		state, err := pyjson.Unmarshal(c.State)
		if err != nil {
			return err
		}
		flags := state.(*pyjson.Object)
		made, _ := build(t, &world{replies: &pyjson.Object{}}, flags, t.TempDir())
		var names, read, review []string
		for _, one := range made.Definitions() {
			name := one.Text("name")
			if slices.Contains(since, name) {
				continue
			}
			names = append(names, name)
			if made.IsRead(name) {
				read = append(read, name)
			}
			if made.ReviewsMay(name) {
				review = append(review, name)
			}
		}
		switch {
		case !slices.Equal(names, c.Names):
			return fmt.Errorf("%s names\n got %v\nwant %v", c.State, names, c.Names)
		case !slices.Equal(read, c.Read):
			return fmt.Errorf("%s reads\n got %v\nwant %v", c.State, read, c.Read)
		case !slices.Equal(review, c.Review):
			return fmt.Errorf("%s a review may\n got %v\nwant %v", c.State, review, c.Review)
		}
		return nil
	})
}

// A review that only reads may read a portfolio and the documentation: it keeps no portfolio, and proposes none.
func TestAReviewReadsPortfoliosAndKeepsNone(t *testing.T) {
	made, _ := build(t, &world{replies: &pyjson.Object{}}, &pyjson.Object{}, t.TempDir())
	may := map[string]bool{"portfolio": true, "portfolio_save": false, "propose_portfolio": false, "docs_search": true, "docs_read": true}
	for _, one := range made.Definitions() {
		if name := one.Text("name"); slices.Contains(since, name) {
			if made.IsRead(name) != may[name] || made.ReviewsMay(name) != may[name] {
				t.Errorf("%s: read %v, in a review %v", name, made.IsRead(name), made.ReviewsMay(name))
			}
			delete(may, name)
		}
	}
	if len(may) != 0 {
		t.Errorf("not offered: %v", may)
	}
}

// Each tool as the API takes it: the endpoint's without what is Claude Code's alone, in the agent's own words where it has some.
func TestEachDefinitionIsWhole(t *testing.T) {
	flags := &pyjson.Object{}
	for _, flag := range strings.Fields("memory verdicts details actions ops logs trading changes engine release luxalgo known") {
		flags.Set(flag, true)
	}
	made, _ := build(t, &world{replies: &pyjson.Object{}}, flags, t.TempDir())
	given := map[string]*pyjson.Object{}
	for _, one := range made.Definitions() {
		name, schema := one.Text("name"), one.In("input_schema")
		if keys := slices.Collect(one.Keys()); given[name] != nil || !slices.Equal(keys[:3], []string{"name", "description", "input_schema"}) {
			t.Errorf("%s is there twice, or is given as %v", name, keys)
		}
		given[name] = one
		if one.Text("description") == "" || schema.Text("type") != "object" || schema.Has("title") {
			t.Errorf("%s: %q, %v", name, one.Text("description"), slices.Collect(schema.Keys()))
		}
		for _, required := range schema.List("required") {
			if argument, _ := required.(string); !schema.In("properties").Has(argument) {
				t.Errorf("%s requires %v, which it does not describe", name, required)
			}
		}
	}
	agents, err := readKit()
	if err != nil {
		t.Fatal(err)
	}
	endpoints, err := toolbox.Listed()
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range endpoints {
		name := tool.Text("name")
		if !slices.Contains(agents.agentTools, name) {
			if agents.dropped[name] != nil || agents.descriptions.Has(name) {
				t.Errorf("%s is changed for the agent, which is not given it", name)
			}
			continue
		}
		left, all := given[name].In("input_schema").In("properties"), tool.In("inputSchema").In("properties")
		for argument := range all.Keys() {
			if dropped := slices.Contains(agents.dropped[name], argument); dropped == left.Has(argument) {
				t.Errorf("%s: %s is dropped (%v), and given (%v)", name, argument, dropped, left.Has(argument))
			}
		}
		words := tool.Text("description")
		if agents.descriptions.Has(name) {
			words = agents.descriptions.Text(name)
		}
		if given[name].Text("description") != words {
			t.Errorf("%s is described as %q", name, given[name].Text("description"))
		}
	}
}

func TestAnEndpointThatLacksAToolAllowedIsRefused(t *testing.T) {
	_, err := New(Config{})
	if err == nil || err.Error()[:len("The research tools lack status, ")] != "The research tools lack status, " {
		t.Fatal(err)
	}
}
