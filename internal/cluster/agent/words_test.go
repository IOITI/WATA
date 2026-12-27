package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/cluster"
)

func TestTheCommandSaysWhetherTheLeaderTrades(t *testing.T) {
	t.Parallel()
	now := time.Date(2027, 1, 9, 20, 0, 0, 0, time.UTC)
	state := func(server string, leads bool, reached Reached) State {
		return State{Server: server, Leads: leads, Online: true, Saxo: true, Leader: "srv1", Term: 5, Ready: "srv2", Reached: map[string]Reached{"srv1": reached},
			Members: []cluster.Member{{Name: "srv1", Address: "a:1"}, {Name: "srv2", Address: "b:1"}}}
	}
	for name, one := range map[string]struct {
		state State
		first string
	}{
		"on the leader":              {state("srv1", true, Reached{}), "srv1 leads (term 5). srv2 is ready to take over."},
		"on the leader, which stops": {state("srv1", false, Reached{}), "srv1 led last, and does not trade now (term 5). srv2 is ready to take over."},
		"on the other":               {state("srv2", false, Reached{At: now, Own: &Own{Leads: true}}), "srv1 leads (term 5). srv2 is ready to take over."},
		"on the other, it stops":     {state("srv2", false, Reached{At: now, Own: &Own{}}), "srv1 led last, and does not trade now (term 5). srv2 is ready to take over."},
		"on the other, it is silent": {state("srv2", false, Reached{At: now.Add(-time.Minute), Own: &Own{}}), "srv1 leads (term 5). srv2 is ready to take over."},
	} {
		if first, _, _ := strings.Cut(words(one.state, now), "\n"); first != one.first {
			t.Errorf("%s: %q", name, first)
		}
	}
}
