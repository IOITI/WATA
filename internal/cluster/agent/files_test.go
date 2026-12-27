package agent

import (
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/mirror"
)

func (s *server) removes(name string) {
	s.t.Helper()
	if err := os.Remove(filepath.Join(s.base, name)); err != nil {
		s.t.Fatal(err)
	}
}

// keptAside is what a server kept of its own, in the one folder that there is of that.
func (s *server) keptAside(name string) string {
	s.t.Helper()
	all, err := filepath.Glob(filepath.Join(s.folder, asideFolder, "*"))
	if err != nil || len(all) != 1 {
		s.t.Fatalf("%q, %v", all, err)
	}
	text, _ := os.ReadFile(filepath.Join(all[0], name))
	return string(text)
}

// srv2 takes over before it has all of the history. srv1 comes back, with the only copy of some of it, and with what it wrote
// last, which srv2 never saw.
func TestWhatTheNextLeaderNeverHadIsNotLostWithIt(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	a.creates(ByBucket)
	a.keepsFile("var/lib/backtests/runs/1/summary.json", "a run")
	a.keepsFile("var/lib/price_history/us100/1.csv.gz", "prices")
	a.keepsFile("var/lib/admin/ta/rules.json", "rules")
	a.keepsFile("var/lib/admin/old.json", "old")
	a.keepsFile("etc/config.json", "{}")
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.keepsFile("elsewhere/2.csv.gz", "no part of what is copied")
	if err := errors.Join(os.MkdirAll(filepath.Join(b.base, "var/lib/price_history"), 0o755), os.Symlink("../../../elsewhere", filepath.Join(b.base, "var/lib/price_history/us100"))); err != nil {
		t.Fatal(err)
	}
	b.run(bucket, data.has("srv2", false))
	until(t, "srv2 is ready, and says what it lacks", func() bool {
		s := b.state()
		return s.Ready == "srv2" && !s.Files["settings"].At.IsZero() && strings.Contains(s.Files["history"].Error, "us100")
	})
	if s := b.state(); !s.Files["history"].At.IsZero() {
		t.Errorf("it says that it has all of it: %+v", s.Files)
	}
	if err := a.tell("/give", named{"srv2"}, nil); err == nil || !strings.Contains(err.Error(), "(history)") {
		t.Errorf("the lead is given to a server that lacks files: %v", err)
	}
	data.stops("srv1")
	a.stop()
	a.keepsFile("var/lib/admin/ta/rules.json", "rules, changed at the last moment")
	a.keepsFile("etc/late.json", "late")
	until(t, "srv2 leads", b.acts)
	b.removes("var/lib/backtests/runs/1/summary.json") // as though it had not come yet
	b.removes("var/lib/admin/old.json")
	b.keepsFile("var/lib/admin/new.json", "new")
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 has what srv2 has", func() bool {
		s := a.state()
		return s.Leader == "srv2" && !s.Files["settings"].At.IsZero() && !s.Files["history"].At.IsZero()
	})
	for name, text := range map[string]string{
		"var/lib/backtests/runs/1/summary.json": "a run", "var/lib/price_history/us100/1.csv.gz": "prices", // srv2 has not all of these
		"var/lib/admin/ta/rules.json": "rules", "var/lib/admin/new.json": "new", "var/lib/admin/old.json": "", "etc/late.json": "",
	} {
		if is := a.file(name); is != text {
			t.Errorf("%s: %q, not %q", name, is, text)
		}
	}
	for name, text := range map[string]string{
		"var/lib/admin/ta/rules.json": "rules, changed at the last moment", "etc/late.json": "late", "var/lib/admin/old.json": "old", "var/lib/admin/new.json": "",
	} {
		if is := a.keptAside(name); is != text {
			t.Errorf("kept beside, %s: %q, not %q", name, is, text)
		}
	}

	// The lead goes back, and with it all that srv2 never had. From there on it is a server like the other.
	until(t, "srv1 is ready", func() bool { return b.state().Ready == "srv1" })
	until(t, "the lead is given back", func() bool { return b.tell("/give", named{"srv1"}, nil) == nil })
	until(t, "srv1 leads", a.acts)
	b.removes("var/lib/price_history/us100")
	until(t, "srv2 has it all", func() bool {
		return b.file("var/lib/backtests/runs/1/summary.json") == "a run" && b.file("var/lib/price_history/us100/1.csv.gz") == "prices" && heldIn(b.folder)["history"].Whole
	})
	until(t, "srv2 is ready", func() bool { return a.state().Ready == "srv2" })
	until(t, "the lead is given", func() bool { return a.tell("/give", named{"srv2"}, nil) == nil })
	until(t, "srv2 leads", b.acts)
	b.removes("var/lib/price_history/us100/1.csv.gz")
	until(t, "what srv2 removes goes at srv1 too", func() bool { return a.file("var/lib/price_history/us100/1.csv.gz") == "" })
}

