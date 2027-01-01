package release

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
)

func TestAChangeOfTheConsoleGoesWithTheMarketOpenAndNothingElseMoves(t *testing.T) {
	m := aServer(t)
	m.positions = "1"
	record := m.apply()
	step := m.step(record)
	if step.Text("container") != console || step.Text("state") != string(ready) || step.Text("before") != onOld || step.Text("after") != onNew {
		t.Error("the console moved so:", step.Text("container"), step.Text("state"), step.Text("before"), step.Text("after"))
	}
	if m.pins().image(console) != onNew || m.pins().image("trader1") != onOld || m.containers["trader1"].image != onOld {
		t.Error("the pins, or the trader, are not what an apply of the console alone leaves")
	}
	dumped := slices.IndexFunc(m.calls, func(c command) bool { return slices.Contains(c.words, "/pg_backup.sh") })
	made := slices.IndexFunc(m.calls, func(c command) bool { return slices.Contains(c.words, "--force-recreate") })
	if dumped < 0 || made < dumped {
		t.Errorf("the database is dumped at call %d, and the console made again at %d", dumped, made)
	}
	c := m.calls[made]
	want := []string{"compose", "--env-file", m.path(".env"), "--env-file", m.path("release/images.env"), "up", "-d", "--no-deps",
		"--force-recreate", "--pull", "never", console}
	if !slices.Equal(c.words, want) || c.folder != m.path(newRelease+"/deploy") {
		t.Errorf("made again by %q from %s", c.words, c.folder)
	}
	status := m.readStatus()
	if last := m.past(); len(last) != 1 || last[0].Get("id") != record.Get("id") || status.In("last").Get("id") != record.Get("id") {
		t.Error("the apply is not the last thing in the history and in the status")
	}
	if status.Get("applying") != nil || status.Get("newest") != newRelease {
		t.Error("the status says", status.Get("applying"), "is under way on", status.Get("newest"))
	}
	for _, one := range status.Objects("containers") {
		if one.Text("container") == console && (one.Text("kind") != "unchanged" || one.Text("image") != onNew) {
			t.Error("the console is said", one.Text("kind"), "on", one.Text("image"))
		}
	}
	if m.apply().Has("id") || len(m.remade()) != 1 {
		t.Error("the same apply asked again moved something")
	}
}

func TestWhatHoldsTheTraderBack(t *testing.T) {
	thanksgiving := time.Unix(1_795_698_000, 0) // 26 November 2026, 08:00 in New York: in WATA's hours, and nothing is traded
	for _, c := range []struct {
		what string
		at   time.Time
		with func(m *made)
		held string // "" for nothing
	}{
		{"the market is open", marketOpen, func(*made) {}, "the market is open"},
		{"it is closed", marketClosed, func(*made) {}, ""},
		{"a US holiday", thanksgiving, func(*made) {}, ""},
		{"the Tuesday before", thanksgiving.AddDate(0, 0, -2), func(*made) {}, "the market is open"},
		{"a position on a holiday", thanksgiving, func(m *made) { m.positions = "1" }, "1 position open"},
		{"a database that does not answer", marketClosed, func(m *made) { m.positions = "" }, "the open positions cannot be read"},
		{"one that answers something else", marketClosed, func(m *made) { m.positions = "none" }, "the open positions cannot be read"},
		{"a position that Saxo lists", marketClosed, func(m *made) {
			m.beat = `{"beat_at": "2027-01-15T21:58:30+00:00", "figures": {"positions_listed": 1}}`
		}, "1 position open"},
		{"a monitor that stopped saying so", marketClosed, func(m *made) {
			m.beat = `{"beat_at": "2027-01-15T21:58:29+00:00", "figures": {"positions_listed": 1}}`
		}, ""},
		{"a sale still tried, which is the monitor's", marketClosed, func(m *made) {
			m.beat = `{"beat_at": "2027-01-15T21:59:59+00:00", "figures": {"close_intents": [{"position_id": "7829"}]}}`
		}, ""},
		{"a configuration that cannot be read", marketClosed, func(m *made) { m.write("etc/config.json", "{") }, "the market is open"},
	} {
		m := aServer(t)
		m.changes(rules)
		m.now = c.at
		c.with(m)
		found := m.plan()
		trader := found["trader1"]
		if held := trader.When == deploy.Pending; held != (c.held != "") || !strings.Contains(trader.Held, c.held) {
			t.Errorf("%s: the trader's change is %s, held by %q", c.what, trader.When, trader.Held)
		}
		// Everything shares that file: the console waits with the trader, and is not held back itself.
		if found[console].When != trader.When || found[console].Group != trader.Group || found[console].Held != "" {
			t.Errorf("%s: the console's change is %s, held by %q", c.what, found[console].When, found[console].Held)
		}
	}
}

