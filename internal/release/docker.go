package release

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/process"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// docker is Docker's own command, asked what a deploy needs and nothing else.
type docker struct {
	at  layout
	run func(ctx context.Context, c command) (answer, error)
}

// command is one of Docker's, and how it is run.
type command struct {
	words  []string
	folder string        // where from, this program's own unless said
	input  string        // what it reads
	within time.Duration // two minutes unless said
	given  []string      // variables of its environment, which count before this program's own
}

// answer is what a command gave.
type answer struct {
	code       process.Exit
	out, wrong string
}

const (
	usualWait = 2 * time.Minute
	shortWait = 30 * time.Second // for a question to a container
)

func dockerOf(at layout) *docker {
	program, named := os.LookupEnv("WATA_DOCKER")
	if !named {
		program = dockerProgram
	}
	return &docker{at, func(ctx context.Context, c command) (answer, error) { return run(ctx, program, c) }}
}

// run runs a command to its end. The one that Ctrl+C stops hears it from the terminal as this program does, and has a moment
// to end by itself.
func run(ctx context.Context, program string, c command) (answer, error) {
	within, cancel := context.WithTimeout(ctx, c.within)
	defer cancel()
	var out, wrong bytes.Buffer
	child, tooLong := exec.CommandContext(within, program, c.words...), false //nolint:gosec // Docker's, or the one WATA_DOCKER names
	child.Dir, child.Stdin, child.Stdout, child.Stderr = c.folder, os.Stdin, &out, &wrong
	if c.input != "" {
		child.Stdin = strings.NewReader(c.input)
	}
	if len(c.given) > 0 {
		child.Env = append(os.Environ(), c.given...)
	}
	child.Cancel = func() error {
		if ctx.Err() == nil {
			tooLong = true
		} else {
			time.Sleep(250 * time.Millisecond)
		}
		return child.Process.Kill()
	}
	child.WaitDelay = time.Second // for what it leaves behind with its output in hand
	err := child.Run()
	switch {
	case ctx.Err() != nil:
		return answer{}, ctx.Err()
	case tooLong:
		return answer{}, refusef("docker %s gave no answer within %.0f s", c.words[0], c.within.Seconds())
	case errors.Is(err, exec.ErrNotFound):
		return answer{}, &os.PathError{Op: "exec", Path: program, Err: syscall.ENOENT}
	case child.ProcessState == nil:
		return answer{}, err
	}
	a := answer{code: process.ExitOf(child.ProcessState)}
	if a.out, err = textOf(out.Bytes()); err == nil {
		a.wrong, err = textOf(wrong.Bytes())
	}
	return a, err
}

func textOf(data []byte) (string, error) {
	text, err := pytext.DecodeStrict(data)
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text), err
}

// ask runs a command, and gives what it answered however it ended.
func (d *docker) ask(ctx context.Context, c command) (answer, error) {
	c.within = cmp.Or(c.within, usualWait)
	return d.run(ctx, c)
}

// do runs a command that must succeed, and gives what it printed.
func (d *docker) do(ctx context.Context, c command) (string, error) {
	a, err := d.ask(ctx, c)
	if err != nil || a.code == 0 {
		return a.out, err
	}
	said := pytext.SplitLines(pytext.Strip(cmp.Or(a.wrong, a.out)))
	last := strconv.Itoa(int(a.code))
	if len(said) > 0 {
		last = said[len(said)-1]
	}
	return "", refusef("docker %s failed: %s", strings.Join(c.words[:min(3, len(c.words))], " "), last)
}

// compose runs docker compose in a release's folder, on its files unless others are given, with .env and the pins. A variable
// given to it counts before the same one of either file.
func (d *docker) compose(ctx context.Context, version string, files []string, c command) (string, error) {
	words := []string{"compose"}
	for _, file := range files {
		words = append(words, "-f", file)
	}
	c.words = append(append(words, "--env-file", d.at.env(), "--env-file", d.at.pins()), c.words...)
	c.folder, c.within = d.at.compose(version), cmp.Or(c.within, 5*time.Minute)
	return d.do(ctx, c)
}

// described reads what docker inspect prints: a list, with an object for each that it was asked about.
func described(printed string) ([]*pyjson.Object, error) {
	value, err := pyjson.UnmarshalString(cmp.Or(printed, "[]"))
	if err != nil {
		return nil, err
	}
	list, _ := value.([]any)
	var found []*pyjson.Object
	for _, one := range list {
		if object, is := one.(*pyjson.Object); is {
			found = append(found, object)
		}
	}
	return found, nil
}

func labels(container *pyjson.Object) *pyjson.Object { return container.In("Config").In("Labels") }

