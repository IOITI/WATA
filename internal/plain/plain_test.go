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
