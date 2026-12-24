package release

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
)

const engine = "ta_engine1"

// withGo is a server whose newest release, which one container runs already, holds a Go program of its service. The market is
// closed.
func withGo(t *testing.T, container string) *made {
	t.Helper()
	m := aServer(t)
	m.now = marketClosed
	m.inGo(container, newRelease)
	m.runs(container, newRelease, deploy.Python)
	return m
}

func TestAServiceIsRunInGoThenInPythonAgain(t *testing.T) {
	m := withGo(t, engine)
	record := m.switches(engine, deploy.Go)
	step := m.step(record)
	if record.Text("kind") != "runtime" || step.Text("state") != string(ready) || step.Text("before") != onNew || step.Text("after") != onNew ||
		step.Text("runtime_before") != deploy.Python || step.Text("runtime_after") != deploy.Go {
		t.Error("it is written down as", string(pyjson.MustMarshal(record, pyjson.Style{})))
	}
	// That container alone, its pin beside its image's.
	if !slices.Equal(m.remade(), []string{engine}) || m.pins().language(engine) != deploy.Go || m.containers[engine].language != deploy.Go {
		t.Error("made again:", m.remade(), "and pinned to", m.pins().language(engine))
	}
	if !slices.Contains(m.lines, engine+": python → go on "+onNew) {
		t.Error("it said", m.lines)
	}
	for _, one := range m.readStatus().Objects("containers") {
		if want := map[bool]string{true: deploy.Go, false: deploy.Python}[one.Text("container") == engine]; one.Text("runtime") != want {
			t.Error(one.Text("container"), "is said to run", one.Text("runtime"))
		}
	}
	if len(moved(m.switches(engine, deploy.Go))) != 0 || !slices.Contains(m.lines, engine+" runs go already") {
		t.Error("asked again, it moves something, or says nothing")
	}
	// Back by the same command, and as if nothing had been.
	if state := m.step(m.switches(engine, deploy.Python)).Text("state"); state != string(ready) || m.containers[engine].language != deploy.Python {
		t.Error("back in Python it is", state)
	}
	if m.pins().Has(languageVariable(engine)) {
		t.Error("its pin says Python, which is the compose file's own")
	}
}

// A release that changes one language alone is nothing to a container that runs the other: the switch brings it.
func TestAServiceGoesToGoOnTheNewestReleaseAndBackWithItsNewestPython(t *testing.T) {
	m := aServer(t)
	m.now = marketClosed
	m.inGo(engine, oldRelease, newRelease)
	m.changes("cmd/" + engine + ".go")
	if change := m.plan()[engine].Change; change != deploy.Unchanged {
		t.Error("the engine in Python is", change)
	}
	step := m.step(m.switches(engine, deploy.Go))
	if step.Text("state") != string(ready) || step.Text("before") != onOld || step.Text("after") != onNew || m.pins().image(engine) != onNew {
		t.Error("it goes to Go from", step.Text("before"), "to", step.Text("after"), step.Text("state"))
	}
	// The other way: a fix of its Python alone, which nothing says to a container in Go.
	m.installs(nextOne)
	m.of(nextOne).runs[engine+" "+deploy.Go] = []string{"cmd/" + engine + ".go"}
	m.changes(services[engine])
	if change := m.plan()[engine].Change; change != deploy.Unchanged {
		t.Error("the engine in Go is", change)
	}
	if step := m.step(m.switches(engine, deploy.Python)); step.Text("state") != string(ready) || step.Text("after") != ours+":"+nextOne {
		t.Error("it goes back on", step.Text("after"), step.Text("state"))
	}
}

func TestAChangeThatWaitsIsAppliedBeforeAServiceGoesToGoAndNeverKeepsItFromPython(t *testing.T) {
	m := aServer(t)
	m.now = marketClosed
	m.inGo(engine, oldRelease, newRelease)
	m.changes(services[engine])
	want := newRelease + " changes " + engine + ", which waits for it: apply that first (watadeploy apply --services " + engine + ")"
	if said := m.refused("runtime", engine, "go", "--force"); said != want {
		t.Errorf("before the change is applied: %q", said)
	}
	if len(m.remade()) > 0 || m.pins().language(engine) != deploy.Python {
		t.Error("made again:", m.remade())
	}
	m.apply(engine)
	if state := m.step(m.switches(engine, deploy.Go)).Text("state"); state != string(ready) {
		t.Error("once it is, the engine in Go is", state)
	}
	// In Go, a release that changes it: the way back waits for nothing, on the image it runs.
	m.installs(nextOne)
	m.of(nextOne).runs[engine+" "+deploy.Go] = []string{"cmd/" + engine + ".go"}
	m.changes("cmd/" + engine + ".go")
	if change := m.plan()[engine].Change; change != deploy.Changed {
		t.Error("the engine in Go is", change)
	}
	if step := m.step(m.switches(engine, deploy.Python)); step.Text("state") != string(ready) || step.Text("after") != onNew {
		t.Error("it goes back on", step.Text("after"), step.Text("state"))
	}
}

