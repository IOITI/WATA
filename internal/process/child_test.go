package process

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ended(t *testing.T, child *Child) Exit {
	t.Helper()
	select {
	case <-child.Ended():
	case <-time.After(10 * time.Second):
		child.Kill()
		t.Fatal("it has not ended")
	}
	return child.Exit()
}

func TestAChildSaysWhatItDoesInItsFileAndHowItEnded(t *testing.T) {
	folder := t.TempDir()
	output := filepath.Join(folder, "output.log")
	if err := os.WriteFile(output, []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	child, err := Start([]string{"/bin/sh", "-c", "pwd; echo wrong >&2; cat; exit 3"}, folder, output)
	if err != nil {
		t.Fatal(err)
	}
	if exit := ended(t, child); exit != 3 {
		t.Errorf("it ended with %v", exit)
	}
	said, _ := os.ReadFile(output)
	if lines := strings.Split(string(said), "\n"); len(lines) != 4 || lines[0] != "before" ||
		!strings.HasSuffix(lines[1], filepath.Base(folder)) || lines[2] != "wrong" {
		t.Errorf("its file holds %q", said)
	}
}

func TestAChildIsStopped(t *testing.T) {
	for signal, stop := range map[Exit]func(*Child){-15: (*Child).Terminate, -9: (*Child).Kill} {
		child, err := Start([]string{"/bin/sleep", "60"}, "", filepath.Join(t.TempDir(), "output.log"))
		if err != nil {
			t.Fatal(err)
		}
		if exit := child.Exit(); exit != NotEnded {
			t.Errorf("it has ended with %v as it starts", exit)
		}
		stop(child)
		if exit := ended(t, child); exit != signal {
			t.Errorf("it ended with %v, not %v", exit, signal)
		}
		stop(child) // once more changes nothing
	}
}

func TestWhatIsNoProgramIsNotStarted(t *testing.T) {
	if _, err := Start([]string{"/no/such/program"}, "", filepath.Join(t.TempDir(), "output.log")); err == nil {
		t.Error("it was started")
	}
}