func TestWhatHoldsTheConsoleBack(t *testing.T) {
	const running = "/app/bin/wata-admin"
	for _, c := range []struct{ top, held string }{
		{running, ""},
		{running + "\n/app/bin/wata-backtest --run x", "1 backtest running"},
		{running + "\n/app/bin/wata-turbo-model calibrate\nnice /app/bin/wata-backtest --run x", "2 backtests running"},
		{running + "\n/app/bin/wata-study", "one of Claude's studies is running"},
		{running + "\n/app/bin/watactl", ""},
		// Those of a console of before 1.2.0, which may make them in Python.
		{running + "\npython -u -m src.backtest.run --run x", "1 backtest running"},
		{running + "\npython -m src.backtest.turbo_model calibrate", "1 backtest running"},
		{running + "\npython -m src.research.study", "one of Claude's studies is running"},
		{"", ""},
	} {
		m := aServer(t)
		m.top[console] = c.top
		if held := m.plan()[console].Held; (held == "") != (c.held == "") || !strings.Contains(held, c.held) {
			t.Errorf("with %q, the console is held by %q", c.top, held)
		}
	}
	m := aServer(t)
	delete(m.top, console)
	if held := m.plan()[console].Held; held != "its backtests and studies cannot be read" {
		t.Errorf("without a word of Docker, the console is held by %q", held)
	}
	m.top[console] = running
	for name, meta := range map[string]string{"a": `{"status": "running"}`, "b": `{"status": "queued"}`, "c": `{"status": "waiting"}`, "d": `{"status": "idle"}`, "e": "{"} {
		m.write("var/lib/admin/agent/conversations/"+name+"/meta.json", meta)
	}
	if held := m.plan()[console].Held; held != "the AI agent is working on 3 requests" {
		t.Errorf("with the agent at work, the console is held by %q", held)
	}
	// What its pause holds waits for the operator's resume: the release does not.
	m.write("var/lib/admin/agent/pause.json", `{"since": "2026-12-22T09:00:00Z", "by": null}`)
	if held := m.plan()[console].Held; held != "the AI agent is working on 2 requests" {
		t.Errorf("with the agent paused, the console is held by %q", held)
	}
}

// The names it looks for are those of programs that a release has.
func TestTheConsolesChildrenAreProgramsOfARelease(t *testing.T) {
	for _, child := range slices.Concat(backtests, studies) {
		name, inGo := strings.CutPrefix(child, "/bin/")
		if !inGo {
			name = strings.ReplaceAll(strings.TrimPrefix(child, "-m "), ".", "/") + ".py"
		} else {
			name = "cmd/" + name + "/main.go"
		}
		if _, err := os.Stat(filepath.Join("..", "..", filepath.FromSlash(name))); err != nil {
			t.Error(child, "is no program:", err)
		}
	}
}

func TestTheBackupsWaitForADumpAndTheEngineForItsLiveRules(t *testing.T) {
	m := aServer(t)
	m.write(newRelease+"/deploy/pg_backup.sh", "echo another dump\n")
	m.changes(services["ta_engine1"])
	for _, dump := range []string{"pg_dump -Fc wata", "pg_restore --list x"} {
		m.top[backups] = "sh /pg_backup.sh\n" + dump
		if step := m.plan()[backups]; step.When != deploy.Pending || step.Held != "a dump is being written or checked" {
			t.Errorf("beside %s the backups' change is %s, held by %q", dump, step.When, step.Held)
		}
	}
	delete(m.top, backups)
	if step := m.plan()[backups]; step.When != deploy.Pending {
		t.Error("the backups go without a word of what they do")
	}
	m.top[backups] = "sh /pg_backup.sh"
	if m.plan()["ta_engine1"].When != deploy.Now {
		t.Error("the engine waits for nothing")
	}
	m.write("var/lib/admin/ta/rules.json", `{"rules": [{"mode": "live"}, {"mode": "shadow"}, {"mode": "live"}]}`)
	if step := m.plan()["ta_engine1"]; step.When != deploy.Pending || !strings.HasPrefix(step.Held, "2 live rules with the market open") {
		t.Errorf("with two live rules the engine's change is %s, held by %q", step.When, step.Held)
	}
	if record := m.apply(); became(record)[backups] != string(ready) || m.pins().image(backups) != backupsOurs+":"+newRelease {
		t.Error("the backups are not on their new image")
	}
	// Moved first, before anything that a dump would have to say something of.
	if remade := m.remade(); remade[0] != backups {
		t.Error("made again in this order:", remade)
	}
}