func TestAChangeOfLanguageHeldBackIsRefusedAndWrittenDownNowhere(t *testing.T) {
	m := withGo(t, "trader1")
	before := *m.containers["trader1"]
	m.now = marketOpen
	if said := m.refused("runtime", "trader1", "go"); said != "trader1 is held back: the market is open by WATA's hours" {
		t.Errorf("at an open market: %q", said)
	}
	m.now, m.positions = marketClosed, "1"
	if code, said := m.types("runtime", "trader1", "go"); code != refused || said != "watadeploy: trader1 is held back: 1 position open\n" {
		t.Errorf("with a position open it ends with %d, and says %q", code, said)
	}
	if *m.containers["trader1"] != before || m.pins().language("trader1") != deploy.Python || len(m.past()) > 0 || m.readStatus().Has("last") {
		t.Error("it left something behind")
	}
	// Forced, it goes, and the history says so.
	if code, _ := m.types("runtime", "trader1", "go", "--force"); code != done || m.past()[0].Get("force") != true {
		t.Error("forced, it ends with", code)
	}
}

func TestAPositionOpenedWhileTheDatabaseIsDumpedHoldsAChangeOfLanguageBack(t *testing.T) {
	m := withGo(t, "trader1")
	m.meanwhile = func(words string) (*answer, error) {
		if strings.HasSuffix(words, "/pg_backup.sh now") {
			m.positions = "1"
		}
		return nil, nil
	}
	if code, _ := m.types("runtime", "trader1", "go"); code != refused {
		t.Error("it ends with", code)
	}
	step := m.past()[0].Objects("steps")[0]
	if step.Text("state") != string(heldBack) || step.Text("detail") != "Held back: 1 position open" || len(m.remade()) > 0 {
		t.Error("the trader is", step.Text("state"), step.Text("detail"), m.remade())
	}
}

func TestAChangeOfLanguageAsksFirstWhetherItTakesTheConfiguration(t *testing.T) {
	m := withGo(t, engine)
	m.refuses[onNew+" go"] = "REFUSED ValueError: Missing required x"
	want := onNew + " would not start on config.json in Go: ValueError: Missing required x"
	if said := m.refused("runtime", engine, "go"); said != want || len(m.remade()) > 0 || len(m.past()) > 0 {
		t.Errorf("%q, and made again: %v", said, m.remade())
	}
	delete(m.refuses, onNew+" go")
	m.switches(engine, deploy.Go)
	// The way back too, unless it is forced: a check that fails for its own reasons must not keep a service in Go.
	m.refuses[onNew+" python"] = "Traceback"
	if said := m.refused("runtime", engine, "python"); said != onNew+" would not start on config.json in Python: could not be checked (exit code 1)" {
		t.Errorf("the way back: %q", said)
	}
	if said := m.refused("runtime", engine, "python", "--force"); said != "" || m.containers[engine].language != deploy.Python {
		t.Errorf("forced: %q, in %s", said, m.containers[engine].language)
	}
}

// Even one that runs without being seen at work goes back: it was at work in the language it had.
func TestAServiceThatDoesNotWorkInGoGoesBackToPython(t *testing.T) {
	for _, does := range []func(m *made){
		func(m *made) { m.crash[engine+" go"] = true },
		func(m *made) { m.mute[engine+" go"] = true },
	} {
		m := aServer(t)
		m.now = marketClosed
		m.inGo(engine, newRelease)
		pinned, _ := os.ReadFile(m.at.pins())
		does(m)
		step := m.step(m.switches(engine, deploy.Go))
		if step.Text("state") != string(rolledBack) || !strings.HasSuffix(step.Text("detail"), "; back on python on "+onOld) {
			t.Error("it is", step.Text("state"), step.Text("detail"))
		}
		if one := m.containers[engine]; one.language != deploy.Python || one.image != onOld || one.exited {
			t.Error("it is left in", one.language, "on", one.image)
		}
		// Its language and its image: on trial until it is at work, the pins never said them.
		if left, _ := os.ReadFile(m.at.pins()); string(left) != string(pinned) {
			t.Errorf("the pins are left so:\n%s", left)
		}
	}
}

