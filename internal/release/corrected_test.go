package release

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/deploy"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// Python takes signal rules that it cannot read for rules of which none is live, and restarts their engine at 15:00.
func TestSignalRulesThatCannotBeReadHoldTheEngineBack(t *testing.T) {
	m := aServer(t)
	m.changes(services["ta_engine1"])
	const file = "var/lib/admin/ta/rules.json"
	if step := m.plan()["ta_engine1"]; step.When != deploy.Now {
		t.Fatalf("without any rule it is held by %q", step.Held)
	}
	spoiled := map[string]func(){
		"cut short": func() { m.write(file, `{"rules": [{"mode": "live"}`) },
		"empty":     func() { m.write(file, "") },
		"no list":   func() { m.write(file, `{"rules": 5}`) },
		"a pipe":    func() { m.must(os.Remove(m.path(file))); m.must(unix.Mkfifo(m.path(file), 0o600)) },
		"a link to one": func() {
			m.write("var/lib/admin/ta/real.json", `{"rules": []}`)
			m.must(os.Remove(m.path(file)))
			m.must(os.Symlink("real.json", m.path(file)))
		},
	}
	for name, spoil := range spoiled {
		m.write(file, `{"rules": []}`)
		if step := m.plan()["ta_engine1"]; step.When != deploy.Now {
			t.Fatalf("with no rule in the file it is held by %q", step.Held)
		}
		spoil()
		step := m.plan()["ta_engine1"]
		if step.When != deploy.Pending || step.Held != "the signal rules cannot be read, with the market open: one may be live" {
			t.Errorf("%s: its change is %s, held by %q", name, step.When, step.Held)
		}
		m.must(os.Remove(m.path(file)))
	}
	m.now = marketClosed
	m.write(file, "")
	if step := m.plan()["ta_engine1"]; step.When != deploy.Now {
		t.Errorf("once the market is closed it is held by %q", step.Held)
	}
}

// Python ends the deploy with a traceback on each of these.
func TestAnOddConfigurationHoldsBackAndDoesNotEndTheDeploy(t *testing.T) {
	const hours = `{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 8, "trading_end_hour": 22}}`
	for _, c := range []struct{ config, trader, scheduler string }{
		{`{"trade": {"config": {"general": null}, "rules": [` + hours + `]}}`, "", ""},
		{`{"trade": {"rules": [` + hours + `, {"rule_type": "day_trading", "rule_config": {"close_position_time": "25:00"}}]}}`, "", "the hours of its jobs cannot be read"},
		{`{"trade": {"config": {"general": "x"}, "rules": [` + hours + `]}}`, "the market is taken for open", "the hours of its jobs cannot be read"},
	} {
		m := aServer(t)
		m.now = marketClosed
		m.write("etc/config.json", c.config)
		found, err := m.look(t.Context())
		m.must(err)
		for role, want := range map[string]string{"trader": c.trader, "scheduler": c.scheduler} {
			if held := found.situation.HoldsDeploy(role); (want == "") != (held == "") || !strings.Contains(held, want) {
				t.Errorf("over %s, the %s is held by %q", c.config, role, held)
			}
		}
	}
}

// The console's settings name its folders: what is no folder holds back what could not be looked at.
func TestFoldersThatAreNoneHoldBackWhatIsInThem(t *testing.T) {
	m := aServer(t)
	m.changes(services["ta_engine1"])
	m.write("etc/config.json", `{"admin": {"persistant": {"ta_path": 5, "agent_path": ["x"]}}}`)
	found := m.plan()
	if held := found["ta_engine1"].Held; held != "the signal rules cannot be read, with the market open: one may be live" {
		t.Errorf("the engine is held by %q", held)
	}
	if held := found[console].Held; !strings.Contains(held, "the AI agent's requests cannot be read") {
		t.Errorf("the console is held by %q", held)
	}
}

// A pin that is there and empty is the compose file's own language. Python leaves the new one to a console it puts back.
func TestAConsolePutBackHasTheLanguageOfItsBacktestsBackWhateverItsPinSaid(t *testing.T) {
	m := aServer(t)
	m.now = marketClosed
	m.makesBacktests(oldRelease, newRelease)
	kept, err := os.ReadFile(m.at.pins())
	m.must(err)
	m.must(os.WriteFile(m.at.pins(), append(kept, "WATA_RUNTIME_BACKTESTS=\n"...), 0o600))
	m.crash[m.containers[console].id] = true
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		m.crash[idOf(name)] = true
	}
	state := m.step(m.switches("backtests", "both")).Text("state")
	if state != string(rolledBack) || m.pins().language(backtestsName) != deploy.Python {
		t.Errorf("it is %s, and its backtests are made in %s", state, m.pins().language(backtestsName))
	}
}
