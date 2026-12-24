package release

import (
	"bytes"
	"strings"
	"testing"
)

func TestEveryCommandHasItsHelp(t *testing.T) {
	names := []string{"watadeploy"}
	for _, command := range commands {
		names = append(names, command.of)
	}
	for _, name := range names {
		words, usage := []string{"--help"}, "usage: watadeploy "
		if name != "watadeploy" {
			words, usage = []string{name, "-h"}, usage+name+" "
		}
		var out, wrong bytes.Buffer
		if code := aServer(t).command(t.Context(), words, &out, &wrong); code != done || !strings.HasPrefix(out.String(), usage) || wrong.Len() > 0 {
			t.Errorf("%s ends with %d, and says %q", words, code, out.String())
		}
		for of := range commands {
			for option := range commands[of].options {
				if commands[of].of == name && !strings.Contains(out.String(), option) {
					t.Errorf("the help of %s says nothing of %s", name, option)
				}
			}
		}
	}
}

func TestACommandLineIsReadOrRefusedInArgparsesWords(t *testing.T) {
	for _, c := range []struct{ line, wrong string }{
		{"", "watadeploy: error: the following arguments are required: command"},
		{"--json", "watadeploy: error: the following arguments are required: command"},
		{"stat", "watadeploy: error: argument command: invalid choice: 'stat' (choose from 'status', 'plan', 'apply', 'rollback', 'runtime', 'full', 'check-config', 'check-image', 'serve-requests', 'bootstrap', 'prune')"},
		{"status --json", "watadeploy: error: unrecognized arguments: --json"},
		{"--nothing plan more", "watadeploy: error: unrecognized arguments: --nothing more"},
		{"plan --services", "watadeploy plan: error: argument --services: expected one argument"},
		{"plan --services --force", "watadeploy plan: error: argument --services: expected one argument"},
		{"apply --force=yes", "watadeploy apply: error: argument --force: ignored explicit argument 'yes'"},
		{"runtime trader1 rust", "watadeploy runtime: error: argument language: invalid choice: 'rust' (choose from 'python', 'go', 'both')"},
		{"runtime trader1 go more", "watadeploy: error: unrecognized arguments: more"},
		{"check-image", "watadeploy check-image: error: the following arguments are required: version"},
		{"prune --keep x", "watadeploy prune: error: argument --keep: invalid int value: 'x'"},
		{"prune --keep=", "watadeploy prune: error: argument --keep: invalid int value: ''"},
	} {
		var out, wrong bytes.Buffer
		m := aServer(t)
		code := m.command(t.Context(), strings.Fields(c.line), &out, &wrong)
		usage, last, _ := strings.Cut(strings.TrimSuffix(wrong.String(), "\n"), "\nwatadeploy")
		if code != misused || "watadeploy"+last != c.wrong || !strings.HasPrefix(usage, "usage: watadeploy") || out.Len() > 0 {
			t.Errorf("%q ends with %d, and says:\n%s", c.line, code, wrong.String())
		}
		if len(m.calls) > 0 {
			t.Errorf("%q asked Docker something", c.line)
		}
	}
}

func TestWhatACommandLineAsks(t *testing.T) {
	for _, c := range []struct {
		line string
		want asked
	}{
		{"status", asked{command: "status", by: "watadeploy", keep: 3}},
		{"--json plan --services a,,b --platform", asked{command: "plan", json: true, services: []string{"a", "b"}, platform: true, by: "watadeploy", keep: 3}},
		{"--js apply --serv=a --fo --no-d --by=me", asked{command: "apply", json: true, services: []string{"a"}, force: true, noDump: true, by: "me", keep: 3}},
		{"apply --services , --by ", asked{command: "apply", services: []string{}, by: "", keep: 3}},
		{"apply --services  --by -1", asked{command: "apply", by: "-1", keep: 3}},
		{"rollback a --force b", asked{command: "rollback", force: true, containers: []string{"a"}, by: "watadeploy", keep: 3}},
		{"rollback a b", asked{command: "rollback", containers: []string{"a", "b"}, by: "watadeploy", keep: 3}},
		{"runtime", asked{command: "runtime", by: "watadeploy", keep: 3}},
		{"runtime a --no-dump", asked{command: "runtime", containers: []string{"a"}, noDump: true, by: "watadeploy", keep: 3}},
		{"runtime --force a go", asked{command: "runtime", containers: []string{"a"}, language: "go", force: true, by: "watadeploy", keep: 3}},
		{"check-image 1.2.3", asked{command: "check-image", version: "1.2.3", by: "watadeploy", keep: 3}},
		{"prune --keep -2", asked{command: "prune", by: "watadeploy", keep: -2}},
	} {
		got, err := read(strings.Split(c.line, " "))
		if strings.Contains(c.line, "a --force b") {
			if err == nil || !strings.HasSuffix(err.Error(), "unrecognized arguments: b") {
				t.Errorf("%q: %v", c.line, err)
			}
			continue
		}
		if err != nil || got.command != c.want.command || got.json != c.want.json || said(got.services) != said(c.want.services) || got.force != c.want.force ||
			got.platform != c.want.platform || got.noDump != c.want.noDump || got.by != c.want.by || said(got.containers) != said(c.want.containers) ||
			got.language != c.want.language || got.version != c.want.version || got.keep != c.want.keep {
			t.Errorf("%q asks %+v (%v), for %+v", c.line, got, err, c.want)
		}
	}
}

func TestWatadeploySaysThePlanAndWhatBecameOfAnApply(t *testing.T) {
	m := aServer(t)
	code, printed := m.types("plan")
	if want := "Newest release installed: " + newRelease + "\n"; code != done || !strings.HasPrefix(printed, want) || !strings.Contains(printed, "\n  admin1: code (1 file: src/admin/app.py) → now\n") {
		t.Errorf("a plan ends with %d, and says:\n%s", code, printed)
	}
	code, printed = m.types("--json", "plan", "--services", "trader1")
	if code != done || !strings.HasSuffix(printed, "\n}\n") || !strings.Contains(printed, "{\n \"plan\": {") || !strings.Contains(printed, "\"container\": \"trader1\"") {
		t.Errorf("as JSON it ends with %d, and says:\n%s", code, printed)
	}
	m.crash[idOf("b")] = true
	code, printed = m.types("--json", "apply", "--services", console, "--by", "a person")
	if code != stopped || !strings.Contains(printed, "\n  admin1: rolled_back: did not stay up within 180 s") || !strings.Contains(printed, "\n \"by\": \"a person\",\n") {
		t.Errorf("an apply that put the console back ends with %d, and says:\n%s", code, printed)
	}
	if code, printed := m.types("apply", "--services", "nobody1"); code != refused || !strings.HasPrefix(printed, "watadeploy: ") {
		t.Errorf("of a stranger it ends with %d, and says %q", code, printed)
	}
	if code, printed := m.types("serve-requests"); code != done || printed != "0 request(s) served\n" {
		t.Errorf("the requests end with %d, and say %q", code, printed)
	}
	if code, printed := m.types("bootstrap"); code != done || !strings.HasPrefix(printed, "WATA_IMAGE_ADMIN1="+onOld+"\nWATA_IMAGE_CAPITAL_FEED1="+onNew+"\n") {
		t.Errorf("the pins end with %d, and say:\n%s", code, printed)
	}
	m.write("VERSION", "latest")
	if code, printed := m.types("status"); code != refused || printed != "watadeploy: "+m.path("VERSION")+" does not name a release: 'latest'\n" {
		t.Errorf("without a release it ends with %d, and says %q", code, printed)
	}
}