// Containers write, as root, where these are: a named pipe that nobody writes to would hold a plan for good, and an apply with
// the deploy's lock.
func TestAPipeLeftWhereItReadsHoldsNothing(t *testing.T) {
	m := aServer(t)
	for _, name := range []string{"var/lib/admin/ta/rules.json", "var/lib/admin/agent/conversations/c/meta.json", "var/log/wata-scheduler/wata-scheduler.log"} {
		m.write(name, "")
		m.must(os.Remove(m.path(name)))
		m.must(unix.Mkfifo(m.path(name), 0o600))
	}
	if step := m.plan()[console]; step.When != deploy.Now {
		t.Error("held by", step.Held)
	}
	if line := m.schedulerLine(); line != "" {
		t.Error("the scheduler's log says", line)
	}
	m.must(os.Remove(m.at.config()))
	m.must(unix.Mkfifo(m.at.config(), 0o600))
	if step := m.plan()["trader1"]; step.Change != deploy.Unchanged {
		t.Error("the trader is", step.Change)
	}
}

func TestAContainerThatDoesNotStayUpGoesBackAndTheRestWaits(t *testing.T) {
	m := aServer(t)
	m.changes(rules)
	m.now = marketClosed
	m.crash[idOf("b")] = true
	record := m.apply()
	first := m.remade()[0]
	for name, state := range became(record) {
		if want := map[bool]string{true: string(rolledBack), false: string(skipped)}[name == first]; state != want {
			t.Errorf("%s is said %s, for %s", name, state, want)
		}
	}
	if len(m.remade()) != 2 || m.pins().image(first) != onOld || m.containers[first].exited {
		t.Error(first, "is not back on what it ran:", m.remade(), m.pins().image(first))
	}
	detail := moved(record)[0].Text("detail")
	if want := "did not stay up within 180 s (exited, exit code 1); back on " + onOld; detail != want {
		t.Errorf("said %q, for %q", detail, want)
	}
	if codeOf(record) != stopped {
		t.Error("the command ends with", codeOf(record))
	}
	m.crash[idOf("a")] = true
	if detail := moved(m.apply())[0].Text("detail"); !strings.HasSuffix(detail, "back on "+onOld+", which did not stay up within 180 s (exited, exit code 1) either") {
		t.Errorf("when the one before does not stay up either: %q", detail)
	}
}

func TestAContainerThatDockerCannotMakeIsPutBack(t *testing.T) {
	m := aServer(t)
	refusals := 1
	m.meanwhile = func(words string) (*answer, error) {
		if strings.Contains(words, "--force-recreate") && refusals > 0 {
			refusals--
			return &answer{code: 1, wrong: "a line before\nno space left on device\n"}, nil
		}
		return nil, nil
	}
	step := m.step(m.apply())
	if want := "docker compose --env-file " + m.path(".env") + " failed: no space left on device; back on " + onOld; step.Text("detail") != want {
		t.Errorf("said %q, for %q", step.Text("detail"), want)
	}
	if step.Text("state") != string(rolledBack) || m.pins().image(console) != onOld {
		t.Error("it is", step.Text("state"), "on", m.pins().image(console))
	}
}

func TestAContainerNotSeenAtWorkStopsTheApplyAndStays(t *testing.T) {
	m := aServer(t)
	m.changes("internal/web/none.go", services["price_recorder1"])
	m.now = marketClosed
	m.mute["price_recorder1"] = true
	record := m.apply()
	if states := became(record); states["price_recorder1"] != string(notReady) || states[console] != string(skipped) {
		t.Error("they became", states)
	}
	want := "running on " + onNew + ", not seen at work within 180 s: no bar bucket recorded since its start yet"
	if detail := moved(record)[0].Text("detail"); detail != want {
		t.Errorf("said %q, for %q", detail, want)
	}
	if m.pins().image("price_recorder1") != onNew || codeOf(record) != stopped {
		t.Error("it is pinned to", m.pins().image("price_recorder1"), "and the command ends with", codeOf(record))
	}
	if left := moved(record)[1].Text("detail"); left != notApplied {
		t.Errorf("the one left is said %q", left)
	}
}