// A file is on its way from srv1 as that one dies, and its connection hangs: srv2 leads without it. It is not removed at srv1 for
// that. What srv2 removes itself is.
func TestAFileThatNeverCameStaysWhereItIs(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	g := gateTo(t, a.address)
	g.most, a.known = 1<<20, g.at
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	a.creates(ByBucket)
	a.keepsFile("etc/config.json", "{}")
	a.keepsFile("var/lib/backtests/runs/1/summary.json", "a run")
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(bucket, data.has("srv2", false))
	until(t, "srv2 has it all", func() bool {
		s := b.state()
		return s.Ready == "srv2" && !s.Files["settings"].At.IsZero() && !s.Files["history"].At.IsZero()
	})
	const big, run = "var/lib/price_history/us100/1.csv.gz", "var/lib/backtests/runs/2/summary.json"
	a.keepsFile(big, strings.Repeat("prices", 1<<19))
	until(t, "it is on its way", func() bool {
		parts, _ := filepath.Glob(filepath.Join(b.base, "var/lib/price_history/us100/.wata-copy-*"))
		return len(parts) == 1
	})
	data.stops("srv1")
	a.stop()
	until(t, "srv2 leads", b.acts)
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 has what srv2 has", func() bool { s := a.state(); return s.Leader == "srv2" && !s.Files["history"].At.IsZero() })
	b.keepsFile(run, "another")
	until(t, "srv1 has srv2's run", func() bool { return a.file(run) == "another" })
	b.removes(run)
	until(t, "which goes at srv1 too", func() bool { return a.file(run) == "" })
	if a.file(big) == "" || a.file("var/lib/backtests/runs/1/summary.json") != "a run" || b.file(big) != "" {
		t.Error("removed on the word of a server that never had it")
	}
}

// What a server had lately of the files is all of them as it begins to lead. What it had last of a while ago is not: the leader has
// written since, and nobody can say what.
func TestAServerThatLeadsKnowsHowOldItsFilesAre(t *testing.T) {
	t.Parallel()
	for _, one := range []struct {
		set string
		of  time.Duration // before now; 0 for none since its agent began
		had held
		all bool
	}{
		{"settings", 40 * time.Second, held{Whole: true, From: "srv1"}, true},
		{"settings", 2 * time.Minute, held{Whole: true, From: "srv1"}, false},
		{"history", 9 * time.Minute, held{Whole: true, From: "srv1"}, true},
		{"history", 12 * time.Minute, held{Whole: true, From: "srv1"}, false},
		{"history", 0, held{Whole: true, From: "srv1"}, false},
		{"history", 0, held{Whole: true, From: "srv2"}, true}, // it led already
		{"history", time.Second, held{Whole: true, From: "srv1", Lacks: "srv1"}, false},
	} {
		a := &Agent{Options: Options{Folder: t.TempDir(), Log: silent()}, settings: Settings{Name: "srv2"}, held: map[string]held{one.set: one.had},
			files: map[string]Files{}, tried: map[string]tried{one.set: {from: "srv1", once: map[string]bool{"x": true}}}}
		if one.of > 0 {
			a.files[one.set] = Files{At: time.Now().Add(-one.of)}
		}
		a.leadsWith(one.set)
		if is := a.has(one.set); is.From != "srv2" || is.all() != one.all {
			t.Errorf("%+v: %+v", one, is)
		}
		if last := a.tried[one.set]; last.from != "" || last.once != nil || !a.files[one.set].At.IsZero() {
			t.Errorf("what it copied of the former leader counts for the next one: %+v %+v", last, a.files)
		}
	}
}

