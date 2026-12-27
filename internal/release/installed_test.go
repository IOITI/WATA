package release

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// written is a file that the install writes on the server, from between its marks.
func written(t *testing.T, name string) string {
	t.Helper()
	install, err := os.ReadFile(filepath.Join("..", "..", "deploy", "install_package.sh"))
	if err != nil {
		t.Fatal(err)
	}
	_, text, is := strings.Cut(string(install), "cat << 'EOF' > "+name+"\n")
	text, _, ends := strings.Cut(text, "\nEOF\n")
	if !is || !ends {
		t.Fatalf("the install writes no %s", name)
	}
	return text + "\n"
}

// A server is in its cluster whatever release was installed on it since. Without its agent, another one takes it for dead while
// its programs, which ask nobody, go on trading.
func TestTheAgentRunsOnThoughAnOlderReleaseWasInstalledSince(t *testing.T) {
	base := t.TempDir()
	wrapper := filepath.Join(t.TempDir(), "watacluster")
	program := func(folder string) {
		at := filepath.Join(base, folder, "bin", "watacluster")
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte("#!/bin/sh\necho "+folder+" \"$@\"\n"), 0o755)); err != nil { //nolint:gosec // it is run
			t.Fatal(err)
		}
	}
	newest := func(version string) {
		if err := os.WriteFile(filepath.Join(base, "VERSION"), []byte(version), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runs := func() (string, int) {
		said, err := exec.CommandContext(t.Context(), "bash", wrapper, "serve", "now").CombinedOutput()
		if gone := (*exec.ExitError)(nil); errors.As(err, &gone) {
			return string(said), gone.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(said)), 0
	}
	if err := errors.Join(os.WriteFile(wrapper, []byte(strings.ReplaceAll(written(t, "/usr/local/bin/watacluster"), "/app/wata", base)), 0o600),
		os.MkdirAll(filepath.Join(base, "1.2.0", "bin"), 0o755)); err != nil {
		t.Fatal(err)
	}
	newest("1.2.0")
	program("etc") // the console's container writes there
	if said, code := runs(); code != 78 || !strings.Contains(said, "no release in "+base+" has watacluster") {
		t.Errorf("%d %s", code, said)
	}
	if unit := written(t, "/etc/systemd/system/watacluster.service"); !strings.Contains(unit, "RestartPreventExitStatus=78\n") {
		t.Error("without the program, it is started again each second for ever")
	}
	for _, version := range []string{"1.3.0", "1.10.0", "1.4.0"} {
		program(version)
	}
	if said, code := runs(); code != 0 || said != "1.10.0 serve now" {
		t.Errorf("%d %s", code, said)
	}
	newest("1.3.0")
	if said, code := runs(); code != 0 || said != "1.3.0 serve now" {
		t.Errorf("the release of the server is not the one that runs: %d %s", code, said)
	}
	if err := os.Remove(filepath.Join(base, "VERSION")); err != nil {
		t.Fatal(err)
	}
	if said, code := runs(); code != 0 || !strings.HasSuffix(said, "1.10.0 serve now") {
		t.Errorf("nothing says which release it is: %d %s", code, said)
	}
}

// PostgreSQL's image lets in whoever reaches its socket, without a password, and PostgreSQL opens the socket to all: the folder
// that it is in is what keeps the other accounts of the server out.
func TestTheDatabasesSocketIsReachedByRootAlone(t *testing.T) {
	install, err := os.ReadFile(filepath.Join("..", "..", "deploy", "install_package.sh"))
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for line := range strings.Lines(string(install)) {
		if strings.HasPrefix(line, "d /run/wata-postgres ") {
			if found++; line != "d /run/wata-postgres 0700 root root -\n" {
				t.Errorf("%s", line)
			}
		}
	}
	if found != 1 {
		t.Errorf("it is made %d times", found)
	}
}