// A container must run on one start for a while: one that Docker starts again and again is never seen up.
func TestAContainerThatKeepsRestartingDoesNotStayUp(t *testing.T) {
	m := aServer(t)
	previous := m.containers[console].started
	looks := 0
	m.meanwhile = func(words string) (*answer, error) {
		if words == "inspect "+console {
			looks++
			m.containers[console].started = m.now.Add(-time.Second).Format(time.RFC3339Nano)
		}
		return nil, nil
	}
	started, detail, err := m.untilRunning(t.Context(), console, previous)
	if err != nil || !started.IsZero() || detail != "did not stay up within 180 s (running)" || looks != 90 {
		t.Error("it is said", detail, "after", looks, "looks:", started, err)
	}
	m.meanwhile = nil
	began := m.now
	started, detail, err = m.untilRunning(t.Context(), console, previous)
	if err != nil || started.IsZero() || detail != "running" || m.now.Sub(began) != 16*time.Second {
		t.Error("on one start, it is said", detail, "after", m.now.Sub(began), err)
	}
	// The start it had before is not a new one.
	if started, _, _ := m.untilRunning(t.Context(), console, m.containers[console].started); !started.IsZero() {
		t.Error("its start of before is taken for a new one")
	}
}

func TestHowEachServiceIsSeenAtWork(t *testing.T) {
	started := time.Unix(1_800_000_000, 0)
	row := func(at string) map[string]answer { return map[string]answer{"psql": {out: at + "\n"}} }
	queue := func(said string) map[string]answer {
		return map[string]answer{"psql": {out: "1800000000\n"}, "rabbitmqctl": {out: said}}
	}
	const config = `{"trade": {"config": {"price_recorder": {"enabled": true}}}}`
	for _, c := range []struct {
		role    string
		docker  map[string]answer
		config  string
		ready   bool
		said    string
		scripts string // the scheduler's log
	}{
		{"trader", row("1800000000.0"), config, true, "beating again", ""},
		{"trader", row("1799999999.9"), config, false, "no heartbeat of its new start yet", ""},
		{"trader", row(""), config, false, "no heartbeat of its new start yet", ""},
		{"trader", map[string]answer{"psql": {code: 1, out: "1800000001"}}, config, false, "no heartbeat of its new start yet", ""},
		{"position_monitor", queue("trading-ops\t1\n"), config, true, "beating again", ""},
		{"position_monitor", queue("trading-ops\t0\ntelegram_channel\t1\n"), config, false, "no consumer on trading-ops yet", ""},
		{"position_monitor", queue("trading-ops 2 3\n"), config, false, "no consumer on trading-ops yet", ""},
		{"position_monitor", row("1"), config, false, "no heartbeat of its new start yet", ""},
		{"telegram", queue("name\tconsumers\ntelegram_channel\t10\n"), config, true, "consuming telegram_channel", ""},
		{"telegram", queue("trading-ops\t1\n"), config, false, "no consumer on telegram_channel yet", ""},
		{"telegram", map[string]answer{"rabbitmqctl": {code: 1, out: "telegram_channel\t1\n"}}, config, false, "no consumer on telegram_channel yet", ""},
		{"web_server", map[string]answer{"http://127.0.0.1:80/latest-signals": {out: "401\n"}}, config, true, "answering (401)", ""},
		{"web_server", map[string]answer{"latest-signals": {code: 1, out: "200\n"}}, config, false, "no answer yet", ""},
		{"watchlist_manager", map[string]answer{"http://127.0.0.1:8081/healthz": {out: "200\n"}}, config, true, "answering (200)", ""},
		{"watchlist_manager", nil, `{"trade": {"config": {"watchlist_manager": {"enabled": false}}}}`, true, "running; not used by the trader (disabled in the configuration)", ""},
		{"watchlist_manager", map[string]answer{"healthz": {out: "what?\n"}}, `{"trade": {"config": {"watchlist_manager": {"enabled": 0}}}}`, false, "no answer yet", ""},
		{"scheduler", nil, config, true, "running (from its log)", "Started wata-scheduler application\nWATA scheduler is running, again\nsomething else\n"},
		{"scheduler", nil, config, false, "no line of its new start in its log yet", "WATA scheduler is running\n"},
		{"scheduler", nil, config, false, "no line of its new start in its log yet", "WATA scheduler is running, again\nWATA scheduler stopped\n"},
		{"scheduler", nil, config, false, "no line of its new start in its log yet", ""},
		{"price_recorder", row("1800000010"), config, true, "recording", ""},
		{"price_recorder", row("1"), config, false, "no bar bucket recorded since its start yet", ""},
		{"price_recorder", nil, `{"trade": {"config": {}}}`, true, "running; switched off in the configuration", ""},
		{"capital_feed", map[string]answer{"FROM capital_feed_state": {out: "1800000010\n"}}, config, true, "its state written since its start", ""},
		{"ta_engine", map[string]answer{"FROM ta_engine_state": {out: "1800000010\n"}}, config, true, "its state written since its start", ""},
		{"ta_engine", row("1"), config, false, "no state written since its start yet", ""},
		{"admin", map[string]answer{"http://127.0.0.1:8082/": {out: "200\n"}}, config, true, "answering (200)", ""},
		{"service_control", map[string]answer{"http://127.0.0.1:8090/services": {out: "401\n"}}, config, true, "answering (401)", ""},
		{backupsRole, nil, config, true, "running", ""},
	} {
		m := aServer(t)
		m.write("etc/config.json", c.config)
		m.write("var/log/wata-scheduler/wata-scheduler.log", c.scripts)
		m.docker.run = func(_ context.Context, asked command) (answer, error) {
			words := strings.Join(asked.words, " ")
			if words == "inspect "+c.role+"1" { // which program of it to ask with
				return answer{}, nil
			}
			if asked.within != shortWait {
				t.Errorf("%s: %s may take %s", c.role, words, asked.within)
			}
			for some, a := range c.docker {
				if strings.Contains(words, some) {
					return a, nil
				}
			}
			t.Errorf("%s: Docker is asked %s", c.role, words)
			return answer{code: 1}, nil
		}
		ready, said, err := m.atWork(t.Context(), &move{container: c.role + "1", role: c.role}, started, "WATA scheduler is running")
		if err != nil || ready != c.ready || said != c.said {
			t.Errorf("%s, with %v and %q: %v, %q, %v; for %v, %q", c.role, c.docker, c.scripts, ready, said, err, c.ready, c.said)
		}
	}
}