// A compose that would let the pins' file count before the command's variables.
func TestAContainerThatComesBackInAnotherLanguageThanAskedIsNoChangeOfLanguage(t *testing.T) {
	m := withGo(t, engine)
	asks := m.docker.run
	m.docker.run = func(ctx context.Context, c command) (answer, error) {
		c.given = nil
		return asks(ctx, c)
	}
	step := m.step(m.switches(engine, deploy.Go))
	if want := "made again in python on " + onNew + " instead; back on python on " + onNew; step.Text("state") != string(rolledBack) || step.Text("detail") != want {
		t.Errorf("it is %s: %q", step.Text("state"), step.Text("detail"))
	}
}

func TestAChangeOfLanguageStoppedByHandIsUndone(t *testing.T) {
	m := withGo(t, "trader1")
	watched := false
	m.meanwhile = func(words string) (*answer, error) {
		if !watched && strings.Contains(words, "service = 'trader'") {
			watched = true
			return nil, context.Canceled
		}
		return nil, nil
	}
	code, said := m.types("runtime", "trader1", "go")
	if code != stopped || !strings.Contains(said, "stopped by hand") || !strings.Contains(said, "trader1: cut short before it was seen at work; back on python on "+onNew) {
		t.Errorf("it ends with %d, and says %s", code, said)
	}
	if m.containers["trader1"].language != deploy.Python || m.pins().language("trader1") != deploy.Python || m.readStatus().Get("applying") != nil {
		t.Error("it is left in", m.containers["trader1"].language)
	}
	if record := m.past()[0]; record.Text("error") != "cut short: stopped by hand" || record.Objects("steps")[0].Text("state") != string(rolledBack) {
		t.Error("written down as", record.Text("error"))
	}
}

// A disk that is full ends it as Ctrl+C does.
func TestAChangeOfLanguageThatCannotBeWrittenDownIsUndone(t *testing.T) {
	m := withGo(t, "trader1")
	m.meanwhile = func(words string) (*answer, error) {
		if strings.Contains(words, "service = 'trader'") {
			m.meanwhile = nil
			return nil, &os.PathError{Op: "write", Path: "x", Err: unix.ENOSPC}
		}
		return nil, nil
	}
	if code, said := m.types("runtime", "trader1", "go"); code != refused || !strings.HasSuffix(said, "watadeploy: write x: no space left on device\n") {
		t.Errorf("it ends with %d, and says %s", code, said)
	}
	if m.containers["trader1"].language != deploy.Python || m.past()[0].Text("error") != "cut short: OSError" {
		t.Error("it is left in", m.containers["trader1"].language, "and written down as", m.past()[0].Text("error"))
	}
}

func TestAChangeOfLanguageThatWasKilledIsSeenAndTheNextApplyPutsItBack(t *testing.T) {
	m := withGo(t, "trader1")
	m.killed("trader1", onNew, deploy.Go, func() { m.switches("trader1", deploy.Go) })
	// What the kill left: the pins on what worked, and a status that says an apply runs.
	if m.pins().Has(languageVariable("trader1")) || len(m.past()) > 0 || m.readStatus().In("applying").Len() == 0 {
		t.Fatal("the kill left something else")
	}
	want := "trader1: go, on trial when a switch was cut short: its pin says python, which the next apply puts back"
	if code, said := m.types("runtime"); code != done || !strings.Contains(said, want) {
		t.Errorf("it ends with %d, and says %s", code, said)
	}
	// Any command that writes the status says it over, once, and what the container runs.
	m.types("plan")
	m.types("status")
	status := m.readStatus()
	if status.Get("applying") != nil || len(m.past()) != 1 || status.In("last").Text("error") != "cut short: the command ended before it was done" {
		t.Error("it is not said over, or more than once:", len(m.past()), "times")
	}
	trader := m.plan()["trader1"]
	if trader.Change != deploy.Changed || trader.When != deploy.Now || trader.Reasons.Language != "it runs Go and its pin says Python: a switch was cut short" {
		t.Error("the trader is", trader.Change, trader.When, trader.Reasons)
	}
	if became(m.apply())["trader1"] != string(ready) || m.containers["trader1"].language != deploy.Python {
		t.Error("the next apply leaves it in", m.containers["trader1"].language)
	}
}

