package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/elsewhere"
)

// TestMain lets this test's own program be started again as wata-away, which may become another one.
func TestMain(m *testing.M) {
	if os.Getenv("WATA_TEST_AS_AWAY") != "" {
		main()
	}
	os.Exit(m.Run())
}

func away(t *testing.T, arguments ...string) (said string, code int) {
	t.Helper()
	command := exec.CommandContext(t.Context(), os.Args[0], arguments...) //nolint:gosec // this test itself
	command.Env = append(os.Environ(), "WATA_TEST_AS_AWAY=yes", "WATA_CONFIG_PATH="+filepath.Join(t.TempDir(), "none.json"))
	text, err := command.CombinedOutput()
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return string(text), command.ProcessState.ExitCode()
}

// How far the database is written may not be known just then: the program is run all the same.
func TestItBecomesTheProgramThatCannotRunElsewhere(t *testing.T) {
	said, code := away(t, "--", "/bin/sh", "-c", "echo made here; exit 3")
	if !strings.Contains(said, "It runs on this server: ") || !strings.HasSuffix(said, "\nmade here\n") || code != 3 {
		t.Errorf("it ended with %d, and said %q", code, said)
	}
	said, code = away(t, "--or-say", "--", "/bin/sh", "-c", "echo made here")
	if !strings.Contains(said, "It runs on this server: ") || strings.Contains(said, "made here") || code != elsewhere.Here {
		t.Errorf("told to say so, it ended with %d, and said %q", code, said)
	}
}