func TestTheSchedulerIsSeenByTheEndOfItsLog(t *testing.T) {
	m := aServer(t)
	m.write("var/log/wata-scheduler/wata-scheduler.log", "WATA scheduler is running\n"+strings.Repeat("a job ran\n", logTail/10+1))
	if line := m.schedulerLine(); line != "" {
		t.Errorf("read past the end of its log: %q", line)
	}
	m.write("var/log/wata-scheduler/wata-scheduler.log", strings.Repeat("a job ran\n", 10)+"WATA scheduler is running\n"+strings.Repeat("a job ran\n", logTail/10-10))
	if line := m.schedulerLine(); line != schedulerRuns {
		t.Errorf("the end of its log says %q", line)
	}
}

func TestARollbackPutsTheLastApplyBack(t *testing.T) {
	m := aServer(t)
	if said := m.refused("rollback"); said != "No apply to undo" {
		t.Errorf("without an apply: %q", said)
	}
	m.apply()
	if said := m.refused("rollback", "trader1", console, "nobody"); said != "Not moved by the last apply: nobody, trader1" {
		t.Errorf("of what it did not move: %q", said)
	}
	dumps := len(m.calls)
	if said := m.refused("rollback"); said != "" || m.pins().image(console) != onOld || m.containers[console].image != onOld {
		t.Errorf("%q, and the console is on %s", said, m.pins().image(console))
	}
	for _, c := range m.calls[dumps:] {
		if slices.Contains(c.words, "/pg_backup.sh") {
			t.Error("a way back waits for a dump")
		}
	}
	last := m.past()[1]
	if last.Text("kind") != "rollback" || last.Text("version") != newRelease || last.Text("by") != "watadeploy" {
		t.Error("written down as", last.Text("kind"), "with the files of", last.Text("version"), "by", last.Text("by"))
	}
	// Asked twice, it restarts nothing a second time.
	before := m.remade()
	if said := m.refused("rollback"); said != "The last apply is undone already: each container is on its image of before" {
		t.Errorf("asked twice: %q", said)
	}
	if !slices.Equal(m.remade(), before) {
		t.Error("asked twice, it made again", m.remade())
	}
}

func TestARollbackThatHasNothingToUndo(t *testing.T) {
	m := aServer(t)
	m.crash[idOf("b")] = true
	m.apply()
	if said := m.refused("rollback"); said != "The last apply moved no container: there is nothing to undo" {
		t.Errorf("after an apply that put everything back: %q", said)
	}
}