// ofFiles is an agent that is looked at for what it has of the settings alone.
func ofFiles(t *testing.T, name string, had held) *Agent {
	t.Helper()
	return &Agent{Options: Options{Folder: t.TempDir(), Base: t.TempDir(), Log: silent()}, settings: Settings{Name: name}, clients: map[string]*http.Client{},
		files: map[string]Files{}, tried: map[string]tried{}, held: map[string]held{"settings": had}}
}

// The server that trades reads all of its folders to list them: the backtests' and the prices' once a minute, as the documents say.
func TestHowOftenTheFilesAreCopied(t *testing.T) {
	t.Parallel()
	a := ofFiles(t, "srv1", held{})
	a.Timing = cluster.Usual
	for _, one := range []struct {
		set   string
		last  error
		waits time.Duration
	}{
		{"settings", nil, 2 * time.Second},
		{"history", nil, time.Minute},
		{"history", errors.New("no space left on device"), time.Minute},
		{"history", &refusal{status: http.StatusForbidden}, time.Minute},
		{"history", &refusal{status: http.StatusConflict}, leadsSoon},
	} {
		set, _ := mirror.Of(one.set)
		a.tried[one.set] = tried{err: one.last}
		if waits := a.untilNext(set); waits != one.waits {
			t.Errorf("%s after %v: %s, not %s", one.set, one.last, waits, one.waits)
		}
	}
	a.leadsWith("history") // it asks nobody any more
	if set, _ := mirror.Of("history"); a.untilNext(set) != time.Minute {
		t.Error("a server that leads goes by what another one refused it before")
	}
}

// A server that begins to lead may still be ending its copy of the former one's files. What it lists then may lack some.
func TestAServerListsItsFilesOnceTheyAreItsOwn(t *testing.T) {
	t.Parallel()
	a := ofFiles(t, "srv2", held{Whole: true, From: "srv1"})
	if _, status, err := a.lists("settings"); err == nil || status != http.StatusConflict {
		t.Errorf("%d %v", status, err)
	}
	a.files["settings"] = Files{At: time.Now()}
	a.leadsWith("settings")
	if l, _, err := a.lists("settings"); err != nil || !l.Whole {
		t.Errorf("%+v %v", l, err)
	}
	a.hasNow("settings", a.has("settings").lacks("srv1"))
	if l, _, err := a.lists("settings"); err != nil || l.Whole {
		t.Errorf("%+v %v", l, err)
	}
	if _, status, err := a.lists("passwords"); err == nil || status != http.StatusNotFound {
		t.Errorf("%d %v", status, err)
	}
}

// srv2 leads for a moment, and is lost before it gave any of its files. What it wrote is known to be missing here.
func TestAServerKnowsThatItLacksWhatItWasNeverGiven(t *testing.T) {
	t.Parallel()
	a := ofFiles(t, "srv1", held{Whole: true, From: "srv1"})
	a.known.Store(&knows{members: []cluster.Member{{Name: "srv2", Address: "127.0.0.1:1"}}})
	a.files["settings"], a.tried["settings"] = Files{At: time.Now()}, tried{from: "srv3"} // which led before
	if words, _ := a.copied(t.Context(), settingsSet(t), "srv2"); words == "" {
		t.Error("nobody answers there, and nothing is said")
	}
	if one := a.files["settings"]; !one.At.IsZero() || one.Error == "" {
		t.Errorf("what it copied of another server counts as this one's: %+v", one)
	}
	a.leadsWith("settings")
	if l, _, err := a.lists("settings"); err != nil || l.Whole {
		t.Errorf("%+v %v", l, err)
	}
}

func TestWhatALeaderListedIsKnownUntilItIsRemovedHereToo(t *testing.T) {
	t.Parallel()
	before, files := map[string]bool{"a": true, "b": true}, []mirror.File{{Path: "b"}, {Path: "c"}}
	for ended, wanted := range map[bool]string{true: "b c", false: "a b c"} {
		if now := strings.Join(slices.Sorted(maps.Keys(listedBy(files, before, ended))), " "); now != wanted {
			t.Errorf("%t: %s", ended, now)
		}
	}
}