func TestAChangeOfLanguageThatWasKilledMayBeAskedAgainOrUndone(t *testing.T) {
	for _, language := range []string{deploy.Go, deploy.Python} {
		m := withGo(t, "trader1")
		m.killed("trader1", onNew, deploy.Go, func() { m.switches("trader1", deploy.Go) })
		step := m.step(m.switches("trader1", language))
		if step.Text("state") != string(ready) || step.Text("runtime_after") != language || step.Text("runtime_before") == language {
			t.Error("to", language, "it is", step.Text("state"), "from", step.Text("runtime_before"))
		}
		if m.containers["trader1"].language != language || m.pins().language("trader1") != language || len(m.past()) != 2 {
			t.Error("it runs", m.containers["trader1"].language, "and its pin says", m.pins().language("trader1"))
		}
	}
}

func TestAServiceThatStoppedInGoGoesBackToPythonAndIsNotPutInGo(t *testing.T) {
	m := withGo(t, engine)
	m.switches(engine, deploy.Go)
	m.containers[engine].exited = true
	if state := m.step(m.switches(engine, deploy.Python)).Text("state"); state != string(ready) || m.containers[engine].exited {
		t.Error("the way back of one that stopped is", state)
	}
	m.containers[engine].exited = true
	if said := m.refused("runtime", engine, "go"); said != engine+" does not run here" {
		t.Errorf("one that stopped: %q", said)
	}
	delete(m.containers, engine)
	if said := m.refused("runtime", engine, "python"); said != engine+" does not run here" {
		t.Errorf("one that is not there: %q", said)
	}
}

func TestNoContainerIsPutInGoOnAnImageThatHoldsNoGoVersionOfIt(t *testing.T) {
	m := aServer(t)
	m.now = marketClosed
	for _, c := range []struct{ container, language, want string }{
		{"trader1", "go", onNew + " holds no Go version of it"},
		{"postgres1", "go", "Not a container of WATA's: postgres1"},
		{backups, "go", "Not a container of WATA's: pg_backup1"},
	} {
		if said := m.refused("runtime", c.container, c.language, "--force"); said != c.want {
			t.Errorf("%s in %s: %q, for %q", c.container, c.language, said, c.want)
		}
	}
	if _, err := m.switchTo(t.Context(), "rust", "trader1", errand{}); err == nil || err.Error() != "Not a language of WATA's: rust (python or go)" {
		t.Error("in rust:", err)
	}
	if len(m.remade()) > 0 || len(m.past()) > 0 {
		t.Error("made again:", m.remade())
	}
}

func TestAContainerInGoNeverMovesToAReleaseWithoutItsGoVersion(t *testing.T) {
	m := withGo(t, "trader1")
	m.switches("trader1", deploy.Go)
	m.installs(nextOne)
	if trader := m.plan()["trader1"]; trader.Change != deploy.Changed || trader.Reasons.Unknown != "this release holds no Go version of it" {
		t.Error("the trader is", trader.Change, trader.Reasons)
	}
	const why = "holds no Go version of it: watadeploy runtime trader1 python first"
	record := m.apply()
	if became(record)["trader1"] != string(heldBack) || became(record)[console] != string(ready) {
		t.Error("they became", became(record))
	}
	if said := m.refused("full", "--force"); said != "trader1: "+ours+":"+nextOne+" "+why {
		t.Errorf("a full restart: %q", said)
	}
	if m.containers["trader1"].image != onNew || m.asked("down") {
		t.Error("it is on", m.containers["trader1"].image)
	}
	// Its language is kept when the release has it, the image alone moving.
	m.inGo("trader1", nextOne)
	m.changes("cmd/trader1.go")
	step := moved(m.apply())[0]
	if step.Text("container") != "trader1" || step.Text("state") != string(ready) || step.Has("runtime_after") {
		t.Error(step.Text("container"), "is", step.Text("state"))
	}
	if one := m.containers["trader1"]; one.language != deploy.Go || one.image != ours+":"+nextOne {
		t.Error("it runs", one.image, "in", one.language)
	}
}

