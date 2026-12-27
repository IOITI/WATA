package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/pause"
)

// Host is what the agent does of its server beside the database: the containers of WATA and the firewall.
type Host interface {
	// Ungated names the containers of WATA that run and would trade without asking who leads.
	Ungated(ctx context.Context) ([]string, error)
	Stop(ctx context.Context, containers []string) error
	// Ways says whether the database's container has the ways of the copies.
	Ways(ctx context.Context) (bool, error)
	// Admits has the firewall let these addresses reach the agents' port, and no other; any address when there is none.
	Admits(ctx context.Context, from []string) error
	Machine(ctx context.Context) (Machine, error)
}

const hostLookedEvery = 10 * time.Second

// minds looks after this server: nothing of WATA trades here without asking who leads, and nobody else reaches the port.
func (a *Agent) minds(ctx context.Context) {
	said, trades := "", ""
	for {
		var wrong error
		if !a.settings.VoteOnly {
			names, err := a.Host.Ungated(ctx)
			which := strings.Join(names, ", ")
			switch {
			case which != "" && a.anotherLeads():
				a.Log.Error(fmt.Sprintf("Stopped on a server that does not lead, since they would trade without asking who does: %s. watadeploy full makes them again.", which))
				err = a.Host.Stop(ctx, names)
			case which != "" && which != trades:
				a.Log.Warn(fmt.Sprintf("Some of WATA's programs here do not ask who leads, and would go on trading beside another server: %s. watadeploy full makes them again.", which))
			}
			trades, wrong = which, err
		}
		if seen, err := a.Host.Machine(ctx); err != nil {
			wrong = errors.Join(wrong, err)
		} else {
			a.machine.Store(&seen)
		}
		words := ""
		if wrong = errors.Join(wrong, a.admits(ctx)); wrong != nil {
			words = wrong.Error()
		}
		if words != said && words != "" && ctx.Err() == nil {
			a.Log.Warn("This server could not be seen to: " + words)
		}
		said = words
		every := hostLookedEvery
		if a.door.expects() || a.Timing.Lead < hostLookedEvery {
			every = time.Second
		}
		if pause.For(ctx, every) != nil {
			return
		}
	}
}

// anotherLeads says whether another server is known to lead. While nobody is, this one may be the only one there is, its programs
// not made again yet: they are left alone.
func (a *Agent) anotherLeads() bool {
	leader := a.known.Load().leader
	return !a.settings.VoteOnly && (leader != "" && leader != a.settings.Name || a.over.Load() != nil)
}

// admits has the firewall let in who may come now, and says whether it does.
func (a *Agent) admits(ctx context.Context) error {
	a.wall.Lock()
	defer a.wall.Unlock()
	from, err := a.admitted(ctx)
	if err != nil || a.admitting != nil && slices.Equal(from, a.admitting) {
		return err
	}
	if err := a.Host.Admits(ctx, from); err != nil {
		return err
	}
	a.admitting = append([]string{}, from...)
	return nil
}

// admitted are the addresses of the other servers, none while one is invited, whose address is not known yet.
func (a *Agent) admitted(ctx context.Context) ([]string, error) {
	if a.door.expects() {
		return nil, nil
	}
	from, known := []string{}, a.known.Load()
	for i, m := range slices.Concat(known.members, known.behind) { // those left behind may come too, to be told so
		if m.Key == a.key.Print() {
			continue
		}
		host, _, err := net.SplitHostPort(m.Address)
		if err != nil {
			return nil, err
		}
		limited, end := context.WithTimeout(ctx, askWithin)
		found, err := net.DefaultResolver.LookupHost(limited, host)
		end()
		if err != nil && i < len(known.members) {
			return nil, err
		}
		from = append(from, found...)
	}
	slices.Sort(from)
	if from = slices.Compact(from); len(from) == 0 {
		from = append(from, "127.0.0.1") // alone: nobody is to come
	}
	return from, nil
}

// fits says why another server may not come in yet: this one's programs would go on trading beside it.
func (a *Agent) fits(ctx context.Context) error {
	if a.Host == nil {
		return nil
	}
	names, err := a.Host.Ungated(ctx)
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return fmt.Errorf("Some of WATA's programs here do not ask yet who leads (%s): watacluster start makes them again, with the market closed.", strings.Join(names, ", "))
	}
	has, err := a.Host.Ways(ctx)
	if err == nil && !has {
		err = errors.New("The database here cannot be copied yet: watacluster start makes its container again, with the market closed.")
	}
	return err
}

// linux is a server as WATA's install makes it.
type linux struct {
	folder string
	run    func(ctx context.Context, name string, arguments ...string) (string, error)
}

func runs(ctx context.Context, name string, arguments ...string) (string, error) {
	ctx, end := context.WithTimeout(ctx, 2*time.Minute)
	defer end()
	c := exec.CommandContext(ctx, name, arguments...) //nolint:gosec // the server's own programs
	var said, wrong bytes.Buffer
	c.Stdout, c.Stderr = &said, &wrong
	if err := c.Run(); err != nil { // what it said before it failed is not repeated: it may hold a password
		text := strings.TrimSpace(wrong.String())
		return "", fmt.Errorf("%s %s: %w: %s", name, arguments[0], err, text[max(0, len(text)-500):])
	}
	return strings.TrimSpace(said.String()), nil
}

