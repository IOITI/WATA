package replica

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Container is the machine of a server: PostgreSQL in Docker, as WATA's compose files made it.
type Container struct {
	Name    string
	Stopped string // a file that is there while WATA is stopped by hand: the container is then left alone
}

const (
	inspectWithin = 5 * time.Second
	dockerWithin  = 30 * time.Second // to start a container, or to remove one
	endsWithin    = 2 * time.Second  // docker itself, once it is told to
)

// docker runs one of its commands. Docker may hang, and the keeper waits for it: each has its time, but for the copy, 0.
func (c Container) docker(ctx context.Context, within time.Duration, arguments ...string) (string, error) {
	if within > 0 {
		limited, end := context.WithTimeoutCause(ctx, within, fmt.Errorf("no answer in %.0f s", within.Seconds()))
		defer end()
		ctx = limited
	}
	var said, wrong bytes.Buffer
	run := exec.CommandContext(ctx, "docker", arguments...)
	run.Stdout, run.Stderr, run.WaitDelay = &said, &wrong, endsWithin
	if err := run.Run(); err != nil {
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		}
		text := strings.TrimSpace(wrong.String())
		text = text[max(0, len(text)-500):]
		// No more than that: of its own socket, when Docker is stopped, it says "no such file".
		if low := strings.ToLower(text); strings.Contains(low, "no such container") || strings.Contains(low, "no such object") {
			err = errAbsent
		}
		return "", fmt.Errorf("docker %s: %w: %s", arguments[0], err, text)
	}
	return strings.TrimSpace(said.String()), nil
}

// errAbsent is a container that was never made, or was removed.
var errAbsent = errors.New("it is not there")

func (c Container) Running(ctx context.Context) (bool, error) {
	said, err := c.docker(ctx, inspectWithin, "inspect", "--type", "container", "--format", "{{.State.Running}}", c.Name)
	if errors.Is(err, errAbsent) {
		return false, nil
	}
	return said == "true", err
}

func (c Container) Start(ctx context.Context) error {
	if c.Stopped != "" && exists(c.Stopped) {
		return ErrStopped
	}
	_, err := c.docker(ctx, dockerWithin, "start", c.Name)
	return err
}

// Stop gives it the time to write everything: killed before, its data would have to be copied again. PostgreSQL's image is told
// to stop by SIGINT, which waits for nobody that is connected.
func (c Container) Stop(ctx context.Context) error {
	patience := 45
	if end, is := ctx.Deadline(); is {
		patience = max(1, int(time.Until(end).Seconds())-2)
	}
	_, err := c.docker(ctx, time.Duration(patience+1)*time.Second, "stop", "--time", strconv.Itoa(patience), c.Name)
	if errors.Is(err, errAbsent) {
		return nil
	}
	return err
}

// Copy runs pg_basebackup in a container of its own, on the same image, that sees the folder beside the data's and the way to the
// leader, and has no network.
func (c Container) Copy(ctx context.Context, into, slot string) error {
	said, err := c.docker(ctx, inspectWithin, "inspect", "--type", "container", "--format", `{{.Config.Image}}{{range .Mounts}}{{"\n"}}{{.Destination}}|{{.Source}}{{end}}`, c.Name)
	if err != nil {
		return err
	}
	lines := strings.Split(said, "\n")
	link := ""
	for _, one := range lines[1:] {
		if at, from, _ := strings.Cut(one, "|"); at == "/run/wata-leader" {
			link = from
		}
	}
	if link == "" {
		return errors.New("PostgreSQL's container does not see the way to the leader: it was made by a release before 1.3.0.")
	}
	name := c.Name + "-copy"
	// With the volume that PostgreSQL's image has made for each of its containers.
	removes := func(ctx context.Context) { _, _ = c.docker(ctx, dockerWithin, "rm", "--force", "--volumes", name) }
	removes(ctx) // that of an agent which was ended
	defer removes(context.WithoutCancel(ctx))
	folder := "/copy"
	// As root first: each install leaves the folder that the data's stands in to root alone, and pg_basebackup goes through it as
	// postgres.
	_, err = c.docker(ctx, 0, "run", "--name", name, "--network", "none", "--user", "root", "--volume", filepath.Dir(into)+":"+folder, "--volume", link+":/run/wata-leader",
		"--entrypoint", "sh", lines[0], "-ec",
		`chmod go+x "${1%/*}"; install -d -o postgres -g postgres -m 700 "$1"; exec su-exec postgres pg_basebackup -h /run/wata-leader -U wata -D "$1" -X stream -S "$2" -c fast --no-password`,
		"sh", path.Join(folder, filepath.Base(into)), slot)
	return err
}