func TestAContainerIsComparedInTheLanguageItRuns(t *testing.T) {
	m := withGo(t, engine)
	m.switches(engine, deploy.Go)
	m.installs(nextOne)
	m.inGo(engine, nextOne)
	m.changes(services[engine]) // a file of its Python: it runs none of it
	if change := m.plan()[engine].Change; change != deploy.Unchanged {
		t.Error("with its Python changed, it is", change)
	}
	m.changes("cmd/" + engine + ".go")
	if found := m.plan(); found[engine].Change != deploy.Changed || !slices.Equal(found[engine].Reasons.Code, []string{"cmd/" + engine + ".go"}) ||
		found["trader1"].Change != deploy.Unchanged {
		t.Error("with its Go changed, it is", found[engine].Change, found[engine].Reasons, "and the trader", found["trader1"].Change)
	}
	// The Python that it left runs nowhere: another version of it is nothing to say, and another Go is optional.
	m.inGo(engine, nextOne)
	m.of(nextOne).files["cmd/"+engine+".go"] = "1"
	m.of(nextOne).python, m.of(nextOne).golang = "3.15.0", "go1.28.0"
	found := m.plan()
	if found[engine].Change != deploy.Optional || !strings.Contains(found[engine].Reasons.Platform, "Go 1.28.0") {
		t.Error("with another platform, it is", found[engine].Change, found[engine].Reasons)
	}
	if !strings.Contains(found["trader1"].Reasons.Platform, "Python 3.15.0") {
		t.Error("the trader's platform is", found["trader1"].Reasons)
	}
}

// The trader in Go, and what shares its rules in Python: its Go and their Python have no file in common.
func TestAFixMadeInBothLanguagesMovesTheContainersOfBothTogether(t *testing.T) {
	m := withGo(t, "trader1")
	m.switches("trader1", deploy.Go)
	m.installs(nextOne)
	m.inGo("trader1", nextOne)
	m.changes(rules, "cmd/trader1.go")
	m.now = marketOpen
	found := m.plan()
	if trader := found["trader1"]; !strings.Contains(trader.Held, "market") || trader.Group == 0 || trader.Group != found[console].Group {
		t.Error("the trader is of the group", trader.Group, "and the console of", found[console].Group)
	}
	if found[console].When != deploy.Pending || !slices.Contains(found[console].HeldWith, "trader1") {
		t.Error("the console is", found[console].When, "with", found[console].HeldWith)
	}
	// A change of the Go alone is the trader's own: the console, which changes too, need not wait for it.
	m.of(nextOne).files[rules] = "r1"
	if found := m.plan(); found["trader1"].When != deploy.Pending || found[console].When != deploy.Now {
		t.Error("the trader is", found["trader1"].When, "and the console", found[console].When)
	}
}

func TestTheBacktestsHaveALanguageOfTheirOwnWhichTheConsoleReadsAsItStarts(t *testing.T) {
	m := aServer(t)
	m.now = marketClosed
	if said := m.refused("runtime", "backtests", "both"); said != onOld+" holds no Go program to make backtests with" {
		t.Errorf("on an image without the program: %q", said)
	}
	m.makesBacktests(oldRelease, newRelease)
	want := m.pins().Clone().Set("WATA_RUNTIME_BACKTESTS", "both")
	record := m.switches("backtests", "both")
	// The console alone, on the image and in the language it had: what waits for the newest release still waits.
	step := m.step(record)
	if record.Text("kind") != "runtime" || step.Text("container") != console || step.Text("state") != string(ready) ||
		step.Text("before") != onOld || step.Text("after") != onOld || step.Text("backtests_before") != deploy.Python ||
		step.Text("backtests_after") != "both" || step.Has("runtime_after") {
		t.Error("it is written down as", string(pyjson.MustMarshal(record, pyjson.Style{})))
	}
	if !slices.Equal(m.remade(), []string{console}) || m.containers[console].language != deploy.Python || !pyjson.Equal(m.pins().Object, want) {
		t.Error("made again:", m.remade(), "in", m.containers[console].language, "and the pins say", string(pyjson.MustMarshal(m.pins().Object, pyjson.Style{})))
	}
	if !slices.Contains(m.lines, "admin1: its backtests python → both, on "+onOld) {
		t.Error("it said", m.lines)
	}
	if code, said := m.types("runtime"); code != done || !strings.HasSuffix(said, "backtests: both\ntools: python\n") {
		t.Errorf("it ends with %d, and says %s", code, said)
	}
	if len(moved(m.switches("backtests", "both"))) != 0 || !slices.Contains(m.lines, "The backtests are made in both already") || len(m.remade()) != 1 {
		t.Error("asked again, it moves something, or says nothing")
	}
	// An apply leaves it, and so does a rollback.
	if state := m.step(m.apply(console)).Text("state"); state != string(ready) || m.pins().language("backtests") != "both" {
		t.Error("after an apply, which is", state, "they are made in", m.pins().language("backtests"))
	}
	if said := m.refused("rollback"); said != "" || m.pins().image(console) != onOld || m.pins().language("backtests") != "both" {
		t.Errorf("after a rollback (%q), they are made in %s", said, m.pins().language("backtests"))
	}
	if code, said := m.types("runtime", "backtests", "python"); code != done || m.pins().Has("WATA_RUNTIME_BACKTESTS") {
		t.Errorf("back in Python it ends with %d, and says %s", code, said)
	}
	if code, said := m.types("runtime", "backtests"); code != refused || said != "watadeploy: Which language for backtests: python or go?\n" {
		t.Errorf("without a language it ends with %d, and says %q", code, said)
	}
}

