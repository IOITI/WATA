package release

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/plain"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// The console leaves what it asks as a file in a folder of its own, which systemd watches (watadeploy-requests.path).
var requestsIn = []string{"var", "lib", "admin", "deploy", "requests"}

const (
	mostOfRequest  = 4096 // bytes
	requestOld     = 10 * time.Minute
	requestsKept   = 50
	mostContainers = 20
)

var requestID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// left is an entry of the console's folder.
type left struct {
	name    string
	changed float64 // in seconds since 1970
}

// serveRequests carries out each request that the console left, the oldest first, and says how many there were.
//
// The folder is worked through as it was opened, and never by its path: one that was made a link to another folder of the
// server is refused, and nothing there is listed, moved or removed.
func (h *host) serveRequests(ctx context.Context) (int, error) {
	folder, err := plain.Folder(h.at.base, requestsIn...)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return 0, nil
	case err != nil:
		h.say("The admin's requests folder (" + filepath.Join(h.at.base, filepath.Join(requestsIn...)) + ") is not a plain folder (" +
			reason(err) + "): nothing of it is served")
		return 0, nil
	}
	defer folder.Close() //nolint:errcheck // read only
	names, err := folder.Readdirnames(-1)
	if err != nil {
		return 0, err
	}
	var found []left
	for _, name := range names {
		about, err := lookIn(folder, name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return 0, err
		}
		found = append(found, left{name, float64(about.Mtim.Sec) + 1e-9*float64(about.Mtim.Nsec)})
	}
	slices.SortFunc(found, func(a, b left) int {
		return cmp.Or(cmp.Compare(a.changed, b.changed), cmp.Compare(a.name, b.name))
	})
	if err := os.MkdirAll(h.at.own(), 0o755); err != nil { //nolint:gosec // the console reads a folder beside it
		return 0, err
	}
	if err := os.Mkdir(h.at.requests(), 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return 0, err
	}
	served := 0
	for _, one := range found {
		was, err := h.serveLeft(ctx, folder, one.name)
		if err != nil {
			return served, err
		}
		if was {
			served++
		}
	}
	return served, h.pruneRequests()
}

// lookIn is what the system knows of an entry of a folder, of a link itself when it is one.
func lookIn(folder *os.File, name string) (*unix.Stat_t, error) {
	about := &unix.Stat_t{}
	if err := unix.Fstatat(int(folder.Fd()), name, about, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return nil, &os.PathError{Op: "stat", Path: name, Err: err}
	}
	return about, nil
}

// removeIn removes an entry of a folder: a link itself, and never what it leads to.
func removeIn(folder *os.File, name string) error {
	if err := unix.Unlinkat(int(folder.Fd()), name, 0); err != nil {
		return &os.PathError{Op: "unlink", Path: name, Err: err}
	}
	return nil
}

// serveLeft carries out an entry of the console's folder, and says whether it was a request, done or refused. What is none
// is removed when it is a file or a link.
func (h *host) serveLeft(ctx context.Context, folder *os.File, name string) (bool, error) {
	about, err := lookIn(folder, name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	}
	plain, link := about.Mode&unix.S_IFMT == unix.S_IFREG, about.Mode&unix.S_IFMT == unix.S_IFLNK
	id, is := strings.CutSuffix(name, ".json")
	if !is || !requestID.MatchString(id) {
		if plain || link {
			err = removeIn(folder, name)
		}
		return false, err
	}
	if !plain {
		if link {
			if err := removeIn(folder, name); err != nil {
				return false, err
			}
		}
		return true, h.refuse(ctx, id, "not a request")
	}
	// Out of the console's reach before anything of it is read.
	kept := filepath.Join(h.at.requests(), name)
	if err := unix.Renameat(int(folder.Fd()), name, unix.AT_FDCWD, kept); err != nil {
		return false, &os.LinkError{Op: "rename", Old: name, New: kept, Err: err}
	}
	asked, err := readRequest(kept)
	if err == nil {
		err = h.serve(ctx, id, asked)
	}
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, context.Canceled):
		return false, err
	case isRefusal(err):
		return true, h.refuse(ctx, id, err.Error())
	}
	// Said, and the next one is served all the same: this one is out of the folder already.
	return true, h.refuse(ctx, id, "watadeploy failed on it ("+kindOf(err)+"): see watadeploy-requests.service's log")
}

func (h *host) refuse(ctx context.Context, id, why string) error {
	h.say("Request " + id + " refused: " + why)
	return h.tell(ctx, news{request: pyjson.Obj("id", id, "state", "refused", "detail", why, "at", utcNow())})
}

const noRequest = refusal("not a request")

