package release

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// use is an image, and the containers that run it.
type use struct {
	image      string
	containers []string
	accepted   bool
	detail     string
}

// checkConfig says whether every image in use, and the newest, still starts on config.json as it is.
func (h *host) checkConfig(ctx context.Context) ([]use, error) {
	newest, err := h.at.newest()
	if err != nil {
		return nil, err
	}
	containers, err := h.docker.containers(ctx)
	if err != nil {
		return nil, err
	}
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return nil, err
	}
	var uses []use
	add := func(image string, containers ...string) {
		at := slices.IndexFunc(uses, func(u use) bool { return u.image == image })
		if at < 0 {
			at, uses = len(uses), append(uses, use{image: image, containers: []string{}})
		}
		uses[at].containers = append(uses[at].containers, containers...)
	}
	for name := range containers.Keys() {
		if image := containers.In(name).In("Config").Text("Image"); image != "" && slices.Contains(watas(), name) {
			add(cmp.Or(pinned.image(name), image), name)
		}
	}
	add(ours + ":" + newest)
	slices.SortFunc(uses, func(a, b use) int { return cmp.Compare(a.image, b.image) })
	images := make([]*pyjson.Object, len(uses))
	for i := range uses {
		u := &uses[i]
		if u.accepted, u.detail, err = h.docker.accepts(ctx, u.image); err != nil {
			return nil, err
		}
		slices.Sort(u.containers)
		images[i] = pyjson.Obj("image", u.image, "version", pyjson.TextOrNull(versionOf(u.image)),
			"containers", u.containers, "accepted", u.accepted, "detail", u.detail)
	}
	return uses, h.tell(ctx, news{config: pyjson.Obj("at", utcNow(), "images", images)})
}

// checkImage has a release's image check itself, says what it said, and whether it would run here. This comes first of all that
// an install does: a container that still runs Python, by the choice that the releases before 1.2.0 gave, would come back in Go
// without a word.
func (h *host) checkImage(ctx context.Context, version string) (bool, error) {
	if !isRelease(version) {
		return false, refusef("Not a release: %s", pytext.Repr(version))
	}
	containers, err := h.docker.containers(ctx)
	if err != nil {
		return false, err
	}
	for _, name := range watas() {
		if made := containers.In(name); made != nil && !slices.Contains(made.In("Config").List("Env"), any("WATA_RUNTIME=go")) {
			return false, refusef("%s still runs Python, which %s does not hold: have it run Go first, with the release that is there now (watadeploy runtime %s go)",
				name, version, name)
		}
	}
	a, err := h.docker.check(ctx, version)
	if err != nil {
		return false, err
	}
	for _, line := range pytext.SplitLines(a.out + a.wrong) {
		h.say(line)
	}
	return a.code == 0, nil
}

// bootstrap makes the pins of a server that has none: each container that runs is pinned to the image it runs, tagged with
// the release it is, so that going over to pins recreates nothing. The tools, and what does not run yet, are on the newest.
func (h *host) bootstrap(ctx context.Context) (pins, error) {
	newest, err := h.at.newest()
	if err != nil {
		return pins{}, err
	}
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return pins{}, err
	}
	containers, err := h.docker.containers(ctx)
	if err != nil {
		return pins{}, err
	}
	for _, name := range append(watas(), backups) {
		if pinned.Has(imageVariable(name)) {
			continue
		}
		image := imageFor(name, newest)
		if made := containers.In(name); made != nil {
			if image, err = h.named(ctx, name, made.Text("Image")); err != nil {
				return pins{}, err
			}
		}
		pinned.Set(imageVariable(name), image)
	}
	pinned.Set(toolsVariable, ours+":"+newest)
	return pinned, pinned.write(h.at.pins())
}