func TestTheBacktestsChangeOfLanguageIsHeldBackAndUndoneAsTheOthersAre(t *testing.T) {
	m := aServer(t)
	m.makesBacktests(oldRelease)
	m.now = marketClosed
	alone := m.top[console]
	m.top[console] = alone + "\n/app/bin/wata-turbo-model calibrate --from 2027-01-04"
	if said := m.refused("runtime", "backtests", "go"); said != "admin1 is held back: 1 backtest running" || len(m.remade()) > 0 || len(m.past()) > 0 {
		t.Errorf("with one running: %q, and made again: %v", said, m.remade())
	}
	if said := m.refused("runtime", "backtests", "go", "--force"); said != "" || m.past()[0].Get("force") != true {
		t.Errorf("forced: %q", said)
	}
	m.top[console] = alone + "\npython -u -m src.backtest.run --run /app/var/lib/backtests/_go/work/python"
	m.switches("backtests", deploy.Python)
	pinned, _ := os.ReadFile(m.at.pins())

	// Running without being seen at work, it stays, as after any apply: its service is in the language it was in.
	m.mute[console] = true
	if state := m.step(m.switches("backtests", deploy.Go)).Text("state"); state != string(notReady) || m.pins().language("backtests") != deploy.Go {
		t.Error("not seen at work, the console is", state, "and its backtests made in", m.pins().language("backtests"))
	}
	delete(m.mute, console)
	m.switches("backtests", deploy.Python)
	m.crash[console+" "+deploy.Python] = true
	step := m.step(m.switches("backtests", deploy.Go))
	if left, _ := os.ReadFile(m.at.pins()); step.Text("state") != string(rolledBack) || string(left) != string(pinned) {
		t.Errorf("a console that does not stay up is %s, and the pins are left so:\n%s", step.Text("state"), left)
	}
	if said := m.refused("runtime", "backtests", "both"); said != "admin1, which makes the backtests, does not run here" {
		t.Errorf("one that does not run: %q", said)
	}
	if said := m.refused("runtime", "trader1", "both"); said != "Not a language of WATA's: both (python or go)" {
		t.Errorf("a service in both: %q", said)
	}
	if _, err := m.switchTo(t.Context(), "rust", "backtests", errand{}); err == nil || err.Error() != "Not a language of the backtests: rust (python, go or both)" {
		t.Error("in rust:", err)
	}
}

func TestWatadeployRuntimeSaysTheLanguagesAndChangesOne(t *testing.T) {
	m := withGo(t, engine)
	if code, said := m.types("runtime"); code != done || !strings.Contains(said, engine+": python\n") || !strings.Contains(said, "trader1: python\n") {
		t.Errorf("it ends with %d, and says %s", code, said)
	}
	if code, said := m.types("runtime", engine); code != refused || said != "watadeploy: Which language for "+engine+": python or go?\n" {
		t.Errorf("without a language it ends with %d, and says %q", code, said)
	}
	if code, said := m.types("runtime", engine, "go"); code != done || !strings.HasSuffix(said, "  "+engine+": ready: its state written since its start\n") {
		t.Errorf("it ends with %d, and says %s", code, said)
	}
	if code, said := m.types("plan"); code != done || !strings.Contains(said, "[Go]\n") || strings.Count(said, "[Go]") != 1 {
		t.Errorf("it ends with %d, and says %s", code, said)
	}
	m.mute[engine+" python"] = true
	if code, _ := m.types("runtime", engine, "python"); code != stopped {
		t.Error("when it goes back to Go it ends with", code)
	}
}
