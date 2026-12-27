package plain

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestAPathIsOpenedPartByPartAndNoneIsALink(t *testing.T) {
	base := t.TempDir()
	if err := errors.Join(os.MkdirAll(filepath.Join(base, "var", "lib", "admin"), 0o755), os.Symlink("lib", filepath.Join(base, "var", "link")),
		os.WriteFile(filepath.Join(base, "var", "file"), nil, 0o600), unix.Mkfifo(filepath.Join(base, "var", "pipe"), 0o600)); err != nil {
		t.Fatal(err)
	}
	folder, err := Folder(base, "var", "lib")
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	if names, err := folder.Readdirnames(-1); err != nil || len(names) != 1 || names[0] != "admin" {
		t.Errorf("%v, %v", names, err)
	}
	for _, parts := range [][]string{{"var", "link"}, {"var", "link", "admin"}, {"var", "file"}, {"var", "pipe"}} {
		if folder, err := Folder(base, parts...); err == nil {
			_ = folder.Close()
			t.Errorf("%v is opened", parts)
		}
	}
	if _, err := Folder(base, "var", "absent"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%v", err)
	}
}

// What is worked in is the folder that was meant, whatever a container left on the way to it.
func TestAFolderIsWorkedInThroughNoLink(t *testing.T) {
	base := t.TempDir()
	at := func(parts ...string) string { return filepath.Join(append([]string{base}, parts...)...) }
	if err := errors.Join(os.MkdirAll(at("lib", "runs", "one"), 0o755), os.MkdirAll(at("keys"), 0o700), os.WriteFile(at("keys", "private"), []byte("k"), 0o600),
		os.WriteFile(at("lib", "runs", "file"), []byte("text"), 0o600), os.Symlink("../keys", at("lib", "folder")), os.Symlink("../../keys/private", at("lib", "runs", "link")),
		unix.Mkfifo(at("lib", "runs", "pipe"), 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, parts := range [][]string{{"lib", "folder"}, {"lib", "runs", "file"}, {"lib", "runs", "link"}} {
		if folder, err := Root(base, parts...); !errors.Is(err, ErrNoFolder) {
			t.Errorf("%v: %v, %v", parts, folder, err)
		}
	}
	if _, err := Root(base, "lib", "absent"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%v", err)
	}
	runs, err := Root(base, "lib", "runs")
	if err != nil {
		t.Fatal(err)
	}
	defer runs.Close()
	for name, is := range map[string]error{"file": nil, "link": ErrNot, "pipe": ErrNot, "one": ErrNot, "absent": fs.ErrNotExist, "../runs/file": ErrNot} {
		file, err := File(runs, name)
		if !errors.Is(err, is) && (name != "../runs/file" || err == nil) {
			t.Errorf("%s: %v, not %v", name, err, is)
		}
		if err == nil {
			_ = file.Close()
		}
	}
	one, err := In(runs, "one")
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	if err := Link(runs, "file", one, "kept"); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(runs.Remove("file"), Link(runs, "absent", one, "absent")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%v", err)
	}
	if text, err := os.ReadFile(at("lib", "runs", "one", "kept")); string(text) != "text" {
		t.Errorf("%q, %v", text, err)
	}
	if err := Link(one, "kept", one, "kept"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("%v", err)
	}
}

func TestAFileIsReadOnlyIfItIsOne(t *testing.T) {
	folder := t.TempDir()
	at := func(name string) string { return filepath.Join(folder, name) }
	if err := errors.Join(os.WriteFile(at("plain"), []byte("text"), 0o600), os.Symlink(at("plain"), at("link")), unix.Mkfifo(at("pipe"), 0o600),
		os.Symlink(at("pipe"), at("link to a pipe"))); err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		name   string
		follow bool
		text   string
		err    error
	}{
		{"plain", false, "text", nil}, {"plain", true, "text", nil}, {"link", true, "text", nil}, {"link", false, "", ErrNot}, {"pipe", true, "", ErrNot},
		{"link to a pipe", true, "", ErrNot}, {".", true, "", ErrNot}, {"absent", true, "", fs.ErrNotExist},
	} {
		if text, err := Read(at(one.name), one.follow, 4); string(text) != one.text || !errors.Is(err, one.err) {
			t.Errorf("%s, followed or not (%v): %q, %v", one.name, one.follow, text, err)
		}
	}
	if text, err := Read(at("plain"), false, 3); err == nil || text != nil {
		t.Errorf("one that holds more than it should: %q", text)
	}
}