// named gives a name to the image that a container runs, by the release it is, and never one that another image has.
func (h *host) named(ctx context.Context, container, id string) (string, error) {
	short := pytext.Head(strings.ReplaceAll(id, "sha256:", ""), 12)
	name := backupsOurs + ":before-" + short
	if container != backups {
		manifest, err := h.manifest(ctx, id)
		if err != nil {
			return "", err
		}
		name = ours + ":" + cmp.Or(manifest.Text("version"), "unknown")
		image, err := h.docker.image(ctx, name)
		if err != nil {
			return "", err
		}
		if image != nil && image.Text("Id") != id {
			name += "-" + short
		}
	}
	image, err := h.docker.image(ctx, name)
	if err != nil {
		return "", err
	}
	if image.Text("Id") != id {
		err = h.docker.tag(ctx, id, name)
	}
	return name, err
}

// keptReleases is how many of the newest releases are kept, beside every one that something still names.
const keptReleases = 3

// kept is why a release is kept, and by which containers, as the Disk page says it.
type kept struct{ why, containers []string }

// keptBy are the releases that a prune keeps: the newest; one that a container is pinned to; one whose compose files made a
// container (Traefik, PostgreSQL and RabbitMQ keep the release they were last made from); one that the last five applies moved a
// container from or to, as long as that image is there (a rollback makes a container again on it with the newest release's
// files: the folder of a release whose image is gone serves nothing); and the last whose image holds Python.
func (h *host) keptBy(ctx context.Context, installed []string, newest int) (map[string]*kept, error) {
	found := map[string]*kept{}
	keep := func(version, why, container string) {
		release := found[version]
		if release == nil {
			release = &kept{containers: []string{}}
			found[version] = release
		}
		if !slices.Contains(release.why, why) {
			release.why = append(release.why, why)
		}
		if container != "" && !slices.Contains(release.containers, container) {
			release.containers = append(release.containers, container)
		}
	}
	if newest < 0 { // counted from the oldest
		newest += len(installed)
	}
	for _, version := range installed[:min(max(newest, 0), len(installed))] {
		keep(version, "newest", "")
	}
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return nil, err
	}
	names := map[string]string{toolsVariable: "tools"}
	for _, name := range append(watas(), backups) {
		names[imageVariable(name)] = name
	}
	for variable := range pinned.Keys() {
		if version := versionOf(pinned.Text(variable)); version != "" {
			keep(version, "pinned", names[variable])
		}
	}
	containers, err := h.docker.containers(ctx)
	if err != nil {
		return nil, err
	}
	files := regexp.MustCompile(`^` + regexp.QuoteMeta(h.at.base) + `/(\d+\.\d+\.\d+)/deploy/`)
	for service := range containers.Keys() {
		made := containers.In(service)
		name := strings.TrimLeft(cmp.Or(made.Text("Name"), service), "/")
		for path := range strings.SplitSeq(labels(made).Text("com.docker.compose.project.config_files"), ",") {
			if of := files.FindStringSubmatch(path); of != nil {
				keep(of[1], "created", name)
			}
		}
	}
	// A change of language is undone by its own command, never by a rollback: it takes no apply's place among the five.
	applies, err := h.past(200)
	if err != nil {
		return nil, err
	}
	applies = slices.DeleteFunc(applies, func(record *pyjson.Object) bool { return record.Get("kind") == "runtime" })
	there := map[string]bool{}
	for _, record := range applies[max(0, len(applies)-5):] {
		for _, step := range record.Objects("steps") {
			for _, name := range []string{step.Text("before"), step.Text("after")} {
				version := versionOf(name)
				if version == "" {
					continue
				}
				if _, looked := there[name]; !looked {
					image, err := h.docker.image(ctx, name)
					if err != nil {
						return nil, err
					}
					there[name] = image != nil
				}
				if there[name] {
					keep(version, "rollback", step.Text("container"))
				}
			}
		}
	}
	// It is WATA as it was before the port, and goes at the operator's word: a release without these lines.
	for _, version := range installed {
		image, err := h.docker.image(ctx, ours+":"+version)
		if err != nil {
			return nil, err
		}
		if inPython(image) {
			keep(version, "python", "")
			break
		}
	}
	return found, nil
}

