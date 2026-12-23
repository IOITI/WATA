// Package catalog describes config.json for the Configuration page: what each of its parameters does, which services read it
// and must start again for a change to apply, what else it changes, and whether the page may change it. The console reads the
// file through it: as a flat list of parameters, as what changed between two versions of it, and as what a change reaches.
//
// What a value may be is for the checks of the services to say, not for the catalog.
package catalog

import (
	_ "embed"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// Who can change a parameter.
const (
	Editable   = "editable"
	Server     = "server"     // on the server alone: its reason says why, and what to do there
	Credential = "credential" // kept apart from the parameters, and never shown
	Unused     = "unused"     // read by nothing any more
)

// What a change can do.
const (
	Trading = "trading" // to what is bought or sold, when and at what size
	Service = "service" // to how a service runs, what it records or says
	Nothing = "none"
)

// unusedBlock is the one every group ends with when it holds keys that nothing reads.
const unusedBlock = "unused"

// Param is a parameter. A key of a trading rule is at trade.rules[<rule_type>].rule_config.<key>: the services find a rule by
// its type, never by its place in the list.
type Param struct {
	Path, Group, Block, Label string
	Kind                      string // int, number, bool, text, enum, time, timezone, dates, map, rows, strings, numbers, rule, json or secret
	Access, Risk              string
	Readers, Consumers        []string // the services, and what is no service: a page, a run, an export
	Default                   any
	least, most               any // an int64 or a float64, nil for no bound
}

// Of is a service of WATA: its id, which its health has too, its name and its container.
type Of struct{ ID, Name, Container string }

// block is some parameters of a group that go together, under one heading of its page.
type block struct {
	group, id string
	paths     []string // each a parameter's, or the start of those it holds, up to a dot or a bracket
}

func (b *block) holds(path string) bool {
	return slices.ContainsFunc(b.paths, func(start string) bool {
		rest, starts := strings.CutPrefix(path, start)
		return starts && (rest == "" || rest[0] == '.' || rest[0] == '[')
	})
}

type catalog struct {
	object    *pyjson.Object // as the page is given it
	params    []*Param
	paths     []string
	at        map[string]*Param
	blocks    []block
	services  []Of
	consumers []string
}

//go:embed catalog.json
var written []byte

// read is the catalog, read once. The file leaves out what is at its usual value.
var read = sync.OnceValue(func() *catalog {
	value, err := pyjson.Unmarshal(written)
	if err != nil {
		panic("catalog.json: " + err.Error())
	}
	return made(value.(*pyjson.Object))
})

// field is one of an entry's, with its usual value.
type field struct {
	name  string
	usual any
}

var none = []any{}

var (
	ofService  = []field{{"id", nil}, {"name", nil}, {"container", nil}, {"profile", nil}}
	ofConsumer = []field{{"id", nil}, {"name", nil}, {"live", true}}
	ofGroup    = []field{{"id", nil}, {"title", nil}, {"summary", nil}, {"section", "Operations"}}
	ofBlock    = []field{{"group", nil}, {"id", nil}, {"title", nil}, {"paths", none}, {"summary", ""}}
	ofColumn   = []field{
		{"key", nil}, {"label", nil}, {"kind", nil}, {"help", ""}, {"unit", nil}, {"minimum", nil}, {"maximum", nil}, {"choices", none},
		{"optional", false},
	}
	ofParam = []field{
		{"path", nil}, {"group", nil}, {"label", nil}, {"kind", nil}, {"help", nil}, {"access", Editable}, {"reason", nil}, {"how", nil},
		{"readers", none}, {"consumers", none}, {"risk", Service}, {"effects", none}, {"related", none}, {"caveats", none},
		{"also_needs", none}, {"unit", nil}, {"minimum", nil}, {"maximum", nil}, {"choices", none}, {"optional", false}, {"default", nil},
		{"columns", none}, {"key_label", nil}, {"value_label", nil}, {"rule_default", nil}, {"block", nil},
	}
)

// whole gives each entry of a list with all of its fields.
func whole(list any, fields []field) []*pyjson.Object {
	entries := list.([]any)
	all := make([]*pyjson.Object, len(entries))
	for i, one := range entries {
		entry := one.(*pyjson.Object)
		all[i] = &pyjson.Object{}
		for _, field := range fields {
			value := field.usual
			if entry.Has(field.name) {
				value = entry.Get(field.name)
			}
			all[i].Set(field.name, value)
		}
	}
	return all
}

func made(file *pyjson.Object) *catalog {
	c := &catalog{at: map[string]*Param{}}
	services, consumers := whole(file.Get("services"), ofService), whole(file.Get("consumers"), ofConsumer)
	for _, one := range services {
		c.services = append(c.services, Of{text(one, "id"), text(one, "name"), text(one, "container")})
	}
	for _, one := range consumers {
		c.consumers = append(c.consumers, text(one, "id"))
	}
	groups, blocks, params := whole(file.Get("groups"), ofGroup), whole(file.Get("blocks"), ofBlock), whole(file.Get("params"), ofParam)
	for _, one := range blocks {
		c.blocks = append(c.blocks, block{text(one, "group"), text(one, "id"), texts(one, "paths")})
	}
	unused := map[string]bool{}
	for _, one := range params {
		if text(one, "access") == Unused {
			unused[text(one, "group")] = true
		}
	}
	for _, group := range groups {
		if unused[text(group, "id")] {
			blocks = append(blocks, pyjson.Obj(
				"group", text(group, "id"), "id", unusedBlock, "title", "Read by nothing", "paths", none, "summary",
				"Still in the file, read by no service: left by an earlier WATA. Nothing changes if removed.",
			))
		}
	}
	for _, one := range params {
		one.Set("columns", whole(one.Get("columns"), ofColumn))
		param := &Param{
			Path: text(one, "path"), Group: text(one, "group"), Label: text(one, "label"), Kind: text(one, "kind"), Access: text(one, "access"),
			Risk: text(one, "risk"), Readers: texts(one, "readers"), Consumers: texts(one, "consumers"), Default: one.Get("default"),
			least: one.Get("minimum"), most: one.Get("maximum"),
		}
		if param.Access == Unused {
			param.Block = unusedBlock
		} else {
			param.Block = c.blockOf(param.Group, param.Path)
		}
		if param.Block != "" {
			one.Set("block", param.Block)
		}
		c.params, c.paths, c.at[param.Path] = append(c.params, param), append(c.paths, param.Path), param
	}
	c.object = pyjson.Obj(
		"services", services, "consumers", consumers, "sections", file.Get("sections"), "groups", groups, "blocks", blocks, "params", params,
	)
	return c
}

// blockOf is the first block of a group that holds a path, "" for none.
func (c *catalog) blockOf(group, path string) string {
	for i := range c.blocks {
		if c.blocks[i].group == group && c.blocks[i].holds(path) {
			return c.blocks[i].id
		}
	}
	return ""
}

func text(entry *pyjson.Object, field string) string {
	said, _ := entry.Get(field).(string)
	return said
}

func texts(entry *pyjson.Object, field string) []string {
	list := entry.Get(field).([]any)
	all := make([]string, len(list))
	for i, one := range list {
		all[i] = one.(string)
	}
	return all
}

// Object is the whole catalog, as the Configuration page is given it. It never changes.
func Object() *pyjson.Object { return read().object }

// Params are the parameters, in the order of their pages.
func Params() []*Param { return read().params }

// Services are those that read the configuration, in the order the page names them.
func Services() []Of { return read().services }

// tradingRules is where they are, a list.
const tradingRules = "trade.rules"

// Lookup is the parameter at a path, nil for none; the name of a rule is one, whichever the rule.
func Lookup(path string) *Param {
	c := read()
	param := c.at[path]
	if param == nil && strings.HasPrefix(path, tradingRules+"[") && strings.HasSuffix(path, "].rule_name") {
		param = c.at[tradingRules+"[*].rule_name"]
	}
	return param
}

// OutOfBounds says why the configuration would refuse a value of a parameter, by the catalog's own bounds, which may be
// narrower than a backtest's; "" when it would take it.
func (p *Param) OutOfBounds(value any) string {
	number, is := pyjson.Number(value)
	if !is {
		return ""
	}
	if p.Kind == "int" && number != math.Trunc(number) {
		return "a whole number in config.json"
	}
	least, from := pyjson.Number(p.least)
	most, to := pyjson.Number(p.most)
	if (!from || number >= least) && (!to || number <= most) {
		return ""
	}
	var bounds []string
	if from {
		bounds = append(bounds, "from "+pynum.General(least, 6))
	}
	if to {
		bounds = append(bounds, "up to "+pynum.General(most, 6))
	}
	return strings.Join(bounds, " ") + " in config.json"
}

// Bounds are the least and the most a parameter may be, when it has both.
func (p *Param) Bounds() (least, most float64, both bool) {
	least, from := pyjson.Number(p.least)
	most, to := pyjson.Number(p.most)
	return least, most, from && to
}

// Link leads to where a parameter is set: its group and its path, from which the page makes the address. With whole, to the
// heading of its block, which the page shows even while the rule that the parameter belongs to is not in the configuration.
// Nil for a path that is none.
func Link(path string, whole bool) *pyjson.Object {
	param := Lookup(path)
	if param == nil {
		return nil
	}
	at := pyjson.Obj("group", param.Group, "path", param.Path)
	if whole {
		if block := read().blockOf(param.Group, path); block != "" {
			at.Set("block", block)
		}
	}
	return pyjson.Obj("config", at)
}
