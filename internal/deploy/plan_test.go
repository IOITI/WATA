package deploy

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// running is a container whose files change from one release to the next.
func running(name, role string, before, after map[string]string) Container {
	print := func(files map[string]string) *Fingerprint {
		return &Fingerprint{Code: fmt.Sprint(files), Files: files, Libraries: "l", Platform: "p"}
	}
	return Container{Name: name, Role: role, Running: true, Version: "0.59.1", Current: print(before), Target: print(after), Runtime: Python, Pinned: Python}
}

func planned(t *testing.T, containers []Container, situation *Situation, asked Asked) map[string]*Step {
	t.Helper()
	asked.Target = "0.61.0"
	steps, err := Plan(containers, situation, asked)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]*Step{}
	for _, step := range steps {
		found[step.Container] = step
	}
	return found
}

func a(pairs ...string) map[string]string {
	files := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		files[pairs[i]] = pairs[i+1]
	}
	return files
}

var quiet = &Situation{PositionsOpen: new(int)}

func TestAGroupWaitsForTheMemberThatIsHeldBack(t *testing.T) {
	containers := []Container{
		running("admin1", "admin", a("rules.py", "1", "app.py", "1"), a("rules.py", "2", "app.py", "1")),
		running("ta_engine1", "ta_engine", a("rules.py", "1"), a("rules.py", "2")),
		running("telegram1", "telegram", a("bot.py", "1"), a("bot.py", "2")),
	}
	live := &Situation{PositionsOpen: new(int), MarketOpen: true, LiveRules: 1}
	steps := planned(t, containers, live, Asked{})
	admin, engine, telegram := steps["admin1"], steps["ta_engine1"], steps["telegram1"]
	if engine.When != Pending || admin.When != Pending || !slices.Equal(admin.HeldWith, []string{"ta_engine1"}) || admin.Group != engine.Group {
		t.Errorf("the console: %s\nthe engine: %s", admin, engine)
	}
	if telegram.When != Now || telegram.Group == admin.Group {
		t.Errorf("one that shares nothing: %s", telegram)
	}
	if admin = planned(t, containers, live, Asked{Wanted: []string{"admin1"}})["admin1"]; admin.When != Now || !slices.Equal(admin.AheadOf, []string{"ta_engine1"}) {
		t.Errorf("asked for alone: %s, ahead of %v", admin, admin.AheadOf)
	}
	if engine = planned(t, containers, live, Asked{Force: true})["ta_engine1"]; engine.When != Now || engine.Held == "" {
		t.Errorf("forced: %s, held %q", engine, engine.Held)
	}
	if none := planned(t, containers, quiet, Asked{Wanted: []string{}}); none["admin1"].When != Skip || none["telegram1"].When != Skip {
		t.Errorf("nothing is asked for, and %s", none["admin1"])
	}
}

func TestOneInGoMovesWithThoseThatRunItsPython(t *testing.T) {
	admin := running("admin1", "admin", a("app.py", "1"), a("app.py", "2"))
	control := running("service_control1", "service_control", a("control.go", "1"), a("control.go", "2"))
	control.Runtime, control.Pinned, control.Linked = Go, Go, []string{"app.py"}
	steps := planned(t, []Container{admin, control}, quiet, Asked{})
	if steps["admin1"].Group != steps["service_control1"].Group {
		t.Errorf("apart: %d and %d", steps["admin1"].Group, steps["service_control1"].Group)
	}
	if said := steps["service_control1"].String(); said != "service_control1: code (1 file: control.go) → now" {
		t.Errorf("what it does not run is said to change: %s", said)
	}
}

func TestTheOrderOfADeploy(t *testing.T) {
	var containers []Container
	for _, role := range []string{"trader", "admin", "service_control", "pg_backup", "web_server", "position_monitor", "newcomer"} {
		containers = append(containers, running(role+"1", role, a(role, "1"), a(role, "2")))
	}
	containers = append(containers, Container{Name: "traefik", Role: "traefik", Kind: Infrastructure, Running: true, Compose: []string{"command"}})
	steps, err := Plan(containers, quiet, Asked{})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, step := range steps {
		order = append(order, step.Container)
	}
	want := "traefik pg_backup1 web_server1 position_monitor1 trader1 service_control1 admin1 newcomer1"
	if got := strings.Join(order, " "); got != want {
		t.Errorf("%s\nwanted %s", got, want)
	}
}

func TestAChangeThatNothingNamesIsAChange(t *testing.T) {
	one := running("trader1", "trader", a("x.py", "1"), a("x.py", "1"))
	one.Target.Code, one.Target.Libraries = "other", "others"
	if said := planned(t, []Container{one}, quiet, Asked{})["trader1"].String(); said != "trader1: code (1 file: (its files differ)); libraries () → now" {
		t.Error(said)
	}
}