func TestWhatAServerHasOfTheFilesIsRemembered(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	if all := heldIn(folder); all == nil || len(all) != 0 {
		t.Errorf("%v", all)
	}
	for _, text := range []string{"null", "{", "[]"} {
		if err := os.WriteFile(filepath.Join(folder, heldFile), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if all := heldIn(folder); all == nil || all["settings"].Whole {
			t.Errorf("%s: %v", text, all)
		}
	}
	if err := keepsHeld(folder, map[string]held{"settings": {Whole: true, From: "srv1"}}); err != nil {
		t.Fatal(err)
	}
	if all := heldIn(folder); all["settings"] != (held{Whole: true, From: "srv1"}) || all["history"].Whole {
		t.Errorf("%v", all)
	}

	a := &Agent{Options: Options{Folder: folder, Log: silent()}}
	for _, name := range []string{"9-srv2", "10-srv1", "1766822400-srv2", "2-srv1"} {
		if err := os.MkdirAll(filepath.Join(folder, asideFolder, name, "etc"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	a.keepsTwo()
	kept, err := os.ReadDir(filepath.Join(folder, asideFolder))
	if err != nil || len(kept) != 2 || kept[0].Name() != "10-srv1" || kept[1].Name() != "1766822400-srv2" {
		t.Errorf("%v, %v", kept, err)
	}
}

// Whether a server has all of the files, as the lead goes from one to the other: nobody removes a file on the word of one that has not.
func TestAServerKnowsWhetherItHasAllOfTheFiles(t *testing.T) {
	t.Parallel()
	founder := held{Whole: true, From: "srv1"}
	for _, one := range []struct {
		what string
		is   held
		all  bool
	}{
		{"the first one", founder, true},
		{"one that came in", held{}.begins("srv1"), false},
		{"with a part of them", held{}.begins("srv1").begins("srv1"), false},
		{"with all of them", held{}.begins("srv1").ends("srv1", true), true},
		{"all that a leader has which has not all", held{}.begins("srv2").ends("srv2", false), false},
		{"it leads with a part of them", held{}.begins("srv1").leads("srv2"), false},
		{"it leads with all of them", held{}.begins("srv1").ends("srv1", true).leads("srv2"), true},
		{"the first one, back behind another", founder.begins("srv2"), false},
		{"back, with all of that one's", founder.begins("srv2").ends("srv2", true), true},
		{"back behind one that had not all: its own are still there", founder.begins("srv2").ends("srv2", false), true},
		{"it leads again before it has the other one's", founder.begins("srv2").leads("srv1"), false},
		{"and has them all once it followed that one again", founder.begins("srv2").leads("srv1").begins("srv2").ends("srv2", true), true},
		{"behind the same leader, one more copy", held{Whole: true, From: "srv1"}.begins("srv1"), true},
		{"which failed, or was cut short", held{Whole: true, From: "srv1"}.lacks("srv1"), false},
		{"as it leads after that", held{Whole: true, From: "srv1"}.lacks("srv1").leads("srv2"), false},
		{"or once the next one has them all", held{Whole: true, From: "srv1"}.lacks("srv1").ends("srv1", true), true},
	} {
		if one.is.all() != one.all {
			t.Errorf("%s: %+v", one.what, one.is)
		}
	}
}

// A copy that ends because the lead moved is not one of all the files, and nothing failed.
func TestACopyThatIsCutShortIsNotAWholeOne(t *testing.T) {
	t.Parallel()
	a := &Agent{Options: Options{Folder: t.TempDir(), Log: silent()}, files: map[string]Files{}, tried: map[string]tried{}, held: map[string]held{}}
	a.known.Store(&knows{})
	set, before := settingsSet(t), time.Now()
	if words, news := a.copied(t.Context(), set, "srv1"); words != "" || news || !a.files[set.Name].At.IsZero() || a.files[set.Name].Error != "" {
		t.Errorf("%q, %t, %+v", words, news, a.files)
	}
	if last := a.tried[set.Name]; last.at.Before(before) || !errors.Is(last.err, errNoMore) {
		t.Errorf("%+v", last)
	}
}

func settingsSet(t *testing.T) mirror.Set {
	t.Helper()
	set, is := mirror.Of("settings")
	if !is {
		t.Fatal("there is none")
	}
	return set
}
