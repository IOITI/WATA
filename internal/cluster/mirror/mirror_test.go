package mirror

import (
	"context"
	"io"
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

func from(base string) func(context.Context, string) (io.ReadCloser, error) {
	return func(_ context.Context, name string) (io.ReadCloser, error) { return Open(base, name) }
}

func copies(t *testing.T, set, leader, other string) int {
	t.Helper()
	s, _ := Of(set)
	l, err := s.List(leader)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := s.Take(t.Context(), other, l, goesOn, from(leader))
	if err != nil {
		t.Fatal(err)
	}
	return changed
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
	for at, to := range map[string]string{
		filepath.Join(leader, "etc/link"): filepath.Join(outside, "secret"), filepath.Join(leader, "etc/folder"): outside,
		filepath.Join(other, "var"): outside,
	} {
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := Of("settings")
	l, err := s.List(leader)
	if err != nil || len(l.Files) != 2 {
		t.Fatalf("%+v, %v", l, err)
	}
	if _, err := s.Take(t.Context(), other, l, goesOn, from(leader)); err == nil {
		t.Error("written through a link")
	}
	if found := all(t, outside); len(found) != 1 {
		t.Errorf("%v", found)
	}
	for _, name := range []string{"etc/link", "etc/folder/secret", "../etc/passwd", "/etc/passwd", "etc/../var/log/x", ".env", "etc/rabbitmq/definitions.json", "var/lib/admin/in"} {
		if file, err := Open(leader, name); err == nil {
			_ = file.Close()
			t.Errorf("%s is sent", name)
		}
	}
}

func TestWhatTheOtherServerListsIsHeldToTheSets(t *testing.T) {
	other := t.TempDir()
	s, _ := Of("history")
	for _, name := range []string{"../x", "/x", "bin/watadeploy", "etc/config.json", "var/lib/backtests/../../../bin/x", "var/lib/backtests/_signal_cache/x"} {
		if _, err := s.Take(t.Context(), other, Listing{Files: []File{{Path: name}}}, goesOn, func(context.Context, string) (io.ReadCloser, error) {
			t.Errorf("%s is asked for", name)
			return nil, io.EOF
		}); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestAFileThatChangesAsItIsReadIsLeftForTheNextTime(t *testing.T) {
	other := t.TempDir()
	write(t, other, "etc/a.json", "before")
	s, _ := Of("settings")
	short := func(context.Context, string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("ab")), nil
	}
	l := Listing{Found: []string{"etc"}, Files: []File{{Path: "etc/a.json", Size: 3, Mode: 0o600}, {Path: "etc/b.json", Size: 2, Mode: 0o600}}}
	changed, err := s.Take(t.Context(), other, l, goesOn, short)
	if found := all(t, other); err == nil || changed != 1 || found["etc/a.json"] != "before" || found["etc/b.json"] != "ab" || len(found) != 2 {
		t.Errorf("%d, %v, %v", changed, err, found)
	}
}

func goesOn() error { return nil }

func TestACopyEndsAsSoonAsTheServerFollowsNoMore(t *testing.T) {
	leader, other := t.TempDir(), t.TempDir()
	write(t, leader, "etc/a", "1")
	write(t, leader, "etc/b", "2")
	write(t, other, "etc/c", "3")
	s, _ := Of("settings")
	l, err := s.List(leader)
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	if _, err := s.Take(t.Context(), other, l, func() error {
		if asked++; asked > 1 {
			return io.EOF
		}
		return nil
	}, from(leader)); err == nil {
		t.Error("it went on")
	}
	if found := all(t, other); len(found) != 2 || found["etc/c"] != "3" {
		t.Errorf("%v", found)
	}
}
