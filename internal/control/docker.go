package control

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	lookWithin = 10 * time.Second
	// A restart waits for the time that the container has to stop in (a minute for the trader), then for its start.
	restartWithin = 150 * time.Second
)

// docker is the only way to Docker: a look at the container of one of WATA's services, and its restart.
//
// A socket mounted read-only restricts nothing: whoever reaches it can ask for anything, a container that mounts the disk
// of the server included. So there are these two calls and the ping, written here, and no container but those of the list.
type docker struct {
	engine *ask.Client

	mu      sync.Mutex
	version string // of its API
}

func dockerAt(socket string) *docker { return &docker{engine: ask.Through(socket, lookWithin)} }

// refusal is what Docker answered when it did not do what it was asked.
type refusal string

func (r refusal) Error() string { return string(r) }

func refusedBy(answer *ask.Answer, s service) error {
	return refusal(fmt.Sprintf("Docker answered %d for %s: %s", answer.Status, s.container, pytext.Head(pytext.Decode(answer.Body), 200)))
}

// look gives what Docker knows of a service's container, nil when there is none: its profile is off.
func (d *docker) look(ctx context.Context, s service) (*pyjson.Object, error) {
	answer, err := d.ask(ctx, http.MethodGet, s, "json", lookWithin)
	switch {
	case err != nil:
		return nil, err
	case answer.Status == http.StatusNotFound:
		return nil, nil
	case answer.Status != http.StatusOK:
		return nil, refusedBy(answer, s)
	}
	return answer.Object()
}

// restart stops a service's container and starts it again. It says no time to stop in (t): Docker then gives the
// container's own (stop_grace_period), in which the trader ends the signal in hand, and the monitor its sale.
func (d *docker) restart(ctx context.Context, s service) error {
	answer, err := d.ask(ctx, http.MethodPost, s, "restart", restartWithin)
	if err == nil && answer.Status != http.StatusNoContent {
		err = refusedBy(answer, s)
	}
	return err
}

func (d *docker) ask(ctx context.Context, method string, s service, what string, within time.Duration) (*ask.Answer, error) {
	version, err := d.api(ctx)
	if err != nil {
		return nil, err
	}
	// The host is nobody's: the request goes to the socket.
	return d.engine.Do(ctx, ask.Request{Method: method, URL: "http://docker/v" + version + "/containers/" + s.container + "/" + what, Within: within})
}

var apiVersion = regexp.MustCompile(`^1\.\d{1,3}$`)

// api is the version of its API that Docker serves, asked once, and at which every call is then made, as Docker's own
// client does: one written here would be refused some day as too old (Docker 29 refuses those before 1.44). What is read
// of a container has kept its shape for years.
func (d *docker) api(ctx context.Context) (string, error) {
	d.mu.Lock()
	known := d.version
	d.mu.Unlock()
	if known != "" {
		return known, nil
	}
	answer, err := d.engine.Do(ctx, ask.Request{Method: http.MethodGet, URL: "http://docker/_ping"})
	if err != nil {
		return "", err
	}
	version := answer.Headers.Get("Api-Version")
	if answer.Status != http.StatusOK || !apiVersion.MatchString(version) {
		return "", refusal(fmt.Sprintf("Docker's ping answered %d without the version of its API", answer.Status))
	}
	d.mu.Lock()
	d.version = version
	d.mu.Unlock()
	return version, nil
}

// isWatas says whether a container is the one of WATA's compose file that it is named for, on WATA's image.
func (s service) isWatas(container *pyjson.Object) bool {
	config := inside(container, "Config")
	image, _ := config.Get("Image").(string)
	return inside(config, "Labels").Get("com.docker.compose.service") == s.container && strings.HasPrefix(image, "wata-base:")
}

// said is a container as the console shows it: whether it runs and since when, how often it was started again, and how it
// ended.
func (s service) said(container *pyjson.Object) *pyjson.Object {
	said := pyjson.Obj("service", s.id, "container", s.container)
	if container == nil {
		return said.Set("state", "absent")
	}
	state := inside(container, "State")
	said.Set("state", "unknown")
	if state.Has("Status") {
		said.Set("state", state.Get("Status"))
	}
	said.Set("running", pyjson.Truthy(state.Get("Running")))
	said.Set("started_at", state.Get("StartedAt"))
	said.Set("finished_at", state.Get("FinishedAt"))
	said.Set("exit_code", state.Get("ExitCode"))
	said.Set("oom_killed", pyjson.Truthy(state.Get("OOMKilled")))
	said.Set("restart_count", int64(0))
	if container.Has("RestartCount") {
		said.Set("restart_count", container.Get("RestartCount"))
	}
	return said.Set("image", inside(container, "Config").Get("Image"))
}

// inside is a part of what Docker says, with nothing in it when Docker leaves it out or says null.
func inside(of *pyjson.Object, key string) *pyjson.Object {
	part, _ := of.Get(key).(*pyjson.Object)
	return part
}