// asked is what is read of a container: of all that it is told, whether it asks who leads and what it is. The rest holds passwords.
const asked = `{{.Name}}|{{.Config.Image}}{{range .Config.Env}}{{if eq (index (split . "=") 0) "WATA_CLUSTER" "WATA_APP_ROLE"}}|{{.}}{{end}}{{end}}`

func (l linux) Ungated(ctx context.Context) (names []string, err error) {
	ids, err := l.run(ctx, "docker", "ps", "--quiet", "--no-trunc")
	if err != nil || ids == "" {
		return nil, err
	}
	// One that ends in between is asked about for nothing: docker inspect then fails, and all are looked at again soon.
	said, err := l.run(ctx, "docker", append([]string{"inspect", "--format", asked}, strings.Fields(ids)...)...)
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(said) {
		parts := strings.Split(strings.TrimSpace(line), "|")
		if len(parts) < 2 || !strings.HasPrefix(parts[1], "wata-base:") {
			continue
		}
		role := ""
		for _, one := range parts[2:] {
			if is, found := strings.CutPrefix(one, "WATA_APP_ROLE="); found {
				role = is
			}
		}
		// One without a role is a command that a deploy runs, as its check of a new image. What restarts the others trades nothing,
		// and runs on each server.
		if role != "" && role != "service_control" && !slices.Contains(parts[2:], lease.Variable+"=on") {
			names = append(names, strings.TrimPrefix(parts[0], "/"))
		}
	}
	slices.Sort(names)
	return names, nil
}

func (l linux) Stop(ctx context.Context, containers []string) error {
	_, err := l.run(ctx, "docker", append([]string{"stop"}, containers...)...)
	return err
}

func (l linux) Ways(ctx context.Context) (bool, error) {
	said, err := l.run(ctx, "docker", "inspect", "--format", `{{range .Mounts}}{{.Destination}} {{end}}`, "postgres")
	return slices.Contains(strings.Fields(said), "/run/wata-leader"), err
}

func (l linux) Machine(ctx context.Context) (m Machine, err error) {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(l.folder, &disk); err != nil {
		return m, err
	}
	if disk.Blocks > 0 {
		m.DiskFree = int(disk.Bavail * 100 / disk.Blocks)
	}
	if text, err := os.ReadFile("/proc/meminfo"); err == nil {
		m.MemoryFree = memoryFree(string(text))
	}
	m.Containers = []Container{}
	if _, err := exec.LookPath("docker"); err != nil {
		return m, nil //nolint:nilerr // a server that only votes has none
	}
	said, err := l.run(ctx, "docker", "ps", "--all", "--format", "{{.Names}}|{{.State}}|{{.Image}}|{{.Status}}")
	if err != nil {
		return m, err
	}
	for line := range strings.Lines(said) {
		if parts := strings.Split(strings.TrimSpace(line), "|"); len(parts) == 4 {
			_, release, _ := strings.Cut(parts[2], ":")
			m.Containers = append(m.Containers, Container{Name: parts[0], State: parts[1], Release: release, Since: parts[3]})
		}
	}
	slices.SortFunc(m.Containers, func(a, b Container) int { return strings.Compare(a.Name, b.Name) })
	return m, nil
}

// memoryFree is the share of the memory that a program could still have, in percent, by what Linux says of it.
func memoryFree(meminfo string) int {
	of := map[string]int{}
	for line := range strings.Lines(meminfo) {
		if parts := strings.Fields(line); len(parts) >= 2 {
			of[strings.TrimSuffix(parts[0], ":")], _ = strconv.Atoi(parts[1])
		}
	}
	if of["MemTotal"] == 0 {
		return 0
	}
	return of["MemAvailable"] * 100 / of["MemTotal"]
}

const firewallFile = "firewall.json"

// Admits changes the rules of ufw that differ from those it made last, which it keeps written down: the others are the
// operator's.
func (l linux) Admits(ctx context.Context, from []string) error {
	if len(from) == 0 {
		from = []string{"any"}
	}
	at := filepath.Join(l.folder, firewallFile)
	var made []string
	text, err := os.ReadFile(at)
	if err == nil {
		err = json.Unmarshal(text, &made)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	rule := func(one string) []string {
		return []string{"allow", "proto", "tcp", "from", one, "to", "any", "port", strconv.Itoa(Port)}
	}
	keep := func(now []string) error {
		text, err := json.Marshal(now)
		if err != nil {
			return err
		}
		return os.WriteFile(at, text, 0o600)
	}
	if err := keep(union(made, from)); err != nil { // before: a rule that nobody remembers would stay for good
		return err
	}
	for _, one := range from {
		if _, err := l.run(ctx, "ufw", append(rule(one), "comment", "wata cluster")...); err != nil {
			return err
		}
	}
	for _, one := range made {
		if !slices.Contains(from, one) {
			if _, err := l.run(ctx, "ufw", append([]string{"--force", "delete"}, rule(one)...)...); err != nil {
				return err
			}
		}
	}
	return keep(from)
}

func union(a, b []string) []string {
	all := slices.Concat(a, b)
	slices.Sort(all)
	return slices.Compact(all)
}
