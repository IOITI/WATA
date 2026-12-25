package release

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
)

// The server's own commands (the wrappers of install_package.sh) have a language too, which no container holds: a pin alone,
// which each wrapper reads at each call, and an install as it starts. It recreates nothing.
const toolsName = "tools"

// toolPrograms must run on the server, from the newest release, before the commands are put in Go.
var toolPrograms = []string{"watadeploy", "watadisk", "watactl"}

// toolWait is how long one of them may take to answer --help. The image's watactl has as long as any command of Docker's:
// its container takes longer to start.
const toolWait = 10 * time.Second

// tools is what the server's commands are in, as their wrappers read it: Python unless the pin says Go.
func (p pins) tools() string {
	if p.language(toolsName) == deploy.Go {
		return deploy.Go
	}
	return deploy.Python
}

// switchTools puts the server's commands in a language, from their next call: nothing is made again, so no guard and no dump.
// To Go, only once the newest release's programs run here; force passes over none of that. The way back asks nothing of the
// Go, nor of Docker.
func (h *host) switchTools(ctx context.Context, language string, e errand) (*pyjson.Object, error) {
	if !slices.Contains([]string{deploy.Python, deploy.Go}, language) {
		return nil, refusef("Not a language of the server's commands: %s (%s or %s)", language, deploy.Python, deploy.Go)
	}
	end, err := h.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer end()
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return nil, err
	}
	before := pinned.tools()
	if language == before {
		h.say("The server's commands are in " + language + " already")
		return pyjson.Obj("steps", []any{}), nil
	}
	newest, err := h.at.newest()
	if err != nil {
		return nil, err
	}
	image := ours + ":" + newest
	back := ""
	if language == deploy.Go {
		if err := h.requireTools(ctx, newest, image); err != nil {
			return nil, err
		}
		back = " (back: WATA_TOOLS=" + deploy.Python + " watadeploy runtime " + toolsName + " " + deploy.Python + ")"
	}
	moves := []*move{{
		container: toolsName, role: toolsName, state: ready, before: image, after: image, from: before, to: language,
		detail: "the server's commands are in " + deploy.LanguageName(language) + " from their next call" + back,
	}}
	pinned.speak(toolsName, language)
	if err := pinned.write(h.at.pins()); err != nil {
		return nil, err
	}
	now := utcNow()
	record := pyjson.Obj("id", newID(), "kind", "runtime", "by", e.by, "force", e.force, "version", newest, "request", nil,
		"started_at", now, "steps", objects(moves), "done", true, "finished_at", now)
	if err := h.remember(record); err != nil {
		return nil, err
	}
	return record, h.tell(ctx, news{over: true, last: record})
}

// requireTools says why the server's commands cannot be put in Go.
func (h *host) requireTools(ctx context.Context, newest, image string) error {
	for _, name := range toolPrograms {
		path := filepath.Join(h.at.base, newest, "bin", name)
		if !isFile(path) || unix.Access(path, unix.X_OK) != nil {
			return refusef("%s is not there, or may not be run: the server's commands stay in Python", path)
		}
		within, cancel := context.WithTimeout(ctx, toolWait)
		child := exec.CommandContext(within, path, "--help") //nolint:gosec // the newest release's own, asked nothing
		child.Env = os.Environ()
		err := child.Run()
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return refusef("%s --help does not run here: the server's commands stay in Python", path)
		}
	}
	able, err := h.docker.runsWatactl(ctx, image)
	if err != nil {
		return err
	}
	if !able {
		return refusef("%s holds no watactl that runs: the server's commands stay in Python", image)
	}
	return nil
}
