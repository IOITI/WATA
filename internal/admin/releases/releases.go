// Package releases is what the console's System page says of a deploy: the release each container runs, what waits for the
// newest one and what holds it back; and what the operator asks of it.
//
// The console holds no Docker, no compose file and no pin. On the server, watadeploy writes what it knows in a file that the
// console may only read. The console leaves its requests in a folder of its own, where watadeploy takes them: it accepts the
// newest release alone, for containers that wait for it, and reads the guards again itself, whatever was asked.
package releases

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/jsonfile"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

const (
	// silent is how long after its last word an apply said to run is taken for over: its command ended without one, killed
	// or the server restarted. The longest silence of one that runs is a dump, then every container stopped and started.
	silent = time.Hour
	// awaited is how long a cleanup asked is waited for: watadeploy refuses one asked longer ago.
	awaited = 10 * time.Minute
	// longestAsker is in characters.
	longestAsker = 80
)

// waitingKinds are those of a container that waits: for a change of its own, or for the platform alone (Python, the system),
// which moves when it is asked.
var waitingKinds = []string{"change", "optional"}

const (
	nothingSaid = "watadeploy has said nothing yet on this server: run watadeploy status there"
	busy        = "An apply is under way: wait for it to end"
)

// Releases are what watadeploy says of them, and what is asked of it.
type Releases struct {
	StatusFile string // watadeploy's
	Folder     string // the console's own: its requests, and what it has announced
	ConfigPath string

	Notify  func(ctx context.Context, text string) error // Telegram; nil for none
	Publish func(kind string, data *pyjson.Object)       // the pages
	Log     *slog.Logger
	Now     func() time.Time // the clock when nil

	// What follows is the looks' alone.
	seen      time.Time      // when the status was last written, at the last look
	again     time.Time      // before which nothing is told: Telegram did not take the last of it
	unwritten *pyjson.Object // what was announced and could not be written down; nil once it is
}

// Here is where watadeploy writes its status, and the folder where the console leaves it its requests.
func Here() (statusFile, folder string) {
	return filepath.Join(shared(), "release", "status.json"), filepath.Join(shared(), "admin", "deploy")
}

func (r *Releases) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return pytime.Now()
}

// ago is a moment before now, as watadeploy and the console write theirs: these texts compare as the moments do.
func (r *Releases) ago(long time.Duration) string { return pytime.ISOSeconds(r.now().Add(-long).UTC()) }

func (r *Releases) requests() string { return filepath.Join(r.Folder, "requests") }

// Status is what watadeploy last wrote, empty while it has said nothing.
func (r *Releases) Status() *pyjson.Object {
	status, err := jsonfile.Object(r.StatusFile)
	if err != nil {
		return &pyjson.Object{}
	}
	return status
}

// Applying is the apply under way by a status, nil for none. The console's own restarts wait for its end.
func (r *Releases) Applying(status *pyjson.Object) *pyjson.Object {
	apply, is := status.Get("applying").(*pyjson.Object)
	if !is || pyjson.Truthy(apply.Get("done")) {
		return nil
	}
	if at, said := status.Get("at").(string); said && at < r.ago(silent) {
		return nil
	}
	return apply
}

// Waiting are the containers that wait for the newest release, by their names.
func Waiting(status *pyjson.Object) *pyjson.Object {
	waiting := &pyjson.Object{}
	for _, one := range status.Objects("containers") {
		if name := one.Text("container"); name != "" && slices.Contains(waitingKinds, one.Text("kind")) {
			waiting.Set(name, one)
		}
	}
	return waiting
}

// Summary is what runs where, in short; nil while watadeploy has said nothing.
func (r *Releases) Summary() *pyjson.Object {
	status := r.Status()
	if status.Len() == 0 {
		return nil
	}
	versions := &pyjson.Object{}
	for _, one := range status.Objects("containers") {
		if pyjson.Truthy(one.Get("version")) {
			versions.Set(one.Text("container"), one.Get("version"))
		}
	}
	return pyjson.Obj(
		"newest", status.Get("newest"), "containers", versions, "waiting", names(Waiting(status)),
		"applying", r.Applying(status).Len() > 0,
	)
}

