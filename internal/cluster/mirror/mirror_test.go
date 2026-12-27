package mirror

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, base, name, text string) {
	t.Helper()
	at := filepath.Join(base, name)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func all(t *testing.T, base string) map[string]string {
	t.Helper()
	found := map[string]string{}
	if err := filepath.WalkDir(base, func(at string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		text, err := os.ReadFile(at)
		found[strings.TrimPrefix(at, base+"/")] = string(text)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return found
}

func from(base string) func(context.Context, string) (File, io.ReadCloser, error) {
	return func(_ context.Context, name string) (File, io.ReadCloser, error) {
		file, is, err := Open(base, name)
		if errors.Is(err, fs.ErrNotExist) {
			err = ErrGone
		}
		return is, file, err
	}
}

// links makes links, each where it is named to what it leads to.
func links(t *testing.T, all map[string]string) {
	t.Helper()
	for at, to := range all {
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.Symlink(to, at)); err != nil {
			t.Fatal(err)
		}
	}
}

func copies(t *testing.T, set, leader, other string) int {
	t.Helper()
	s, _ := Of(set)
	l, err := s.List(leader)
	if err != nil {
		t.Fatal(err)
	}
	done, err := s.Take(t.Context(), l, Copy{Into: other, Still: goesOn, Fetch: from(leader)})
	if err != nil {
		t.Fatal(err)
	}
	return done.Changed
}

func TestAServerHoldsTheLeadersFilesAndKeepsItsOwn(t *testing.T) {
	leader, other := t.TempDir(), t.TempDir()
	for name, text := range map[string]string{
		"etc/config.json": "{1}", "etc/rabbitmq/definitions.json": "leader's", "keys/admin/private": "k", "var/lib/admin/agent/spend.jsonl": "a\n",
		"var/lib/admin/deploy/requests/r.json": "leader's", "var/lib/saxo_auth/token_spool.json": "t", "var/lib/saxo_auth/.token_refresh.lock": "",
		"var/lib/service_control/token": "leader's", "var/lib/admin/x.json.part": "half",
	} {
		write(t, leader, name, text)
	}
	own := map[string]string{"etc/rabbitmq/definitions.json": "its own", "var/lib/admin/deploy/requests/q.json": "its own", "var/lib/service_control/token": "its own"}
	for name, text := range own {
		write(t, other, name, text)
	}
	write(t, other, "var/lib/admin/old/gone.json", "removed by the leader since")
	write(t, other, "var/lib/web_server/kept", "the leader has no such folder")
	copies(t, "settings", leader, other)
	want := maps.Clone(own)
	maps.Copy(want, map[string]string{"etc/config.json": "{1}", "keys/admin/private": "k", "var/lib/admin/agent/spend.jsonl": "a\n",
		"var/lib/saxo_auth/token_spool.json": "t", "var/lib/web_server/kept": "the leader has no such folder"})
	if found := all(t, other); !maps.Equal(found, want) {
		t.Errorf("%v", slices.Sorted(maps.Keys(found)))
	}
	if _, err := os.Stat(filepath.Join(other, "var/lib/admin/old")); err == nil {
		t.Error("the folder that was left empty is still there")
	}
	if at, _ := os.Stat(filepath.Join(other, "keys/admin/private")); at.Mode().Perm() != 0o600 {
		t.Errorf("a key is readable by others: %s", at.Mode())
	}
	if again := copies(t, "settings", leader, other); again != 0 {
		t.Errorf("%d files copied again without a change", again)
	}
	// The same size and another text: told by when it was written.
	write(t, leader, "etc/config.json", "{2}")
	if err := os.Chtimes(filepath.Join(leader, "etc/config.json"), time.Now(), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if changed := copies(t, "settings", leader, other); changed != 1 || all(t, other)["etc/config.json"] != "{2}" {
		t.Errorf("%d", changed)
	}
}

func TestNoLinkIsFollowed(t *testing.T) {
	leader, other, outside := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, outside, "secret", "s")
	write(t, leader, "etc/config.json", "{}")
	write(t, leader, "var/lib/admin/in/file", "x")
	write(t, other, "etc/config.json", "")
	links(t, map[string]string{
		filepath.Join(leader, "etc/link"): filepath.Join(outside, "secret"), filepath.Join(leader, "etc/folder"): outside,
		filepath.Join(other, "var"): outside,
	})
	s, _ := Of("settings")
	l, err := s.List(leader)
	if err != nil || len(l.Files) != 2 || !slices.Equal(l.Odd, []string{"etc/folder", "etc/link"}) {
		t.Fatalf("%+v, %v", l, err)
	}
	if _, err := s.Take(t.Context(), l, Copy{Into: other, Still: goesOn, Fetch: from(leader)}); err == nil {
		t.Error("written through a link")
	}
	if found := all(t, outside); len(found) != 1 {
		t.Errorf("%v", found)
	}
	for _, name := range []string{"etc/link", "etc/folder/secret", "../etc/passwd", "/etc/passwd", "etc/../var/log/x", ".env", "etc/rabbitmq/definitions.json", "var/lib/admin/in"} {
		if file, _, err := Open(leader, name); err == nil {
			_ = file.Close()
			t.Errorf("%s is sent", name)
		}
	}
}

// A container writes in some of these folders as root. The links that it leaves there may lead to WATA's own keys, its programs or
// what another container has of its own, which are below WATA's folder too.
func TestNoLinkIsFollowedToAnotherOfWATAsFolders(t *testing.T) {
	leader, other := t.TempDir(), t.TempDir()
	write(t, leader, "keys/admin/private", "the key")
	write(t, leader, "var/lib/admin/notes.json", "n")
	write(t, leader, "var/lib/trade/state.json", "s")
	write(t, leader, "var/lib/admin/deploy/requests/r.json", "a server's own")
	links(t, map[string]string{
		filepath.Join(leader, "var/lib/admin/key"): "../../../keys/admin/private", filepath.Join(leader, "var/lib/admin/keys"): "../../../keys",
		filepath.Join(leader, "var/lib/admin/beside"): "deploy", filepath.Join(leader, "var/lib/admin/notes"): "notes.json",
	})
	for _, name := range []string{"var/lib/admin/key", "var/lib/admin/keys/admin/private", "var/lib/admin/beside/requests/r.json", "var/lib/admin/notes"} {
		if file, _, err := Open(leader, name); err == nil {
			_ = file.Close()
			t.Errorf("%s is sent", name)
		}
	}
	// Here, those of the folders that the leader's files go into, or that it has no more.
	for _, name := range []string{"1.3.0/bin/watacluster", "cluster/cluster.json", "keys/trader/private", "var/lib/service_control/token"} {
		write(t, other, name, "its own")
	}
	links(t, map[string]string{
		filepath.Join(other, "var/lib/admin"): "../../cluster", filepath.Join(other, "var/lib/web_server/old"): "../../../1.3.0/bin",
	})
	s, _ := Of("settings")
	l, err := s.List(leader)
	if err != nil {
		t.Fatal(err)
	}
	l.Found = slices.Concat(l.Found, []string{"var/lib/web_server"})
	if _, err := s.Take(t.Context(), l, Copy{Into: other, Still: goesOn, Fetch: from(leader)}); err == nil || !strings.Contains(err.Error(), "var/lib/admin") {
		t.Errorf("%v", err)
	}
	if err := errors.Join(os.Remove(filepath.Join(other, "var/lib/admin")), os.RemoveAll(filepath.Join(other, "var/lib/web_server"))); err != nil {
		t.Fatal(err)
	}
	links(t, map[string]string{
		filepath.Join(other, "var/lib/admin/deep"): "../../../cluster", filepath.Join(other, "var/lib/trade/state.json"): "../../../cluster/cluster.json",
		filepath.Join(other, "var/lib/web_server"): "service_control",
	})
	write(t, leader, "var/lib/admin/deep/cluster.json", "written over")
	write(t, leader, "var/lib/web_server/token", "written over")
	if l, err = s.List(leader); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Take(t.Context(), l, Copy{Into: other, Still: goesOn, Fetch: from(leader)}); err == nil || !strings.Contains(err.Error(), "var/lib/web_server is a link") {
		t.Errorf("%v", err)
	}
	if err := takesOnly(t, Copy{Into: other, Still: goesOn, Fetch: from(leader)}, "var/lib/web_server/token"); err == nil {
		t.Error("written through a link to the folder beside")
	}
	if err := os.Remove(filepath.Join(other, "var/lib/web_server")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Take(t.Context(), l, Copy{Into: other, Still: goesOn, Fetch: from(leader)}); err == nil || !strings.Contains(err.Error(), "var/lib/admin/deep") {
		t.Errorf("%v", err)
	}
	for _, name := range []string{"1.3.0/bin/watacluster", "cluster/cluster.json", "var/lib/service_control/token"} {
		if text, err := os.ReadFile(filepath.Join(other, name)); string(text) != "its own" {
			t.Errorf("%s: %q, %v", name, text, err)
		}
	}
	if is, err := os.Lstat(filepath.Join(other, "var/lib/trade/state.json")); err != nil || !is.Mode().IsRegular() {
		t.Errorf("the link is not replaced by the file: %v", err)
	}
}

func takesOnly(t *testing.T, c Copy, name string) error {
	t.Helper()
	_, err := c.takes(t.Context(), name)
	return err
}

// What cannot be copied is no reason to remove what another server has of it.
func TestWhatIsNoFileAtTheLeaderIsLeftToTheOthers(t *testing.T) {
	leader, other := t.TempDir(), t.TempDir()
	write(t, leader, "etc/other.json", "o")
	write(t, leader, "elsewhere/config.json", "{}")
	links(t, map[string]string{filepath.Join(leader, "etc/config.json"): "../elsewhere/config.json", filepath.Join(leader, "etc/more"): "../elsewhere"})
	write(t, other, "etc/config.json", "{}")
	write(t, other, "etc/more/config.json", "{}")
	write(t, other, "etc/gone.json", "{}")
	copies(t, "settings", leader, other)
	if found := all(t, other); len(found) != 3 || found["etc/config.json"] != "{}" || found["etc/more/config.json"] != "{}" || found["etc/other.json"] != "o" {
		t.Errorf("%v", found)
	}
	// A folder of a set that is one, on either side, is said: nothing of it would ever be copied.
	links(t, map[string]string{filepath.Join(leader, "var/lib/backtests"): "../../elsewhere"})
	s, _ := Of("history")
	if _, err := s.List(leader); err == nil || !strings.Contains(err.Error(), "var/lib/backtests is a link") {
		t.Errorf("%v", err)
	}
}

// An agent that is ended as a file comes leaves a part of it, as large as the file may be. The next copy removes it.
func TestWhatAnEndedAgentLeftIsRemoved(t *testing.T) {
	leader, other, aside := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, leader, "etc/config.json", "{}")
	write(t, leader, "etc/.wata-copy-ITSOWN", "the leader's own, of when it followed")
	write(t, other, "etc/.wata-copy-ABC", "half")
	write(t, other, "var/lib/admin/ta/.wata-copy-DEF", "half")
	write(t, other, "etc/rabbitmq/.wata-copy-GHI", "in a folder that is not copied")
	s, _ := Of("settings")
	l, err := s.List(leader)
	if err != nil || len(l.Files) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	if done, err := s.Take(t.Context(), l, Copy{Into: other, Aside: aside, Still: goesOn, Fetch: from(leader)}); err != nil || done.Changed != 1 || done.Aside != 0 {
		t.Errorf("%+v %v", done, err)
	}
	if left := slices.Sorted(maps.Keys(all(t, other))); !slices.Equal(left, []string{"etc/config.json", "etc/rabbitmq/.wata-copy-GHI"}) || len(all(t, aside)) > 0 {
		t.Errorf("%q, aside %v", left, all(t, aside))
	}
}

// One that leads without all of the files does not know what it lacks. Of what it does not list, only what it listed before was
// removed there.
func TestWhatTheLeaderMayLackIsLeftToTheOthers(t *testing.T) {
	leader, other := t.TempDir(), t.TempDir()
	write(t, leader, "etc/config.json", "{}")
	for _, name := range []string{"etc/config.json", "etc/removed.json", "etc/lacking.json"} {
		write(t, other, name, "{}")
	}
	s, _ := Of("settings")
	l, err := s.List(leader)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		once map[string]bool
		left string
	}{
		{map[string]bool{}, "etc/config.json etc/lacking.json etc/removed.json"},
		{map[string]bool{"etc/config.json": true, "etc/removed.json": true}, "etc/config.json etc/lacking.json"},
		{nil, "etc/config.json"},
	} {
		if _, err := s.Take(t.Context(), l, Copy{Into: other, Still: goesOn, Fetch: from(leader), Once: one.once}); err != nil {
			t.Fatal(err)
		}
		if left := strings.Join(slices.Sorted(maps.Keys(all(t, other))), " "); left != one.left {
			t.Errorf("%v: %s", one.once, left)
		}
	}
}

func TestAFileReplacedSinceItWasListedIsCopiedAsItIs(t *testing.T) {
	leader, other := t.TempDir(), t.TempDir()
	write(t, leader, "var/lib/admin/ta/rules.json", `{"rules":["one"]}`)
	write(t, leader, "var/lib/admin/agent/spend.jsonl", "a\n")
	write(t, leader, "var/lib/admin/gone.json", "removed since")
	write(t, other, "var/lib/admin/gone.json", "before")
	s, _ := Of("settings")
	l, err := s.List(leader)
	if err != nil {
		t.Fatal(err)
	}
	write(t, leader, "var/lib/admin/ta/new", `{"rules":["one","another one"]}`)
	if err := errors.Join(os.Rename(filepath.Join(leader, "var/lib/admin/ta/new"), filepath.Join(leader, "var/lib/admin/ta/rules.json")),
		os.Remove(filepath.Join(leader, "var/lib/admin/gone.json"))); err != nil {
		t.Fatal(err)
	}
	write(t, leader, "var/lib/admin/agent/spend.jsonl", "a\nb\n")
	done, err := s.Take(t.Context(), l, Copy{Into: other, Still: goesOn, Fetch: from(leader)})
	if err != nil || done.Changed != 2 {
		t.Errorf("%+v, %v", done, err)
	}
	if found := all(t, other); found["var/lib/admin/ta/rules.json"] != `{"rules":["one","another one"]}` || found["var/lib/admin/agent/spend.jsonl"] != "a\nb\n" {
		t.Errorf("%v", found)
	}
	if again := copies(t, "settings", leader, other); again != 1 { // the one that is gone
		t.Errorf("%d files copied again", again)
	}
}

func TestAModeThatDiffersIsSetAndNothingFetched(t *testing.T) {
	leader, other := t.TempDir(), t.TempDir()
	write(t, leader, "var/lib/price_history/a.csv.gz", "prices")
	copies(t, "history", leader, other)
	if err := os.Chmod(filepath.Join(leader, "var/lib/price_history/a.csv.gz"), 0o640); err != nil {
		t.Fatal(err)
	}
	s, _ := Of("history")
	l, err := s.List(leader)
	if err != nil {
		t.Fatal(err)
	}
	done, err := s.Take(t.Context(), l, Copy{Into: other, Still: goesOn, Fetch: func(context.Context, string) (File, io.ReadCloser, error) {
		t.Error("it is fetched")
		return File{}, nil, ErrGone
	}})
	if is, _ := os.Stat(filepath.Join(other, "var/lib/price_history/a.csv.gz")); err != nil || done.Changed != 1 || is.Mode().Perm() != 0o640 {
		t.Errorf("%+v, %v: %s", done, err, is.Mode())
	}
}

// What is being written has no meaning yet. The day's quotes have: they are added to all day long, and cut where they end.
func TestWhatIsBeingWrittenIsLeftButForTheDaysQuotes(t *testing.T) {
	leader, other := t.TempDir(), t.TempDir()
	const quotes = "var/lib/price_history/capital/quotes/us100/"
	for _, name := range []string{quotes + "2026-12-24.csv.gz", quotes + "2026-12-28.csv.gz.part", quotes + "2026-12-25.csv.gz.final.part", "var/lib/price_history/capital/.quotes.lock",
		"var/lib/price_history/capital/bars/us100/2026-12-28.csv.gz.part", "var/lib/backtests/runs/1/trades.json.coming", "var/lib/backtests/runs/1/summary.json",
		"var/lib/price_export/2026-12-23.part/bars.csv.gz", "var/lib/price_export/2026-12-22/bars.csv.gz"} {
		write(t, leader, name, "x")
	}
	copies(t, "history", leader, other)
	if found := slices.Sorted(maps.Keys(all(t, other))); !slices.Equal(found, []string{"var/lib/backtests/runs/1/summary.json", "var/lib/price_export/2026-12-22/bars.csv.gz",
		quotes + "2026-12-24.csv.gz", quotes + "2026-12-28.csv.gz.part"}) {
		t.Errorf("%q", found)
	}
	if file, _, err := Open(leader, "var/lib/price_export/2026-12-23.part/bars.csv.gz"); err == nil {
		_ = file.Close()
		t.Error("a file of a day that is being written is sent")
	}
}

// A server that led before may have what the one that leads now never had.
func TestWhatAServerHadOfItsOwnIsKeptBeside(t *testing.T) {
	leader, other := t.TempDir(), t.TempDir()
	aside := filepath.Join(t.TempDir(), "aside", "7-srv2")
	write(t, leader, "var/lib/backtests/list.json", "the leader's")
	write(t, leader, "var/lib/backtests/runs/2/summary.json", "the same")
	write(t, other, "var/lib/backtests/list.json", "its own, of a minute later")
	write(t, other, "var/lib/backtests/runs/3/summary.json", "a run that nobody else has")
	write(t, other, "var/lib/backtests/runs/2/summary.json", "the same")
	at := time.Now().Add(-time.Hour)
	for _, base := range []string{leader, other} {
		if err := os.Chtimes(filepath.Join(base, "var/lib/backtests/runs/2/summary.json"), at, at); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := Of("history")
	take := func() Done {
		t.Helper()
		l, err := s.List(leader)
		if err != nil {
			t.Fatal(err)
		}
		done, err := s.Take(t.Context(), l, Copy{Into: other, Aside: aside, Still: goesOn, Fetch: from(leader)})
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
	if done := take(); done.Changed != 2 || done.Aside != 2 {
		t.Errorf("%+v", done)
	}
	kept := map[string]string{"var/lib/backtests/list.json": "its own, of a minute later", "var/lib/backtests/runs/3/summary.json": "a run that nobody else has"}
	if found := all(t, aside); !maps.Equal(found, kept) {
		t.Errorf("%v", found)
	}
	// Cut short, that copy is made again: what it brought already is no more this server's own.
	write(t, leader, "var/lib/backtests/list.json", "the leader's, written again")
	if done := take(); done.Changed != 1 || done.Aside != 0 || !maps.Equal(all(t, aside), kept) {
		t.Errorf("%+v, %v", done, all(t, aside))
	}
	if found := all(t, other); len(found) != 2 || found["var/lib/backtests/list.json"] != "the leader's, written again" {
		t.Errorf("%v", found)
	}
}

func TestWhatIsKeptOnAnotherDiskIsCopied(t *testing.T) {
	folder := t.TempDir()
	write(t, folder, "a/file", "text")
	write(t, folder, "b/other", "")
	a, err := os.OpenRoot(filepath.Join(folder, "a"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := os.OpenRoot(filepath.Join(folder, "b"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := copied(a, b, "file"); err != nil || all(t, folder)["b/file"] != "text" {
		t.Errorf("%v, %v", err, all(t, folder))
	}
	if err := copied(a, b, "file"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("%v", err)
	}
}

func TestWhatTheOtherServerListsIsHeldToTheSets(t *testing.T) {
	other := t.TempDir()
	s, _ := Of("history")
	for _, name := range []string{"../x", "/x", "bin/watadeploy", "etc/config.json", "var/lib/backtests/../../../bin/x", "var/lib/backtests/_signal_cache/x"} {
		if _, err := s.Take(t.Context(), Listing{Files: []File{{Path: name}}}, Copy{Into: other, Still: goesOn, Fetch: func(context.Context, string) (File, io.ReadCloser, error) {
			t.Errorf("%s is asked for", name)
			return File{}, nil, io.EOF
		}}); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestAFileThatChangesAsItIsReadIsLeftForTheNextTime(t *testing.T) {
	other := t.TempDir()
	write(t, other, "etc/a.json", "before")
	s, _ := Of("settings")
	short := func(_ context.Context, name string) (File, io.ReadCloser, error) {
		return File{Size: map[string]int64{"etc/a.json": 3, "etc/b.json": 2}[name], Mode: 0o600}, io.NopCloser(strings.NewReader("ab")), nil
	}
	l := Listing{Found: []string{"etc"}, Files: []File{{Path: "etc/a.json", Size: 3, Mode: 0o600}, {Path: "etc/b.json", Size: 2, Mode: 0o600}}}
	done, err := s.Take(t.Context(), l, Copy{Into: other, Still: goesOn, Fetch: short})
	if found := all(t, other); err == nil || done.Changed != 1 || found["etc/a.json"] != "before" || found["etc/b.json"] != "ab" || len(found) != 2 {
		t.Errorf("%+v, %v, %v", done, err, found)
	}
}

func goesOn() error { return nil }

func TestACopyEndsAsSoonAsTheServerFollowsNoMore(t *testing.T) {
	leader := t.TempDir()
	write(t, leader, "etc/a", "1")
	write(t, leader, "etc/b", "2")
	s, _ := Of("settings")
	l, err := s.List(leader)
	if err != nil {
		t.Fatal(err)
	}
	// It may take the lead between two files, or while one is on its way.
	for most, wanted := range map[int]int{1: 1, 2: 2, 3: 2, 4: 3} {
		into := t.TempDir()
		write(t, into, "etc/c", "3")
		asked := 0
		if _, err := s.Take(t.Context(), l, Copy{Into: into, Fetch: from(leader), Still: func() error {
			if asked++; asked > most {
				return io.EOF
			}
			return nil
		}}); err == nil {
			t.Errorf("%d: it went on", most)
		}
		if found := all(t, into); len(found) != wanted || found["etc/c"] != "3" {
			t.Errorf("%d: %v", most, found)
		}
	}
}
