package pytext

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWhatTheSystemRefusesIsSaidAsPythonSaysIt(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "it's not there.json")
	_, read := os.ReadFile(missing)
	for _, c := range []struct {
		err  error
		want string
	}{
		{read, "[Errno 2] No such file or directory: " + Repr(missing)},
		{os.Rename(missing, missing+"x"), "[Errno 2] No such file or directory: " + Repr(missing) + " -> " + Repr(missing+"x")},
		{errors.New("no such thing"), "no such thing"},
	} {
		if got := OSError(c.err); got != c.want {
			t.Errorf("OSError(%v) = %q, Python says %q", c.err, got, c.want)
		}
	}
}