func TestARollbackHeldBackIsNotSaidDone(t *testing.T) {
	m := aServer(t)
	m.changes(services["trader1"])
	m.now = marketClosed
	m.apply("trader1")
	m.now = marketOpen
	code, said := m.types("rollback")
	if code != refused || !strings.Contains(said, "trader1: held: Held back: the market is open") {
		t.Errorf("it ends with %d, and says %s", code, said)
	}
	if code, _ := m.types("rollback", "--force"); code != done || m.containers["trader1"].image != onOld {
		t.Error("forced, it ends with", code, "on", m.containers["trader1"].image)
	}
}

// What it ran since the apply is what it goes back to when the image of before does not work any more.
func TestARollbackThatDoesNotStayUpGoesBackToTheImageThatRan(t *testing.T) {
	m := aServer(t)
	m.now = marketClosed
	m.apply()
	m.installs(nextOne)
	m.must(m.pin(console, ours+":"+nextOne))
	m.containers[console] = m.box(console, ours+":"+nextOne, nextOne)
	m.crash[idOf("a")] = true
	code, _ := m.types("rollback")
	last := m.past()[len(m.past())-1]
	if step := last.Objects("steps")[0]; code != stopped || step.Text("before") != ours+":"+nextOne || step.Text("after") != onOld {
		t.Error("rolled back from", step.Text("before"), "to", step.Text("after"), "and ends with", code)
	}
	if m.containers[console].id != idOf("f") || m.pins().image(console) != ours+":"+nextOne {
		t.Error("it is left on", m.containers[console].image)
	}
}

// The evening of 1.2.0: every container leaves an image that holds Python for one that does not, and may go back to it. What a
// deploy asks of each image, and of the containers made on it, is asked of a program that it holds (made.inImage and within).
func TestARollbackGoesBackToTheLastReleaseThatHeldPython(t *testing.T) {
	m := aServer(t)
	m.now = marketClosed
	m.of(oldRelease).python = true
	languages := "WATA_RUNTIME_ADMIN1=go\nWATA_RUNTIME_BACKTESTS=go\nWATA_RUNTIME_TOOLS=go\n"
	before, err := os.ReadFile(m.at.pins())
	m.must(err)
	m.must(os.WriteFile(m.at.pins(), append(before, languages...), 0o600))
	for name := range services {
		m.containers[name] = m.box(name, onOld, oldRelease)
	}
	if step := m.plan()["trader1"]; step.Change != deploy.Changed || step.Reasons.Image == "" {
		t.Error("the trader is", step)
	}
	on := func(image string) {
		t.Helper()
		for name := range services {
			if one := m.containers[name]; one.image != image || inPython(one.inspected()) != (image == onOld) {
				t.Error(name, "is on", one.image, "with", one.env)
			}
		}
		// What the last release with Python reads of them, when it is installed again.
		if kept, _ := os.ReadFile(m.at.pins()); !strings.HasSuffix(string(kept), languages) {
			t.Errorf("the pins are left so:\n%s", kept)
		}
	}
	if states := became(m.apply()); len(states) != len(services) {
		t.Error("moved:", states)
	}
	on(onNew)
	if code, said := m.types("rollback"); code != done {
		t.Errorf("the way back ends with %d, and says %s", code, said)
	}
	on(onOld)
}

func TestAFullRestart(t *testing.T) {
	m := aServer(t)
	if said := m.refused("full"); !strings.HasPrefix(said, "Held back: ") || !strings.Contains(said, "the market is open") || !m.asked("ps -a") || m.asked("down") {
		t.Errorf("at an open market: %q", said)
	}
	m.now = marketClosed
	record, err := m.full(t.Context(), errand{by: "a test", dump: true})
	if err != nil || codeOf(record) != done || len(became(record)) != len(services)+1 {
		t.Error("they became", became(record), err)
	}
	for name := range maps.Keys(services) {
		if m.pins().image(name) != onNew || m.containers[name].image != onNew {
			t.Error(name, "is on", m.containers[name].image)
		}
	}
	if first, last := moved(record)[0].Text("container"), moved(record)[len(services)].Text("container"); first != backups || last != console {
		t.Error("in this order:", first, "first,", last, "last")
	}
	if m.refused("rollback", "trader1") != "" || m.containers["trader1"].image != onOld {
		t.Error("the trader is not put back from it")
	}
	m.mute["ta_engine1"], m.crash["trader1"] = true, true
	record, err = m.full(t.Context(), errand{by: "a test", dump: true})
	if states := became(record); err != nil || states["ta_engine1"] != string(notReady) || states["trader1"] != string(failed) || states[console] != string(ready) || codeOf(record) != stopped {
		t.Error("with one that does not work and one that exits:", states, err)
	}
}