// names are those of the containers that wait, in the order of the alphabet.
func names(waiting *pyjson.Object) []string {
	return append([]string{}, slices.Sorted(waiting.Keys())...)
}

// Ask leaves a request for watadeploy to apply the newest release to some containers. What it would refuse is refused here
// first, and said.
func (r *Releases) Ask(containers []string, force bool, by string) (*pyjson.Object, error) {
	status := r.Status()
	if err := r.mayAsk(status); err != nil {
		return nil, err
	}
	waiting := Waiting(status)
	var wanted, strangers []string
	for _, name := range containers {
		if slices.Contains(wanted, name) {
			continue
		}
		wanted = append(wanted, name)
		if !waiting.Has(name) {
			strangers = append(strangers, name)
		}
	}
	if len(wanted) == 0 {
		return nil, refuse.NotPossiblef("No container named")
	}
	if len(strangers) > 0 {
		return nil, refuse.NotPossiblef("Not waiting for %s: %s", pytext.Str(status.Get("newest")), strings.Join(strangers, ", "))
	}
	return r.leave(pyjson.Obj("version", status.Get("newest"), "containers", wanted, "force", force), by)
}

// AskCleanup leaves a request for watadeploy's cleanup, which names nothing: watadeploy decides what goes. It is refused while
// an apply, or another one, is under way.
func (r *Releases) AskCleanup(by string) (*pyjson.Object, error) {
	status := r.Status()
	if err := r.mayAsk(status); err != nil {
		return nil, err
	}
	if r.CleanupWaiting(status) != nil {
		return nil, refuse.NotPossiblef("A cleanup was asked already: wait for it to end")
	}
	return r.leave(pyjson.Obj("action", "cleanup"), by)
}

func (r *Releases) mayAsk(status *pyjson.Object) error {
	switch {
	case !pyjson.Truthy(status.Get("newest")):
		return refuse.NotPossiblef(nothingSaid)
	case r.Applying(status).Len() > 0:
		return refuse.NotPossiblef(busy)
	}
	return nil
}

// leave puts a request in the folder that watadeploy looks in, under a name of its own.
func (r *Releases) leave(asked *pyjson.Object, by string) (*pyjson.Object, error) {
	name := make([]byte, 16)
	_, _ = rand.Read(name) // it never fails
	id := hex.EncodeToString(name)
	request := pyjson.Obj("id", id)
	for key, value := range asked.All() {
		request.Set(key, value)
	}
	request.Set("asked_by", pytext.Head(by, longestAsker)).Set("asked_at", r.ago(0))
	return request, r.write(filepath.Join(r.requests(), id+".json"), request)
}

func (r *Releases) write(path string, value *pyjson.Object) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // watadeploy looks in it
		return err
	}
	return jsonfile.Write(path, value, pyjson.Style{SortKeys: true})
}

// CleanupWaiting is a cleanup asked and not done yet, nil for none: its request is still in the folder, or watadeploy has
// accepted it.
func (r *Releases) CleanupWaiting(status *pyjson.Object) *pyjson.Object {
	answered := map[string]bool{}
	for _, one := range status.Objects("requests") {
		answered[one.Text("id")] = one.Get("state") != nil
	}
	left, _ := os.ReadDir(r.requests()) // none was ever asked
	for _, file := range left {
		id, is := strings.CutSuffix(file.Name(), ".json")
		if !is || id == "" || answered[id] {
			continue
		}
		request, err := jsonfile.Object(filepath.Join(r.requests(), file.Name()))
		if err != nil || request.Get("action") != "cleanup" {
			continue
		}
		if at := request.Text("asked_at"); at >= r.ago(awaited) {
			return pyjson.Obj("id", id, "state", "asked", "at", at)
		}
	}
	for _, one := range status.Objects("requests") {
		if one.Get("action") == "cleanup" && one.Get("state") == "accepted" {
			return one
		}
	}
	return nil
}