// containers are the project's as docker inspect gives them, by their compose service, in its order.
func (d *docker) containers(ctx context.Context) (*pyjson.Object, error) {
	project, err := d.at.project()
	if err != nil {
		return nil, err
	}
	listed, err := d.do(ctx, command{words: []string{"ps", "-a", "-q", "--no-trunc", "--filter", "label=com.docker.compose.project=" + project}})
	if err != nil {
		return nil, err
	}
	found := &pyjson.Object{}
	ids := pytext.Fields(listed)
	if len(ids) == 0 {
		return found, nil
	}
	printed, err := d.do(ctx, command{words: append([]string{"inspect"}, ids...)})
	if err != nil {
		return nil, err
	}
	all, err := described(printed)
	for _, container := range all {
		service := labels(container).Text("com.docker.compose.service")
		if service != "" && labels(container).Text("com.docker.compose.oneoff") != "True" { // that one is a command's
			found.Set(service, container)
		}
	}
	return found, err
}

// look is what Docker knows of a container or an image, nil when there is none.
func (d *docker) look(ctx context.Context, words ...string) (*pyjson.Object, error) {
	a, err := d.ask(ctx, command{words: words})
	if err != nil || a.code != 0 {
		return nil, err
	}
	found, err := described(a.out)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

func (d *docker) container(ctx context.Context, name string) (*pyjson.Object, error) {
	return d.look(ctx, "inspect", name)
}

func (d *docker) image(ctx context.Context, reference string) (*pyjson.Object, error) {
	return d.look(ctx, "image", "inspect", reference)
}

// manifest is what an image runs: src/release/manifest.py says it, given to the image's own Python, so that images made
// before it existed are read too.
func (d *docker) manifest(ctx context.Context, id string) (*pyjson.Object, error) {
	newest, err := d.at.newest()
	if err != nil {
		return nil, err
	}
	script, err := os.ReadFile(filepath.Join(d.at.base, newest, "src", "release", "manifest.py"))
	if err != nil {
		return nil, err
	}
	printed, err := d.do(ctx, command{
		words: []string{"run", "--rm", "-i", "--network", "none", "--entrypoint", "python", id, "-", "--root", "/app"},
		input: string(script), within: 3 * time.Minute,
	})
	if err != nil {
		return nil, err
	}
	value, err := pyjson.UnmarshalString(printed)
	found, _ := value.(*pyjson.Object)
	return found, err
}

// psql gives one answer of the database, known being false when it gives none.
func (d *docker) psql(ctx context.Context, sql string) (text string, known bool, err error) {
	a, err := d.ask(ctx, command{words: []string{
		"exec", database, "psql", "-X", "-q", "-U", "wata", "-d", "wata", "-tA", "-v", "ON_ERROR_STOP=1", "-c", sql,
	}, within: shortWait})
	return pytext.Strip(a.out), err == nil && a.code == 0, err
}

// consumes says whether a queue of RabbitMQ has a consumer.
func (d *docker) consumes(ctx context.Context, name string) (bool, error) {
	a, err := d.ask(ctx, command{words: []string{"exec", queue, "rabbitmqctl", "-q", "list_queues", "name", "consumers"}, within: shortWait})
	if err != nil || a.code != 0 {
		return false, err
	}
	has := false
	for _, line := range pytext.SplitLines(a.out) {
		if parts := pytext.Fields(line); len(parts) == 2 && parts[0] == name && isDigits(parts[1]) {
			has = strings.Trim(parts[1], "0") != ""
		}
	}
	return has, nil
}

func isDigits(text string) bool { return text != "" && strings.Trim(text, "0123456789") == "" }

// processes are the command lines of a container's, known being false when Docker does not say. Docker tells them by their
// PID, and refuses without that column ("Couldn't find PID field").
func (d *docker) processes(ctx context.Context, container string) (lines []string, known bool, err error) {
	a, err := d.ask(ctx, command{words: []string{"top", container, "-eo", "pid,args"}, within: shortWait})
	if err != nil || a.code != 0 {
		return nil, false, err
	}
	for i, line := range pytext.SplitLines(a.out) {
		if parts := pytext.Fields(line); i > 0 && len(parts) > 0 {
			_, arguments, _ := strings.Cut(line, parts[0])
			lines = append(lines, strings.TrimLeftFunc(arguments, pytext.IsSpace))
		}
	}
	return lines, true, nil
}

// answers says whether a server inside a container answers an address at all, whatever its status, and how. The image's
// Python asks: it is there whichever language the service runs in.
func (d *docker) answers(ctx context.Context, container, url string) (bool, string, error) {
	const probe = `import sys, urllib.request, urllib.error
try:
    print(urllib.request.urlopen(sys.argv[1], timeout=10).status)
except urllib.error.HTTPError as e:
    print(e.code)
`
	a, err := d.ask(ctx, command{words: []string{"exec", container, "python", "-c", probe, url}, within: shortWait})
	if status := pytext.Strip(a.out); err == nil && a.code == 0 && isDigits(status) {
		return true, "answering (" + status + ")", nil
	}
	return false, "no answer yet", err
}

func (d *docker) tag(ctx context.Context, source, target string) error {
	_, err := d.do(ctx, command{words: []string{"tag", source, target}})
	return err
}

func (d *docker) removeImage(ctx context.Context, reference string) error {
	_, err := d.ask(ctx, command{words: []string{"image", "rm", reference}}) // one that a container uses stays
	return err
}

// Docker's build cache that no image holds goes once it was unused for a day. What the releases kept were built with (Python,
// the libraries) is in their images: Docker never takes that without --all. Fourteen days kept the layers of every image
// removed for two weeks, 1.5 GB on 2026-11-19.
const cacheUnused = "until=24h"

// freed runs one of Docker's prunes, and gives the bytes that it says it gave back, nil when it says none.
func (d *docker) freed(ctx context.Context, words ...string) (*int64, error) {
	printed, err := d.do(ctx, command{words: words, within: 10 * time.Minute})
	return reclaimed(printed), err
}

// untagged takes away the images that no tag names any more, and no container uses.
func (d *docker) untagged(ctx context.Context) (*int64, error) {
	return d.freed(ctx, "image", "prune", "--force")
}

func (d *docker) buildCache(ctx context.Context) (*int64, error) {
	return d.freed(ctx, "builder", "prune", "--force", "--filter", cacheUnused)
}

// docker image prune ends with "Total reclaimed space: 902.6MB". docker builder prune is buildx's own once that is installed,
// whose table ends with "Total:	1.527GB".
var (
	reclaimedSpace = regexp.MustCompile(`reclaimed space:\s*([\d.]+)\s*([kKmMgGtT]i?)?B`)
	reclaimedTotal = regexp.MustCompile(`(?m)^Total:\s*([\d.]+)\s*([kKmMgGtT]i?)?B\s*$`)
)

func reclaimed(printed string) *int64 {
	found := reclaimedSpace.FindStringSubmatch(printed)
	if found == nil {
		found = reclaimedTotal.FindStringSubmatch(printed)
	}
	if found == nil {
		return nil
	}
	count, _ := strconv.ParseFloat(found[1], 64)
	unit := map[string]float64{"": 1, "k": 1e3, "m": 1e6, "g": 1e9, "t": 1e12, "ki": 1 << 10, "mi": 1 << 20, "gi": 1 << 30, "ti": 1 << 40}
	bytes := int64(count * unit[strings.ToLower(found[2])])
	return &bytes
}

// configProbe is run in an image on config.json: its own validator, whose refusal is cleaned as a log line is.
const configProbe = `
import logging, sys
logging.disable(logging.CRITICAL)
try:
    from src.configuration import ConfigurationManager
    ConfigurationManager("/app/etc/config.json")
except Exception as e:
    try:
        from src.logging_helper.redaction import redact
        said = redact(str(e))
    except Exception:
        said = ""
    print("REFUSED", type(e).__name__ + ":", str(said).replace("\n", " ")[:300])
    sys.exit(1)
print("ACCEPTED")
`

// onConfig is a program of an image, run on config.json as it is now, without network.
func (d *docker) onConfig(image, program string, arguments ...string) command {
	return command{words: append([]string{
		"run", "--rm", "--network", "none", "-v", d.at.config() + ":/app/etc/config.json:ro", "--entrypoint", program, image,
	}, arguments...)}
}

// accepts says whether an image would start on config.json, by the checks of the language it is to run in, and why not. No
// value of the file is ever said as it is.
func (d *docker) accepts(ctx context.Context, image, language string) (bool, string, error) {
	if language == deploy.Both {
		accepted, said, err := d.accepts(ctx, image, deploy.Python)
		if err != nil || !accepted {
			return accepted, said, err
		}
		return d.accepts(ctx, image, deploy.Go)
	}
	c := d.onConfig(image, "python", "-c", configProbe)
	if language == deploy.Go {
		c = d.onConfig(image, "/app/bin/watactl", "check-config", "/app/etc/config.json")
	}
	a, err := d.ask(ctx, c)
	if err != nil {
		return false, "", err
	}
	last := ""
	for _, line := range pytext.SplitLines(a.out) {
		if pytext.Strip(line) != "" {
			last = line
		}
	}
	if a.code == 0 && last == "ACCEPTED" {
		return true, "accepted", nil
	}
	why, refused := strings.CutPrefix(last, "REFUSED ")
	if !refused {
		why = fmt.Sprintf("could not be checked (exit code %d)", a.code)
	}
	return false, pytext.Head(why, 300), nil
}

// check runs src/release/check.py in a release's image, on config.json as it is, without network. inGo are the containers
// that run Go here: what is wrong with the Go then refuses the release, instead of being said.
func (d *docker) check(ctx context.Context, version string, inGo []string, backtestsInGo bool) (answer, error) {
	arguments := []string{"-m", "src.release.check"}
	if len(inGo) > 0 {
		arguments = append(append(arguments, "--go-used"), inGo...)
	}
	if backtestsInGo {
		arguments = append(arguments, "--backtests-in-go")
	}
	c := d.onConfig(ours+":"+version, "python", arguments...)
	c.within = 15 * time.Minute
	return d.ask(ctx, c)
}

// runsWatactl says whether an image holds a watactl that runs.
func (d *docker) runsWatactl(ctx context.Context, image string) (bool, error) {
	a, err := d.ask(ctx, command{words: []string{
		"run", "--rm", "--network", "none", "--pull", "never", "--entrypoint", "/app/bin/watactl", image, "--help",
	}})
	if isRefusal(err) { // no answer in time
		return false, nil
	}
	return err == nil && a.code == 0, err
}
