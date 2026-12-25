package shipped

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pytext"
)

// Check is something that is looked at before any container runs on an image.
type Check struct {
	Of string
	// Look gives what is worth saying of it, "" for nothing, or what is wrong.
	Look func(ctx context.Context) (string, error)
}

// Checks are those of the image itself, the release in a folder: what its services run is there, and what they need of the
// system.
func Checks(root string) []Check {
	return []Check{
		{"the release and its Node", func(ctx context.Context) (string, error) { return versions(ctx, root) }},
		{"the programs", func(context.Context) (string, error) { return programs(root) }},
		{"the console's pages, the Pine runner and its checker", func(context.Context) (string, error) { return "", folders(root) }},
		// Saxo, Capital.com, Telegram and Anthropic are asked over TLS: without them, a service starts and hears nobody.
		{"the certificates of the system", func(context.Context) (string, error) { return "", certificates() }},
		{"what a backtest is made with", func(context.Context) (string, error) { return backtests(root) }},
	}
}

func versions(ctx context.Context, root string) (string, error) {
	version, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return "", err
	}
	node := said(ctx, "node", "--version")
	if node == "" {
		return "", errors.New("node does not run here")
	}
	return "WATA " + pytext.Strip(string(version)) + ", Node " + node, nil
}

// programs says how many there are, or which are not there: those of the build, and those that the compose file names.
func programs(root string) (string, error) {
	made, err := builtIn(root)
	if err != nil {
		return "", err
	}
	needed := slices.Collect(maps.Keys(made.Programs))
	for _, s := range Services {
		needed = append(append(needed, s.Program()), s.Children...)
	}
	slices.Sort(needed)
	needed = slices.Compact(needed)
	missing := slices.DeleteFunc(slices.Clone(needed), func(name string) bool {
		path := filepath.Join(root, "bin", name)
		return isFile(path) && unix.Access(path, unix.X_OK) == nil
	})
	if len(missing) > 0 {
		return "", errors.New("missing: " + strings.Join(missing, ", "))
	}
	return fmt.Sprintf("%d, built by %s", len(needed), made.Go), nil
}

func isFile(path string) bool {
	about, err := os.Stat(path)
	return err == nil && about.Mode().IsRegular()
}

// folders says which of what package.sh builds is not there.
func folders(root string) error {
	var missing []string
	for _, path := range []string{pages + "/index.html", runner + "/runner.mjs", checker + "/check.mjs"} {
		if !isFile(filepath.Join(root, filepath.FromSlash(path))) {
			missing = append(missing, path)
		}
	}
	if len(missing) > 0 {
		return errors.New("missing: " + strings.Join(missing, ", "))
	}
	return nil
}

func certificates() error {
	pool, err := x509.SystemCertPool()
	if err == nil && pool.Equal(x509.NewCertPool()) {
		err = errors.New("none: nobody can be asked over TLS")
	}
	return err
}

func backtests(root string) (string, error) {
	made, err := builtIn(root)
	if err == nil && made.Backtests == "" {
		err = errors.New("not said by the build")
	}
	if err != nil {
		return "", err
	}
	return made.Backtests, nil
}

// Say makes each check, says what came of it on a line of its own, and gives whether they all passed. It is read by whoever
// installs, so a value of the configuration that an error holds is cleaned out of it, as it is of a log line.
func Say(ctx context.Context, checks []Check, out io.Writer) bool {
	var secrets logging.Secrets
	wrong := 0
	for _, one := range checks {
		result, detail := "ok      ", ""
		more, err := one.Look(ctx)
		if err != nil {
			result, more = "FAILED  ", pytext.Head(strings.ReplaceAll(secrets.Redact(err.Error()), "\n", " "), 300)
			wrong++
		}
		if more != "" {
			detail = ": " + more
		}
		fmt.Fprintln(out, result+one.Of+detail)
	}
	if wrong > 0 {
		fmt.Fprintf(out, "%d check(s) failed\n", wrong)
		return false
	}
	fmt.Fprintln(out, "Every check passed")
	return true
}
