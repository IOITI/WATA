package admin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
)

// The agent switched on with everything it may read: it is built, its tools are those the endpoint lists and its own,
// and one of the endpoint's says it cannot be called.
func TestTheAgentIsGivenItsTools(t *testing.T) {
	one, _ := made(t, func(c *pyjson.Object) {
		admin := c.In("admin")
		admin.Set("ai_agent", pyjson.Obj("enabled", true)).Set("luxalgo_enabled", true).Set("backtests_enabled", true)
	})
	if one.proposed.Agent == nil {
		t.Fatal("nothing applies what the agent proposes")
	}
	scripts := pine.NewScripts(one.Scripts)
	given, err := one.agentTools(one.agentProposals(nil), nil, scripts, pine.NewRules(scripts))
	if err != nil {
		t.Fatal(err)
	}
	offered := map[string]bool{}
	for _, tool := range given.Definitions() {
		offered[tool.Text("name")] = true
	}
	for _, name := range []string{"backtest_start", "propose_action", "ops_health", "ops_logs", "ops_engine",
		"ops_trading_now", "ops_changes", "ops_release", "luxalgo_known", "set_verdict", "describe_script"} {
		if !offered[name] {
			t.Errorf("%s is not offered", name)
		}
	}
	session, err := given.Session(t.Context(), "c0123456789", false, false)
	if err != nil {
		t.Fatal(err)
	}
	one.health.ConfigPath = filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(one.health.ConfigPath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// The console has no database and no log here: what it reads of itself is said, never a failure of the call.
	for name, part := range map[string]string{"status": noResearchYet, "ops_health": `"services"`, "ops_changes": `"changes"`} {
		answer, err := session.Call(t.Context(), name, pyjson.Obj(), 1, func(string) {}, func() bool { return false })
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(answer.Text, part) {
			t.Errorf("%s: %.300s", name, answer.Text)
		}
	}
}