// An apply puts back what does not stay up; a full restart leaves it down, on the new release.
func TestARollbackBringsBackWhatAFullRestartLeftDown(t *testing.T) {
	m := aServer(t)
	m.now = marketClosed
	m.crash[idOf("b")] = true
	record, err := m.full(t.Context(), errand{by: "a test", dump: true})
	if states := became(record); err != nil || states["trader1"] != string(failed) || m.containers["trader1"].image != onNew {
		t.Fatal("on a release that exits at once:", states, err)
	}
	if said := m.refused("rollback", "trader1"); said != "" || m.containers["trader1"].image != onOld || m.pins().image("trader1") != onOld {
		t.Errorf("%q, and the trader is on %s", said, m.containers["trader1"].image)
	}
	if code, said := m.types("rollback"); code != done || m.containers[console].image != onOld {
		t.Errorf("for them all it ends with %d, and says %s", code, said)
	}
}

func TestAFullRestartCutShortBeforeItStoppedAnythingMovedNothing(t *testing.T) {
	m := aServer(t)
	m.now = marketClosed
	m.meanwhile = func(words string) (*answer, error) {
		if strings.Contains(words, "/pg_backup.sh now") {
			return nil, context.Canceled
		}
		return nil, nil
	}
	code, said := m.types("full")
	if code != stopped || !strings.HasSuffix(said, "watadeploy: stopped by hand (watastatus says what runs)\n") {
		t.Errorf("it ends with %d, and says %s", code, said)
	}
	record := m.past()[0]
	if record.Text("error") != "cut short: stopped by hand" || record.Get("done") != true {
		t.Error("written down as", record.Text("error"))
	}
	for _, step := range record.Objects("steps") {
		if step.Text("state") != string(skipped) || step.Text("detail") != notApplied {
			t.Error(step.Text("container"), "is said", step.Text("state"), step.Text("detail"))
		}
	}
	if said := m.refused("rollback"); said != "The last apply moved no container: there is nothing to undo" {
		t.Errorf("a rollback of it: %q", said)
	}
	if m.pins().image(console) != onOld {
		t.Error("the pins are those of a restart that was not made")
	}
}

// The backups' script ends with an error when it made no dump. An apply that took it for one replaced everything, without a copy
// of the database to go back to.
func TestADatabaseThatCannotBeCopiedStopsTheReleaseBeforeAnythingIsTouched(t *testing.T) {
	const why = "docker exec pg_backup1 sh failed: pg_dump: error: could not write to output file: No space left on device"
	for _, kind := range []string{"apply", "full"} {
		m := aServer(t)
		m.now = marketClosed
		m.meanwhile = func(words string) (*answer, error) {
			if strings.HasSuffix(words, "/pg_backup.sh now") {
				return &answer{code: 1, wrong: "pg_dump: a line before\npg_dump: error: could not write to output file: No space left on device\n"}, nil
			}
			return nil, nil
		}
		refusal := "Nothing was replaced: the database could not be copied first (on the server, watadeploy " + kind + " --no-dump does without): " + why
		if code, said := m.types(kind, "--force"); code != refused || !strings.HasSuffix(said, "\nwatadeploy: "+refusal+"\n") {
			t.Errorf("%s ends with %d, and says:\n%s", kind, code, said)
		}
		if m.asked("--force-recreate") || m.asked("down") || m.pins().image(console) != onOld || m.containers[console].image != onOld {
			t.Error(kind, "touched something all the same")
		}
		record := m.past()[0]
		if record.Text("error") != refusal || record.Get("done") != true || m.readStatus().Get("applying") != nil {
			t.Error(kind, "is written down as", record.Text("error"))
		}
		for _, step := range record.Objects("steps") {
			if step.Text("state") != string(skipped) || step.Text("detail") != notApplied {
				t.Error(kind, step.Text("container"), "is said", step.Text("state"), step.Text("detail"))
			}
		}

		// Without the copy, as asked in so many words.
		if code, said := m.types(kind, "--no-dump"); code != done || m.containers[console].image != onNew {
			t.Errorf("%s --no-dump ends with %d, and says:\n%s", kind, code, said)
		}
		// The way back never waits for one.
		if code, said := m.types("rollback", console); code != done || m.containers[console].image != onOld {
			t.Errorf("a rollback ends with %d, and says:\n%s", code, said)
		}
	}

	// From the console's page, which says what to do.
	m := aServer(t)
	m.meanwhile = func(words string) (*answer, error) {
		if strings.HasSuffix(words, "/pg_backup.sh now") {
			return &answer{code: 1, wrong: "pg_dump: error: could not write to output file: No space left on device\n"}, nil
		}
		return nil, nil
	}
	m.asks(idIs("1"), "force", true)
	m.serves()
	state, detail := m.says(idIs("1"))
	if state != "refused" || !strings.HasPrefix(detail, "Nothing was replaced: ") || !strings.HasSuffix(detail, why) || len(m.remade()) > 0 {
		t.Errorf("asked from the console, it is %s: %q", state, detail)
	}
}

