package tools

import (
	"bytes"
	_ "embed" // the definitions are a file
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
)

// The agent's own definitions, taken from the Python as they are (conformance/reference/agenttools.py): never written
// again by hand, since they hash into each conversation.
//
//go:embed testdata/python/pieces.jsonl
var pieces []byte

// kit is what the definitions are made of.
type kit struct {
	agentTools, memoryReads                []string
	dropped                                map[string][]string
	descriptions                           *pyjson.Object
	own, memory, ops, luxalgo              []*pyjson.Object
	action, chart, verdict, describeScript *pyjson.Object
}

func readKit() (*kit, error) {
	var kept struct {
		JSON string `json:"json"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(pieces), &kept); err != nil {
		return nil, err
	}
	read, err := pyjson.UnmarshalString(kept.JSON)
	if err != nil {
		return nil, err
	}
	all, is := read.(*pyjson.Object)
	if !is {
		return nil, fmt.Errorf("the definitions kept are no object")
	}
	texts := func(values []any) []string {
		found := make([]string, len(values))
		for i, one := range values {
			found[i], _ = one.(string)
		}
		return found
	}
	k := &kit{
		agentTools: texts(all.List("agent_tools")), memoryReads: texts(all.List("memory_reads")),
		dropped: map[string][]string{}, descriptions: all.In("descriptions"),
		own: all.Objects("own"), memory: all.Objects("memory"), ops: all.Objects("ops"), luxalgo: all.Objects("luxalgo"),
		action: all.In("action"), chart: all.In("chart"), verdict: all.In("verdict"), describeScript: all.In("describe"),
	}
	for name := range all.In("dropped").Keys() {
		k.dropped[name] = texts(all.In("dropped").List(name))
	}
	return k, nil
}

// offered is a tool of the endpoint as the agent is given it: without the arguments that are Claude Code's.
func (k *kit) offered(tool *pyjson.Object) *pyjson.Object {
	name := tool.Text("name")
	schema := tool.In("inputSchema").Clone()
	if dropped := k.dropped[name]; len(dropped) > 0 {
		properties := schema.In("properties").Clone()
		for _, argument := range dropped {
			properties.Delete(argument)
		}
		if schema.Has("properties") {
			schema.Set("properties", properties)
		}
		if schema.Has("required") {
			schema.Set("required", slices.DeleteFunc(slices.Clone(schema.List("required")), func(one any) bool {
				text, _ := one.(string)
				return slices.Contains(dropped, text)
			}))
		}
	}
	schema.Delete("title")
	description := tool.Text("description")
	if description == "" {
		description = name
	}
	if k.descriptions.Has(name) {
		description = k.descriptions.Text(name)
	}
	return pyjson.Obj("name", name, "description", description, "input_schema", schema)
}

// studies are the Pine studies, which run one at a time on the server, whoever asks: never two of them at once. A shadow
// rule saved is run on its history first.
var studies = strings.Fields("pine_check pine_rule_check pine_run pine_signals pine_compare pine_save chart_view rule_shadow_save")
