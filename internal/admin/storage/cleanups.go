package storage

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// The cleanups the Disk page may ask: the server's own (release folders, untagged images, Docker's build cache), carried
// out by watadeploy; the Pine answers kept; what the former backtester left.
const (
	server      = "server"
	signalCache = "signal_cache"
	former      = "former"
)

// kept is how many of the newest releases watadeploy's prune keeps (src/release/host.py KEEP_RELEASES).
const kept = 3

var (
	versionName = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)\n?$`)
	// keptWhy are why watadeploy keeps a release.
	keptWhy = []string{"newest", "pinned", "created", "rollback"}
)

// Releases is what watadeploy says, and what is asked of it.
type Releases interface {
	Status() *pyjson.Object // empty while it has said nothing
	// Applying is the apply under way by a status, and CleanupWaiting a cleanup asked and not done; nil for none.
	Applying(status *pyjson.Object) *pyjson.Object
	CleanupWaiting(status *pyjson.Object) *pyjson.Object
	// AskCleanup writes a request for watadeploy's cleanup; a refusal is a refuse.NotPossible error.
	AskCleanup(by string) (*pyjson.Object, error)
}

// Backtests is what the backtests hold on the disk.
type Backtests interface {
	Storage() *pyjson.Object
	ClearAnswers() (gone int, freed int64, err error)
	DeleteFormer() (runs int)
	UnderWay() int
}

// Studies says whether a Pine study runs.
type Studies interface{ Busy() bool }

// Cleanups are what the page may ask. A part that is nil is not there.
type Cleanups struct {
	Watch     *Watch
	Releases  Releases
	Backtests Backtests
	Studies   Studies
}

// releasesToGo are the release folders watadeploy's prune would remove: as its status says, or, from a watadeploy that
// does not say it, as far as the console can tell: beyond the newest installed, and none a container runs, is pinned to,
// or the last apply went from.
func releasesToGo(status, bytes *pyjson.Object) []any {
	found := []any{}
	entry := func(version string) {
		found = append(found, pyjson.Obj("version", version, "bytes", bytes.Get(version)))
	}
	versions := func(values []any) (names []string) {
		for _, value := range values {
			if name, is := value.(string); is && versionName.MatchString(name) {
				names = append(names, name)
			}
		}
		return names
	}
	if prunable, is := status.Get("prunable").([]any); is {
		for _, version := range versions(prunable) {
			entry(version)
		}
		return found
	}
	installed := versions(status.List("installed"))
	if len(installed) == 0 {
		for name := range bytes.Keys() {
			if versionName.MatchString(name) {
				installed = append(installed, name)
			}
		}
	}
	slices.SortFunc(installed, func(a, b string) int { return cmp.Or(newer(b, a), strings.Compare(b, a)) })
	installed = slices.Compact(installed)
	named := map[string]bool{}
	for _, version := range installed[:min(kept, len(installed))] {
		named[version] = true
	}
	tag := func(image any) {
		text, _ := image.(string)
		if at := strings.LastIndex(text, ":"); at >= 0 {
			version, _, _ := strings.Cut(text[at+1:], "-")
			named[version] = true
		}
	}
	for _, container := range status.Objects("containers") {
		if version, is := container.Get("version").(string); is {
			named[version] = true
		}
		tag(container.Get("image"))
	}
	for _, step := range status.In("last").Objects("steps") {
		tag(step.Get("before"))
		tag(step.Get("after"))
	}
	for _, version := range installed {
		if !named[version] {
			entry(version)
		}
	}
	return found
}

// newer compares two versions by their numbers, part by part.
func newer(a, b string) int { return slices.Compare(release(a), release(b)) }

// releasesKept are those watadeploy keeps and why, the newest first, as its status says; nil when it does not say.
func releasesKept(status *pyjson.Object) any {
	said, is := status.Get("kept").([]any)
	if !is {
		return nil
	}
	var entries []*pyjson.Object
	for _, value := range said {
		entry, _ := value.(*pyjson.Object)
		version, is := entry.Get("version").(string)
		if !is || !versionName.MatchString(version) {
			continue
		}
		why, containers := []any{}, []any{}
		for _, one := range entry.List("why") {
			if text, is := one.(string); is && slices.Contains(keptWhy, text) {
				why = append(why, text)
			}
		}
		for _, one := range entry.List("containers") {
			if text, is := one.(string); is {
				containers = append(containers, text)
			}
		}
		entries = append(entries, pyjson.Obj("version", version, "why", why, "containers", containers))
	}
	slices.SortStableFunc(entries, func(a, b *pyjson.Object) int { return newer(b.Text("version"), a.Text("version")) })
	found := []any{}
	for _, one := range entries {
		found = append(found, one)
	}
	return found
}

// busy says why the Pine answers may not be removed now, "" when they may.
func (c *Cleanups) busy() string {
	switch {
	case c.Backtests != nil && c.Backtests.UnderWay() > 0:
		return "A backtest is under way: its Pine answers are read as it goes"
	case c.Studies != nil && c.Studies.Busy():
		return "A Pine study is under way: its answers are read as it goes"
	}
	return ""
}

func orNil(object *pyjson.Object) any {
	if object == nil {
		return nil
	}
	return object
}

func said(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// Offers are each cleanup the page may ask, what it would give back, and whether it may be asked now.
func (c *Cleanups) Offers() []any {
	latest := c.Watch.latest()
	found := []any{}
	if c.Releases != nil {
		found = append(found, c.serverOffer(latest))
	}
	if c.Backtests == nil {
		return found
	}
	storage := c.Backtests.Storage()
	cache := storage.In("signal_cache")
	busy := c.busy()
	found = append(found, pyjson.Obj("id", signalCache, "bytes", cache.Get("bytes"), "files", cache.Get("count"),
		"limit", cache.Get("limit"), "available", busy == "" && pyjson.Truthy(cache.Get("count")), "why_not", said(busy)))
	if left := storage.In("former"); pyjson.Truthy(left.Get("bytes")) {
		found = append(found, pyjson.Obj("id", former, "bytes", left.Get("bytes"), "runs", left.Get("count"),
			"available", true, "why_not", nil))
	}
	return found
}

func (c *Cleanups) serverOffer(latest *pyjson.Object) *pyjson.Object {
	status := c.Releases.Status()
	buildCache := latest.In("docker").In("reclaimable").Get("build_cache")
	releases, releasesHeld, waiting := []any{}, any(nil), (*pyjson.Object)(nil)
	if status.Len() > 0 {
		releases = releasesToGo(status, latest.In("releases"))
		releasesHeld = releasesKept(status)
		waiting = c.Releases.CleanupWaiting(status)
	}
	folders := int64(0)
	for _, one := range releases {
		release, _ := one.(*pyjson.Object)
		n, _ := pyjson.Real(release.Get("bytes"))
		folders += int64(n)
	}
	var bytes any
	if buildCache != nil || len(releases) > 0 {
		cache, _ := pyjson.Real(buildCache)
		bytes = int64(cache) + folders
	}
	whyNot := ""
	switch {
	case !pyjson.Truthy(status.Get("newest")):
		whyNot = "watadeploy has said nothing yet on this server"
	case c.Releases.Applying(status).Len() > 0:
		whyNot = "An apply is under way"
	}
	return pyjson.Obj(
		"id", server, "bytes", bytes, "up_to", true, "releases", releases, "kept", releasesHeld, "build_cache", buildCache,
		"available", whyNot == "" && c.Releases.CleanupWaiting(status) == nil, "why_not", said(whyNot),
		"waiting", orNil(waiting), "last", status.Get("cleanup"),
	)
}

// Run does a cleanup, or asks the server for its own, and says what was done (or asked).
func (c *Cleanups) Run(action, by string) (*pyjson.Object, error) {
	switch action {
	case server:
		if c.Releases == nil {
			return nil, refuse.NotPossiblef("watadeploy has said nothing yet on this server")
		}
		asked, err := c.Releases.AskCleanup(by)
		if err != nil {
			return nil, err
		}
		return pyjson.Obj("action", server, "asked", asked), nil
	case signalCache, former:
	default:
		return nil, refuse.Invalidf("No cleanup named %s", action)
	}
	if c.Backtests == nil {
		return nil, refuse.NotPossiblef("Backtests are switched off on this admin (admin.backtests_enabled)")
	}
	if action == signalCache {
		if busy := c.busy(); busy != "" {
			return nil, refuse.NotPossiblef("%s: empty the cache once it ends", busy)
		}
		gone, freed, err := c.Backtests.ClearAnswers()
		if err != nil {
			return nil, err
		}
		return pyjson.Obj("action", signalCache, "removed", gone, "bytes", freed), nil
	}
	before := c.Backtests.Storage().In("former").Get("bytes")
	return pyjson.Obj("action", former, "removed", c.Backtests.DeleteFormer(), "bytes", before), nil
}