// readRequest reads a request once it is out of the console's reach, no larger than one can be.
func readRequest(path string) (*pyjson.Object, error) {
	file, err := plain.Open(path, false)
	switch {
	case errors.Is(err, plain.ErrNot):
		return nil, noRequest
	case err != nil:
		return nil, refusal("unreadable")
	}
	defer file.Close() //nolint:errcheck // read only
	data, err := io.ReadAll(io.LimitReader(file, mostOfRequest+1))
	if err != nil {
		return nil, refusal("unreadable")
	}
	asked, err := objectOf(data)
	if err != nil || asked == nil || len(data) > mostOfRequest {
		return nil, noRequest
	}
	for key := range asked.Keys() {
		switch key {
		case "id", "action", "version", "containers", "force", "asked_by", "asked_at":
		default:
			return nil, noRequest
		}
	}
	return asked, nil
}

// serve carries out what the console asks: an apply of the newest release to containers that wait for it, or a cleanup.
func (h *host) serve(ctx context.Context, id string, asked *pyjson.Object) error {
	if asked.Get("id") != id {
		return refusal("its id is not its file's name")
	}
	if asked.Has("action") {
		switch asked.Get("action") {
		case "apply":
		case "cleanup":
			return h.serveCleanup(ctx, id, asked)
		default:
			return noRequest
		}
	}
	newest, err := h.at.newest()
	if err != nil {
		return err
	}
	if asked.Get("version") != newest {
		return refusef("asked for %s, and the newest release here is %s", pytext.ReprOf(asked.Get("version")), newest)
	}
	if err := h.fresh(asked); err != nil {
		return err
	}
	var containers []string
	for _, name := range asked.List("containers") {
		if name, is := name.(string); is {
			containers = append(containers, name)
		}
	}
	if n := len(asked.List("containers")); n == 0 || n > mostContainers || n != len(containers) {
		return refusal("no container named")
	}
	force, is := asked.Get("force").(bool)
	if !is && asked.Has("force") {
		return noRequest
	}
	_, steps, err := h.plan(ctx, wanted{})
	if err != nil {
		return err
	}
	strangers := slices.DeleteFunc(slices.Clone(containers), func(name string) bool {
		return slices.ContainsFunc(steps, func(step *deploy.Step) bool {
			return step.Container == name && (step.Change == deploy.Changed || step.Change == deploy.Optional)
		})
	})
	if slices.Sort(strangers); len(strangers) > 0 {
		return refusef("not waiting for %s: %s", newest, strings.Join(slices.Compact(strangers), ", "))
	}
	if err := h.tell(ctx, news{request: pyjson.Obj("id", id, "state", "accepted", "at", utcNow())}); err != nil {
		return err
	}
	record, err := h.apply(ctx, wanted{containers, force, true}, errand{by: askedBy(asked), request: id, dump: true})
	if err != nil {
		return err
	}
	return h.tell(ctx, news{request: pyjson.Obj("id", id, "state", "done", "at", utcNow(), "apply", record.Get("id"))})
}

// serveCleanup carries out the cleanup that the console asks. The request chooses nothing of it, whatever it says.
func (h *host) serveCleanup(ctx context.Context, id string, asked *pyjson.Object) error {
	if err := h.fresh(asked); err != nil {
		return err
	}
	for key := range asked.Keys() {
		if key != "id" && key != "action" && key != "asked_by" && key != "asked_at" {
			return noRequest
		}
	}
	if err := h.tell(ctx, news{request: pyjson.Obj("id", id, "action", "cleanup", "state", "accepted", "at", utcNow())}); err != nil {
		return err
	}
	record, err := h.cleanup(ctx, keptReleases, askedBy(asked), id)
	if err != nil {
		return err
	}
	return h.tell(ctx, news{request: pyjson.Obj("id", id, "action", "cleanup", "state", "done", "at", utcNow(), "cleanup", record.Get("id"))})
}

// fresh refuses what was asked too long ago: a request that waited while the server was down is asked again.
func (h *host) fresh(asked *pyjson.Object) error {
	at, is := deploy.Moment(asked.Text("asked_at"))
	if !is || math.Abs(pytime.Timestamp(h.clock.now())-pytime.Timestamp(at)) > requestOld.Seconds() {
		return refusal("asked too long ago: ask again")
	}
	return nil
}

func askedBy(asked *pyjson.Object) string {
	who := "the admin"
	if by := asked.Get("asked_by"); pyjson.Truthy(by) {
		who = pytext.Str(by)
	}
	return "admin (" + pytext.Head(who, 80) + ")"
}

// pruneRequests keeps the last requests alone.
func (h *host) pruneRequests() error {
	folder, err := os.Open(h.at.requests())
	if err != nil {
		return err
	}
	defer folder.Close()                  //nolint:errcheck // read only
	names, err := folder.Readdirnames(-1) // in the folder's own order, which those of one moment keep
	if err != nil {
		return err
	}
	changed := map[string]time.Time{}
	for _, name := range names {
		about, err := os.Lstat(filepath.Join(h.at.requests(), name))
		if err != nil {
			return err
		}
		changed[name] = about.ModTime()
	}
	slices.SortStableFunc(names, func(a, b string) int { return changed[a].Compare(changed[b]) })
	for _, name := range names[:max(0, len(names)-requestsKept)] {
		if err := removeIn(folder, name); err != nil {
			return err
		}
	}
	return nil
}