func TestOneApplyAtATime(t *testing.T) {
	m := aServer(t)
	m.apply()
	free, err := hold(m.at.lock(), false)
	m.must(err)
	for _, words := range [][]string{{"apply"}, {"rollback"}, {"full"}, {"prune"}} {
		if said := m.refused(words...); said != "Another apply is under way: one at a time" {
			t.Errorf("%s beside another: %q", words, said)
		}
	}
	// What it says of itself is not touched by who reads beside it, and is closed by the first who comes once it is gone.
	m.must(m.tell(t.Context(), news{applying: pyjson.Obj("id", "a", "done", false, "steps", []any{})}))
	m.must(m.tell(t.Context(), news{}))
	if m.readStatus().In("applying").Text("id") != "a" || len(m.past()) != 1 {
		t.Error("an apply under way is said cut short by who reads beside it")
	}
	free()
	m.must(m.tell(t.Context(), news{}))
	if m.readStatus().Get("applying") != nil || m.past()[1].Text("id") != "a" || m.readStatus().In("last").Text("id") != "a" {
		t.Error("an apply that was cut short is still said under way")
	}
}

// What a killed command leaves: a status that says an apply runs, and no line in the history.
func TestAnApplyThatWasKilledIsTheOneARollbackUndoes(t *testing.T) {
	m := aServer(t)
	m.killed(console, onNew, func() { m.apply(console) })
	if len(m.past()) != 0 || m.readStatus().In("applying").Objects("steps")[0].Text("state") != string(starting) {
		t.Fatal("the kill left something else")
	}
	if said := m.refused("rollback"); said != "" || m.containers[console].image != onOld {
		t.Errorf("%q, and the console is on %s", said, m.containers[console].image)
	}
	record := m.past()[0]
	step := record.Objects("steps")[0]
	if record.Text("error") != "cut short: the command ended before it was done" || record.Get("done") != true ||
		step.Text("state") != string(notReady) || step.Text("detail") != "being moved when the command ended" {
		t.Error("the one that was killed is said", record.Text("error"), step.Text("state"), step.Text("detail"))
	}
}

// killed does something until it has made a container again, and no more: the files are put back as they were then.
func (m *made) killed(name, image string, doing func()) {
	m.t.Helper()
	type left struct{ status, pins, history []byte }
	read := func() (l left) {
		l.status, _ = os.ReadFile(m.at.status())
		l.pins, _ = os.ReadFile(m.at.pins())
		l.history, _ = os.ReadFile(m.at.history())
		return l
	}
	var then left
	m.meanwhile = func(string) (*answer, error) {
		if m.readStatus().In("applying").Objects("steps") != nil && m.readStatus().In("applying").Objects("steps")[0].Text("state") == string(starting) {
			then = read()
			m.meanwhile = nil
		}
		return nil, nil
	}
	doing()
	if then.status == nil {
		m.t.Fatal("it was never watched")
	}
	for path, text := range map[string][]byte{m.at.status(): then.status, m.at.pins(): then.pins, m.at.history(): then.history} {
		m.must(os.Remove(path))
		if text != nil {
			m.must(os.WriteFile(path, text, 0o600))
		}
	}
	m.containers[name] = m.box(name, image, newRelease)
}

func TestAnErrorIsWrittenDownByItsKind(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{refusal("docker ps failed: no daemon"), "docker ps failed: no daemon"},
		{context.Canceled, "cut short: stopped by hand"},
		{&os.PathError{Op: "open", Path: "x", Err: unix.ENOSPC}, "cut short: OSError"},
		{&os.PathError{Op: "open", Path: "x", Err: unix.EACCES}, "cut short: PermissionError"},
		{&deploy.Crash{Kind: "AttributeError", Said: "x"}, "cut short: AttributeError"},
		{&pyjson.SyntaxError{}, "cut short: JSONDecodeError"},
		{pyjson.ErrTooDeep, "cut short: RecursionError"},
		{errors.New("anything else"), "cut short: ValueError"},
	} {
		if got := whyEnded(c.err); got != c.want {
			t.Errorf("%v is written %q, for %q", c.err, got, c.want)
		}
	}
}
