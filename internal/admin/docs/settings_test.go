package docs

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// The pages of the settings are not written by hand: they are what the catalog says of config.json, with the values of the
// example configuration, which is what WATA is installed with.
//
//	WATA_KEEP=1 go test ./internal/admin/docs/
//
// writes them anew.

// settingsPage is one of them: what it says first, and the groups of the catalog it holds.
type settingsPage struct {
	name, title, summary, first string
	groups                      []string
}

const howToRead = "After each name stands its key in `config.json`. **As installed** is the value WATA comes with, or the one it takes when the\n" +
	"file says nothing."

const changedInTheConsole = "Change them in the console, under **Configuration**. There, each one also says what to watch for and which services start\n" +
	"again: see [Change a setting](../operating/day-to-day.md#change-a-setting)."

var settingsPages = []settingsPage{
	{
		"settings-trading", "Settings: trading",
		"What WATA buys, when, how much, and when it sells: each setting, its key, and the value it comes with.",
		changedInTheConsole + "\n\n" + howToRead + " `trade.rules[day_trading]` is the entry of `trade.rules` whose `rule_type` is `day_trading`.",
		[]string{"signals", "sizing", "exits", "day", "hours", "watchlist"},
	},
	{
		"settings-prices", "Settings: prices, signal rules, backtests",
		"How WATA talks to Saxo, records prices, runs your signal rules and makes its backtests and reports: each setting.",
		changedInTheConsole + "\n\n" + howToRead,
		[]string{"saxo", "recorder", "capital", "ta", "backtests", "report"},
	},
	{
		"settings-ai", "Settings: AI and Claude",
		"What the AI agent and Claude may do, and what they may spend: each setting, its key, and the value it comes with.",
		changedInTheConsole + "\n\n" + howToRead,
		[]string{"agent", "claude"},
	},
	{
		"settings-server", "Settings: console and server",
		"What the console may do, and where the services connect, listen and write: each setting, its key, its value.",
		"Most of these are **set on the server**, for the services named: the console shows them and does not change them. Edit\n" +
			"`/app/wata/etc/config.json` there, with the market closed and nothing held, then restart those services from the **System** page.\n" +
			"A mistake in the file keeps a service from starting: see\n" +
			"[A mistake in config.json](../operating/when-something-goes-wrong.md#a-mistake-in-configjson).\n\n" +
			howToRead,
		[]string{"admin", "logs", "infrastructure", "credentials"},
	},
}

// leftFromBefore ends the page that has the last group: the keys that nothing needs any more.
const leftFromBefore = `## Keys left from before

These are still in the file, and a new installation needs none of them: leave them as they come. WATA's logins and secrets are
sealed in its database, see [Where the credentials are](../operating/security.md#where-the-credentials-are).

| Key | What it was |
| --- | --- |
`

