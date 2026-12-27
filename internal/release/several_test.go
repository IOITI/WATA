package release

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/lease"
)

// oneOfSeveral makes the server one of several, on releases that know of it, and gives what its agent was told.
func (m *made) oneOfSeveral(leads bool) *[]string {
	m.t.Helper()
	told := &[]string{}
	m.host.at.lease = m.t.TempDir()
	m.agent = func(ctx context.Context, c command) (answer, error) {
		if ctx.Err() == nil { // or it is not even started
			*told = append(*told, strings.Join(c.words, " "))
		}
		return answer{}, ctx.Err()
	}
	m.installs(firstOfSeveral)
	m.changes(rules)
	if code, said := m.types("gate", "on"); code != done {
		m.t.Fatal(said)
	}
	boot, err := lease.Boot()
	m.must(err)
	now, err := lease.Clock()
	m.must(err)
	m.must(lease.Write(m.at.lease, lease.State{Server: "srv1", Leader: map[bool]string{true: "srv1", false: "srv2"}[leads], Leads: leads, Until: now + time.Hour, Boot: boot, Term: 3}))
	return told
}

func TestTheProgramsAreToldToAskWhoLeads(t *testing.T) {
	m := aServer(t)
	if why := m.refused("gate", "on"); !strings.Contains(why, newRelease+" knows nothing of it") {
		t.Errorf("%q", why)
	}
	m.installs(firstOfSeveral)
	before := m.pins().Text(imageVariable("trader1"))
	for _, one := range []struct{ word, line string }{{"on", "on"}, {"off", ""}, {"on", "on"}} {
		if why := m.refused("gate", one.word); why != "" || m.pins().Text(lease.Variable) != one.line || m.pins().image("trader1") != before {
			t.Errorf("%s: %q, %q", one.word, why, m.pins().Text(lease.Variable))
		}
	}
	m.write("cluster/cluster.json", "{}")
	if why := m.refused("gate", "off"); !strings.Contains(why, "still in a cluster") || m.pins().Text(lease.Variable) != "on" {
		t.Errorf("%q", why)
	}
	if code, said := m.types("gate", "maybe"); code != misused || !strings.Contains(said, "invalid choice: 'maybe'") {
		t.Errorf("%d %s", code, said)
	}
}

func TestWhatWaitsForAnotherServerMayBeMadeAgainAtAnyTime(t *testing.T) {
	m := aServer(t)
	m.oneOfSeveral(false)
	m.positions = "2" // the leader's, in the copy
	m.mute["trader1"] = true
	m.calls = nil
	record := m.apply()
	if got := became(record); got["trader1"] != "ready" || got["admin1"] != "ready" || got["price_recorder1"] != "ready" {
		t.Errorf("%v", got)
	}
	if slices.ContainsFunc(m.calls, func(c command) bool { return slices.Contains(c.words, "/pg_backup.sh") }) {
		t.Error("the database was dumped by a server that waits")
	}

	// A backtest is that server's own.
	m = aServer(t)
	m.oneOfSeveral(false)
	m.top[console] = "/app/bin/wata-admin\n/app/bin/wata-backtest --run x"
	if step := m.plan()[console]; step.When == "now" || !strings.Contains(step.String(), "1 backtest running") {
		t.Errorf("%s", step)
	}
}

func TestTheServerThatLeadsIsGuardedAsOneThatIsAlone(t *testing.T) {
	m := aServer(t)
	m.oneOfSeveral(true)
	if step := m.plan()["trader1"]; !strings.Contains(step.String(), "the market is open") {
		t.Errorf("%s", step)
	}
}

func TestAReleaseThatWouldNotAskIsRefusedWhereThereAreSeveral(t *testing.T) {
	m := aServer(t)
	m.oneOfSeveral(false)
	m.apply("trader1")
	if why := m.refused("rollback", "trader1"); !strings.Contains(why, oldRelease+" knows nothing of it") || m.containers["trader1"].image != ours+":"+firstOfSeveral {
		t.Errorf("%q", why)
	}
}

func TestAFullRestartTellsTheAgent(t *testing.T) {
	m := aServer(t)
	told := m.oneOfSeveral(true)
	m.now = marketClosed
	down := -1
	m.meanwhile = func(words string) (*answer, error) {
		if strings.HasSuffix(words, " down") {
			down = len(*told)
		}
		return nil, nil
	}
	if why := m.refused("full"); why != "" {
		t.Fatal(why)
	}
	if !slices.Equal(*told, []string{"rests", "resumes"}) || down != 1 {
		t.Errorf("%q, %d told before everything stopped", *told, down)
	}

	// Cut short, it is no stop by hand any more: another server is to take over if this one is lost.
	for _, what := range []string{" down", " up -d --pull never"} {
		m = aServer(t)
		told = m.oneOfSeveral(true)
		m.now = marketClosed
		ctx, interrupts := context.WithCancel(t.Context())
		m.meanwhile = func(words string) (*answer, error) {
			if strings.HasSuffix(words, what) {
				interrupts()
			}
			return nil, ctx.Err()
		}
		var said bytes.Buffer
		if code := m.command(ctx, []string{"full"}, &said, &said); code == done || !slices.Equal(*told, []string{"rests", "resumes"}) {
			t.Errorf("%s: %d %s: %q", what, code, &said, *told)
		}
	}

	// Cut short as the agent is told, it may have switched automatic takeover off, or not have yet. Where WATA was stopped by hand
	// before, it still is.
	for before, wanted := range map[string][]string{"": {"rests", "resumes"}, "cluster/stopped.json": {"rests"}} {
		m = aServer(t)
		told = m.oneOfSeveral(true)
		m.now = marketClosed
		if before != "" {
			m.write(before, "{}")
		}
		ctx, interrupts := context.WithCancel(t.Context())
		tells := m.agent
		m.agent = func(asking context.Context, c command) (answer, error) {
			if said, err := tells(asking, c); err != nil || !slices.Contains(c.words, "rests") {
				return said, err
			}
			interrupts()
			return answer{}, asking.Err()
		}
		var said bytes.Buffer
		if code := m.command(ctx, []string{"full"}, &said, &said); code == done || !slices.Equal(*told, wanted) {
			t.Errorf("%q: %d %s: %q", before, code, &said, *told)
		}
	}

	// The agent refuses: nothing is stopped, another server would trade.
	m = aServer(t)
	m.oneOfSeveral(true)
	m.now = marketClosed
	m.agent = func(context.Context, command) (answer, error) { return answer{code: 1, wrong: "it cannot"}, nil }
	pinned := m.pins().image("trader1")
	if why := m.refused("full"); !strings.Contains(why, "watacluster rests") || m.pins().image("trader1") != pinned {
		t.Errorf("%q", why)
	}
	for _, c := range m.calls {
		if slices.Contains(c.words, "down") {
			t.Error("everything was stopped")
		}
	}
}
