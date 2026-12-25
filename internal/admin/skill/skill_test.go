package skill_test

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/skill"
)

// frontmatter is what stands between the two lines ---, and the instructions under them.
func frontmatter(t *testing.T) (fields map[string]string, body string) {
	t.Helper()
	parts := strings.SplitN(skill.Text(t, skill.Main), "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		t.Fatal("no frontmatter")
	}
	fields = map[string]string{}
	for line := range strings.Lines(parts[1]) { // one line each, which the simplest of parsers reads whole
		name, value, there := strings.Cut(strings.TrimSuffix(line, "\n"), ": ")
		if !there || strings.HasPrefix(value, `"`) || strings.HasPrefix(value, "'") || strings.Contains(value, ": ") {
			t.Errorf("%q is not read by every parser alike", line)
		}
		fields[name] = value
	}
	return fields, parts[2]
}

// What Claude accepts of a skill.
func TestItsShapeIsOneClaudeAccepts(t *testing.T) {
	fields, body := frontmatter(t)
	name, description := fields["name"], fields["description"]
	if len(fields) != 2 || name != path.Base(skill.Folder) || !regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`).MatchString(name) ||
		len(name) > 64 || regexp.MustCompile("anthropic|claude").MatchString(name) {
		t.Error("its name:", fields)
	}
	if description == "" || len([]rune(description)) > 1024 || strings.ContainsAny(description, "<>") {
		t.Error("its description:", description)
	}
	// It is read a part at a time.
	if strings.Count(body, "\n") >= 500 || len([]rune(body)) >= 20_000 || strings.TrimSpace(body) == "" {
		t.Error("its instructions are too long to be read at once:", len(body))
	}
	for name, text := range skill.Texts(t) {
		if name == skill.Main {
			continue
		}
		if path.Dir(name) != "references" || path.Ext(name) != ".md" {
			t.Errorf("%s: it holds instructions alone", name)
		}
		if len([]rune(text)) >= 12_000 || strings.Count(text, "\n") > 100 && !strings.Contains(text, "## Contents") {
			t.Errorf("%s is long, and says not what it holds", name)
		}
	}
}

// What the operator says to start it, in French and in English.
func TestItSaysWhenToUseItInBothLanguages(t *testing.T) {
	fields, _ := frontmatter(t)
	for _, words := range []string{
		"analyse ce backtest", "optimise ce backtest", "voici une research task",
		"pourquoi ce jour n'atteint pas l'objectif", "réduis les drawdowns de ce backtest", "itère sur ce backtest",
		"fais le bilan de tes conclusions", "review your conclusions",
	} {
		if !strings.Contains(fields["description"], words) {
			t.Error("not said:", words)
		}
	}
}

func TestAFileWithContentsListsItsParts(t *testing.T) {
	listed, written := regexp.MustCompile(`(?m)^(\d+)\. (.+)$`), regexp.MustCompile(`(?m)^## (\d+)\. (.+)$`)
	for name, text := range skill.Texts(t) {
		_, contents, there := strings.Cut(text, "## Contents")
		if !there {
			continue
		}
		contents, _, _ = strings.Cut(contents, "\n## ")
		var says, has []string
		for _, one := range listed.FindAllStringSubmatch(contents, -1) {
			says = append(says, one[1]+" "+one[2])
		}
		for _, one := range written.FindAllStringSubmatch(text, -1) {
			has = append(has, one[1]+" "+one[2])
		}
		if len(has) == 0 || !slices.Equal(says, has) {
			t.Errorf("%s lists %q, and has %q", name, says, has)
		}
	}
}

func TestEachReferenceIsToldOfAndEachLinkLeadsSomewhere(t *testing.T) {
	texts := skill.Texts(t)
	link := regexp.MustCompile(`\]\(([^)#]+)\)`)
	told := map[string]bool{}
	for _, row := range skill.Table(t, texts[skill.Main], "## References") {
		for _, one := range link.FindAllStringSubmatch(row[0], -1) {
			told[one[1]] = true
		}
	}
	for name, text := range texts {
		if name != skill.Main && !told[name] {
			t.Errorf("%s: Claude is not told when to read it", name)
		}
		for _, one := range link.FindAllStringSubmatch(text, -1) {
			if _, there := texts[path.Join(path.Dir(name), one[1])]; !there {
				t.Errorf("%s leads to %s, which is not there", name, one[1])
			}
		}
	}
	if len(told) != len(texts)-1 {
		t.Error("told of:", told)
	}
}

// What the operator asked to be written into the skill, word for word.
func TestTheOperatorsGuardrailsStandWordForWord(t *testing.T) {
	text := skill.Text(t, skill.Main)
	for _, guardrail := range []string{
		"The brief's constraints are hard limits: no other date range, no forbidden data source or modelled turbos, no " +
			"change to fixed settings, no forbidden method, no backtest beyond the budget or after the deadline. If a " +
			"constraint blocks the goal, say so; never bend it.",
		"Propose, don't apply: no `rule_set_reference`, `rule_shadow_*`, `lockbox_set`, or `lockbox_final` runs without my " +
			"explicit yes in the chat.",
		"Never delete anything (`backtest_remove`, `pine_delete`). New Pine versions via `pine_save` are allowed; always " +
			"say which version was created and what changed.",
		"Never report a configuration as \"working\" if it only wins on the days that motivated it, sits on a peak among " +
			"worse neighbours, or doesn't beat random entries.",
		"\"The goal isn't reachable without overfitting\" is a valid, reportable outcome.",
		"My own runs have priority: keep parallel runs few, poll with `backtest_wait`.",
		"Day-type map: choosing a configuration per day type is itself a selection that can overfit. A mapping stays a " +
			"hypothesis until it rests on enough days of that type and holds on days that weren't used to pick it; always show " +
			"the day count.",
		"Memory: never edit or delete an entry I locked; never delete any entry; never write a `preference` on my behalf " +
			"unless I stated it in the conversation; a `finding` cites its experiment and the evidence it rests on, never a " +
			"hunch.",
	} {
		if !strings.Contains(text, "\n- "+guardrail+"\n") {
			t.Error("not there word for word:", guardrail)
		}
	}
}

func TestItNeverAsksForATableAChatCannotHold(t *testing.T) {
	table := regexp.MustCompile(`format\s*=\s*"?csv`)
	for name, text := range skill.Texts(t) {
		if table.MatchString(text) {
			t.Error(name)
		}
	}
}