// releases says in the status which release folders there are, those that a prune keeps and why, and those that it would
// remove, which the Disk page offers as they are. Docker not answering, it says the folders alone.
func (h *host) releases(ctx context.Context, status *pyjson.Object) error {
	installed, err := h.at.installed()
	if err != nil {
		return err
	}
	status.Set("installed", installed)
	found, err := h.keptBy(ctx, installed, keptReleases)
	if isRefusal(err) {
		status.Set("kept", nil).Set("prunable", nil)
		return nil
	}
	if err != nil {
		return err
	}
	stay, go_ := []*pyjson.Object{}, []string{}
	for _, version := range installed {
		if release := found[version]; release != nil {
			stay = append(stay, pyjson.Obj("version", version, "why", release.why, "containers", release.containers))
		} else {
			go_ = append(go_, version)
		}
	}
	status.Set("kept", stay).Set("prunable", go_)
	return nil
}

var leftPackage = regexp.MustCompile(`^wata_app_v\d+\.\d+\.\d+\.zip$`)

// prune removes the folders and the images of older releases, and gives those it removed.
func (h *host) prune(ctx context.Context, newest int) ([]string, error) {
	installed, err := h.at.installed()
	if err != nil {
		return nil, err
	}
	keep, err := h.keptBy(ctx, installed, newest)
	if err != nil {
		return nil, err
	}
	removed := []string{}
	for _, version := range installed {
		if keep[version] != nil {
			continue
		}
		for _, name := range []string{ours + ":" + version, backupsOurs + ":" + version} {
			image, err := h.docker.image(ctx, name)
			if err == nil && image != nil {
				err = h.docker.removeImage(ctx, name)
			}
			if err != nil {
				return nil, err
			}
		}
		folder := filepath.Join(h.at.base, version)
		if about, err := os.Lstat(folder); err == nil && about.IsDir() { // never through a link
			_ = os.RemoveAll(folder) // what cannot be removed is tried again next time
		}
		removed = append(removed, version)
	}
	h.removePackages()
	return removed, nil
}

// removePackages removes the packages that installs left, but for what cannot be.
func (h *host) removePackages() {
	folder, err := os.Open(h.at.packages)
	if err != nil {
		return
	}
	defer folder.Close() //nolint:errcheck // read only
	names, _ := folder.Readdirnames(-1)
	for _, name := range names {
		if leftPackage.MatchString(name) {
			_ = removeIn(folder, name)
		}
	}
}

// cleanup takes away what older releases and Docker's builds left: the releases that a prune removes, the images that no tag
// names any more, and the build cache that no image holds. Never while an apply runs; never the image of a container, a pinned
// one, nor a volume.
func (h *host) cleanup(ctx context.Context, newest int, by, request string) (*pyjson.Object, error) {
	record := pyjson.Obj("id", newID(), "by", by, "request", pyjson.TextOrNull(request), "started_at", utcNow(),
		"removed", []string{}, "images_bytes", nil, "build_cache_bytes", nil)
	ended := h.clean(ctx, record, newest)
	if ended != nil {
		if !isRefusal(ended) {
			return nil, ended
		}
		record.Set("error", ended.Error())
	}
	record.Set("finished_at", utcNow())
	if err := h.tell(ctx, news{cleanup: record}); err != nil {
		return nil, err
	}
	return record, ended
}

func (h *host) clean(ctx context.Context, record *pyjson.Object, newest int) error {
	end, err := h.begin(ctx)
	if err != nil {
		return err
	}
	defer end()
	removed, err := h.prune(ctx, newest)
	if err != nil {
		return err
	}
	record.Set("removed", removed)
	// Each said apart: one that fails leaves the other done.
	var wrong []string
	for _, part := range []struct {
		key   string
		prune func(context.Context) (*int64, error)
	}{{"images_bytes", h.docker.untagged}, {"build_cache_bytes", h.docker.buildCache}} {
		bytes, err := part.prune(ctx)
		var refused refusal
		switch {
		case errors.As(err, &refused):
			wrong = append(wrong, refused.Error())
			record.Set("errors", wrong)
		case err != nil:
			return err
		default:
			record.Set(part.key, pyjson.OrNull(bytes))
		}
	}
	return nil
}
