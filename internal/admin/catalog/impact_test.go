package catalog

import "testing"

// What a preview or a save says it reaches is read in this process by the AI agent, as a list read back from JSON.
func TestAnImpactsListsAreRead(t *testing.T) {
	said := Impact{Services: []string{"trader"}, Consumers: []string{"backtests"}, Unknown: []string{}}.Object()
	if len(said.List("services")) != 1 || len(said.List("consumers")) != 1 || said.List("unknown") == nil {
		t.Error(said.List("services"), said.List("consumers"), said.List("unknown"))
	}
}