func TestThePagesOfTheSettingsAreTheCatalogs(t *testing.T) {
	example, err := pyjson.UnmarshalString(reference.File(t, "etc/config_example.json"))
	if err != nil {
		t.Fatal(err)
	}
	book := &settingsBook{catalog: catalog.Object(), installed: catalog.Flatten(example), explained: map[string][]string{}}
	for _, page := range Read().Pages() {
		for _, address := range page.Explains {
			if group, is := strings.CutPrefix(address, "/config/"); is {
				book.explained[group] = append(book.explained[group], fmt.Sprintf("[%s](../%s.md)", page.Title, page.ID()))
			}
		}
	}
	held := map[string]int{}
	for _, page := range settingsPages {
		for _, group := range page.groups {
			held[group]++
		}
		text := book.page(page)
		file := filepath.Join(reference.Root(t), "docs", "guide", "reference", page.name+".md")
		if os.Getenv("WATA_KEEP") != "" {
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if kept, err := os.ReadFile(file); err != nil || string(kept) != text {
			t.Errorf("%s.md is not what the catalog says (%v): WATA_KEEP=1 go test ./internal/admin/docs/", page.name, err)
		}
	}
	for _, group := range book.catalog.Objects("groups") {
		if held[group.Text("id")] != 1 {
			t.Errorf("%d pages have the settings of %s", held[group.Text("id")], group.Text("title"))
		}
	}
	for _, one := range catalog.Params() {
		if !slices.Contains(book.keys, one.Path) && one.Kind != "rule" {
			t.Errorf("no page has %s", one.Path)
		}
	}
	if len(book.keys) < 200 {
		t.Errorf("%d settings on the pages", len(book.keys))
	}
}

// settingsBook is what the pages are written from.
type settingsBook struct {
	catalog   *pyjson.Object
	installed *pyjson.Object      // the example configuration, by the catalog's paths
	explained map[string][]string // the pages that explain a group of settings, as links
	keys      []string            // the settings written so far
}

func (b *settingsBook) page(page settingsPage) string {
	var text strings.Builder
	fmt.Fprintf(&text, "# %s\n\n%s\n\n%s\n", page.title, page.summary, page.first)
	said := map[string]bool{}
	for _, id := range page.groups {
		b.group(&text, id, said)
	}
	if slices.Contains(page.groups, "credentials") {
		text.WriteString("\n" + leftFromBefore)
		for _, one := range b.catalog.Objects("params") {
			if access := one.Text("access"); access == catalog.Unused || access == catalog.Credential {
				fmt.Fprintf(&text, "| `%s` | %s |\n", one.Text("path"), strings.TrimSuffix(one.Text("label"), " (old place)"))
				b.keys = append(b.keys, one.Text("path"))
			}
		}
	}
	return text.String()
}

func (b *settingsBook) group(text *strings.Builder, id string, said map[string]bool) {
	for _, group := range b.catalog.Objects("groups") {
		if group.Text("id") != id {
			continue
		}
		fmt.Fprintf(text, "\n## %s\n\n%s", group.Text("title"), group.Text("summary"))
		switch links := b.explained[id]; len(links) {
		case 0:
		case 1:
			fmt.Fprintf(text, " %s explains them.", links[0])
		default:
			fmt.Fprintf(text, " %s and %s explain them.", strings.Join(links[:len(links)-1], ", "), links[len(links)-1])
		}
		text.WriteString("\n")
	}
	for _, block := range b.catalog.Objects("blocks") {
		if block.Text("group") == id {
			b.block(text, block, said)
		}
	}
}

func (b *settingsBook) block(text *strings.Builder, block *pyjson.Object, said map[string]bool) {
	var held []*pyjson.Object
	for _, one := range b.catalog.Objects("params") {
		access := one.Text("access")
		if one.Text("group") == block.Text("group") && one.Text("block") == block.Text("id") && access != catalog.Unused && access != catalog.Credential &&
			(one.Text("kind") != "rule" || one.Get("optional") == true) { // a rule that is always there is where its settings are, and no setting
			held = append(held, one)
		}
	}
	if len(held) == 0 {
		return
	}
	under, whole := placeOf(held)
	onTheServer := b.onTheServer(held[0])
	for _, one := range held {
		if b.onTheServer(one) != onTheServer {
			onTheServer = ""
		}
	}
	var lead []string
	if summary := block.Text("summary"); summary != "" {
		lead = append(lead, summary)
	}
	if onTheServer != "" {
		lead = append(lead, onTheServer)
	}
	switch {
	case whole:
		lead = append(lead, "Under `"+under+"`, but for the keys written whole.")
	case under != "":
		lead = append(lead, "Under `"+under+"`.")
	}
	fmt.Fprintf(text, "\n### %s\n\n", block.Text("title"))
	if len(lead) > 0 {
		fmt.Fprintf(text, "%s\n\n", strings.Join(lead, " "))
	}
	text.WriteString("| Setting | What it does | As installed |\n| --- | --- | --- |\n")
	for _, one := range held {
		path := one.Text("path")
		key := path
		if under != "" {
			key = strings.TrimPrefix(path, under+".")
		}
		does := b.does(one, said)
		if server := b.onTheServer(one); server != onTheServer {
			does += " " + server
		}
		fmt.Fprintf(text, "| **%s** `%s` | %s | %s |\n", one.Text("label"), key, does, b.value(one))
		b.keys = append(b.keys, path)
	}
}

// placeOf is where the keys of a block are in the file: what all of them begin with, or else where most of them are, the others
// being written whole.
func placeOf(held []*pyjson.Object) (under string, whole bool) {
	if len(held) < 2 {
		return "", false
	}
	parent := func(path string) string { return path[:strings.LastIndexByte(path, '.')] }
	common := strings.Split(parent(held[0].Text("path")), ".")
	beside := map[string]int{}
	for _, one := range held {
		at := parent(one.Text("path"))
		beside[at]++
		same := 0
		for other := strings.Split(at, "."); same < min(len(common), len(other)) && common[same] == other[same]; same++ {
		}
		common = common[:same]
	}
	if all := strings.Join(common, "."); all != "" && all != "trade" {
		return all, false
	}
	for _, one := range held {
		if at := parent(one.Text("path")); beside[at] > 1 && beside[at] > beside[under] {
			under = at
		}
	}
	return under, under != ""
}

// does is what a setting does: the catalog's words, its bounds or its choices.
func (b *settingsBook) does(one *pyjson.Object, said map[string]bool) string {
	words := one.Text("help")
	path, unit := one.Text("path"), one.Text("unit")
	least, most := one.Get("minimum"), one.Get("maximum")
	low, _ := pyjson.Real(least)
	switch {
	case strings.HasSuffix(path, "_port"):
	case least != nil && most != nil:
		between := number(least)
		switch {
		case unit == "$", unit == "€":
			between = measured(least, unit)
		case strings.HasPrefix(unit, "%"): // "0% and 100% of the ask"
			between += "%"
		}
		words += fmt.Sprintf(" Between %s and %s.", between, measured(most, unit))
	case most != nil:
		words += fmt.Sprintf(" At most %s.", measured(most, unit))
	case least != nil && low != 0 && low != 1:
		words += fmt.Sprintf(" At least %s.", measured(least, unit))
	}
	if choices := codesOf(one.List("choices")); one.Text("kind") == "enum" && !said[choices] {
		said[choices] = true
		words += " One of " + choices + "."
	}
	return words
}

// onTheServer says of a setting that the console does not change which services read it: those to restart after a change.
func (b *settingsBook) onTheServer(one *pyjson.Object) string {
	if one.Text("access") != catalog.Server {
		return ""
	}
	var names []string
	services := b.catalog.Objects("services")
	for _, service := range services {
		if !slices.Contains(one.List("readers"), service.Get("id")) {
			continue
		}
		name := service.Text("name")
		switch name {
		case "Telegram":
		case "TA engine", "Capital.com feed":
			name = "the " + name
		default:
			name = "the " + strings.ToLower(name)
		}
		names = append(names, name)
	}
	last := len(names) - 1
	switch {
	case len(names) == len(services):
		return "Set on the server, for every service."
	case last == 0:
		return "Set on the server, for " + names[0] + "."
	}
	return "Set on the server, for " + strings.Join(names[:last], ", ") + " and " + names[last] + "."
}

// value is what a setting is as WATA is installed: the example's, or what the services take without one.
func (b *settingsBook) value(one *pyjson.Object) string {
	path, kind := one.Text("path"), one.Text("kind")
	if kind == "rule" {
		for at := range b.installed.Keys() {
			if strings.HasPrefix(at, path+".") {
				return "On"
			}
		}
		return "Off"
	}
	value := b.installed.Get(path)
	if value == nil {
		value = one.Get("default")
	}
	switch value := value.(type) {
	case nil:
		return "Not set"
	case bool:
		if value {
			return "On"
		}
		return "Off"
	case string:
		if kind == "secret" {
			return "Yours, never shown"
		}
		if kind == "time" || kind == "timezone" {
			return value
		}
		return "`" + value + "`"
	case []any:
		return list(kind, value, one.Text("unit"))
	case *pyjson.Object:
		var each []string
		for name, to := range value.All() {
			each = append(each, fmt.Sprintf("%s: `%v`", name, to))
		}
		return strings.Join(each, ", ")
	default:
		if strings.HasSuffix(path, "_port") {
			return fmt.Sprint(value)
		}
		return measured(value, one.Text("unit"))
	}
}

// list is a value that holds several.
func list(kind string, values []any, unit string) string {
	if len(values) == 0 {
		return "None"
	}
	var each []string
	switch kind {
	case "strings":
		return codesOf(values)
	case "dates":
		year := func(date any) string { return date.(string)[len("dd/mm/"):] }
		return fmt.Sprintf("%d dates, from %s to %s", len(values), year(values[0]), year(values[len(values)-1]))
	case "rows":
		for _, one := range values {
			row := one.(*pyjson.Object)
			switch {
			case row.Has("start_hour"):
				each = append(each, fmt.Sprintf("%d:%02d to %d:%02d: %s", row.Get("start_hour"), row.Get("start_minute"), row.Get("end_hour"), row.Get("end_minute"),
					measured(row.Get("scale_percent"), "%")))
			case row.Has("min_confidence"):
				each = append(each, fmt.Sprintf("%s to %s: %s", number(row.Get("min_confidence")), number(row.Get("max_confidence")), measured(row.Get("scale_percent"), "%")))
			default:
				each = append(each, fmt.Sprintf("`%s`, as `%s`", row.Get("epic"), row.Get("label")))
			}
		}
		return strings.Join(each, "; ")
	}
	if unit == "€" || strings.HasPrefix(unit, "%") { // on each of them
		for _, one := range values {
			each = append(each, measured(one, unit))
		}
		return strings.Join(each, "; ")
	}
	for _, one := range values {
		each = append(each, number(one))
	}
	return strings.TrimSpace(strings.Join(each, "; ") + " " + unit)
}

func codesOf(values []any) string {
	each := make([]string, len(values))
	for i, one := range values {
		each[i] = fmt.Sprintf("`%s`", one)
	}
	return strings.Join(each, ", ")
}

// measured is a figure with its unit, as the console writes them: "15%", "€4", "30 minutes".
func measured(value any, unit string) string {
	figure := number(value)
	switch {
	case unit == "":
		return figure
	case strings.HasPrefix(unit, "%"):
		return figure + unit
	case unit == "€":
		return "€" + figure
	case unit == "$":
		if _, part, is := strings.Cut(figure, "."); is && len(part) == 1 { // $0.50
			figure += "0"
		}
		return "$" + figure
	case figure == "1" && len(unit) > len("ms"):
		unit = strings.TrimSuffix(unit, "s")
	}
	return figure + " " + unit
}

var thousands = regexp.MustCompile(`^(\d+)(\d{3})`)

// number is a figure as the guide writes it: 1,000 and −15.
func number(value any) string {
	figure, is := pyjson.Real(value)
	if !is {
		return fmt.Sprint(value)
	}
	text := strconv.FormatFloat(figure, 'f', -1, 64)
	below := strings.HasPrefix(text, "-")
	text = strings.TrimPrefix(text, "-")
	for thousands.MatchString(text) {
		next := thousands.ReplaceAllString(text, "$1,$2")
		if next == text {
			break
		}
		text = next
	}
	if below {
		return "−" + text
	}
	return text
}
