package replica

import (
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

func (c Container) docker(ctx context.Context, arguments ...string) (string, error) {
	said, err := exec.CommandContext(ctx, "docker", arguments...).CombinedOutput()
	text := strings.TrimSpace(string(said))
	if err != nil {
		return "", fmt.Errorf("docker %s: %w: %s", arguments[0], err, text[max(0, len(text)-500):])
	}
	return text, nil
}

func (c Container) Running(ctx context.Context) (bool, error) {
	said, err := c.docker(ctx, "inspect", "--format", "{{.State.Running}}", c.Name)
	return said == "true", err
}

func (c Container) Start(ctx context.Context) error {
	if c.Stopped != "" && exists(c.Stopped) {
		return errors.New("WATA is stopped by hand on this server.")
	}
	_, err := c.docker(ctx, "start", c.Name)
	return err
}

// Stop gives it the time to write everything: killed before, its data would have to be copied again. PostgreSQL's image is told
// to stop by SIGINT, which waits for nobody that is connected.
func (c Container) Stop(ctx context.Context) error {
	patience := 45
	if end, is := ctx.Deadline(); is {
		patience = max(1, int(time.Until(end).Seconds())-2)
	}
	_, err := c.docker(ctx, "stop", "--time", strconv.Itoa(patience), c.Name)
	return err
}

// Copy runs pg_basebackup in a container of its own, on the same image, that sees the folder beside the data's and the way to the
// leader, and has no network.
func (c Container) Copy(ctx context.Context, into, slot string) error {
	said, err := c.docker(ctx, "inspect", "--format", `{{.Config.Image}}{{range .Mounts}}{{"\n"}}{{.Destination}}|{{.Source}}{{end}}`, c.Name)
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
	_, _ = c.docker(ctx, "rm", "--force", name) // of an agent that was ended
	defer func() {
		limited, end := context.WithTimeout(context.Background(), 20*time.Second)
		defer end()
		_, _ = c.docker(limited, "rm", "--force", name)
	}()
	folder := "/copy"
	_, err = c.docker(ctx, "run", "--name", name, "--network", "none", "--user", "root", "--volume", filepath.Dir(into)+":"+folder, "--volume", link+":/run/wata-leader",
		"--entrypoint", "sh", lines[0], "-ec",
		`install -d -o postgres -g postgres -m 700 "$1"; exec su-exec postgres pg_basebackup -h /run/wata-leader -U wata -D "$1" -X stream -S "$2" -c fast --no-password`,
		"sh", path.Join(folder, filepath.Base(into)), slot)
	return err
}
