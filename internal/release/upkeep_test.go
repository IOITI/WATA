package release

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
)

func said(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true})) }

func TestTheFirstPinsAreTheImagesThatRunSoThatNothingIsMadeAgain(t *testing.T) {
	m := aServer(t)
	m.must(os.Remove(m.at.pins()))
	delete(m.images, onOld)
	m.images["wata-base:latest"] = idOf("a")
	m.containers["trader1"].id, m.images["one"] = idOf("7"), idOf("7") // another image of the same release
	m.inside[idOf("7")] = m.inside[idOf("b")]
	delete(m.containers, "price_recorder1")
	if said := m.refused("bootstrap"); said != "" {
		t.Error("refused:", said)
	}
	pinned := m.pins()
	for name, want := range map[string]string{
		console: onOld, "trader1": onNew + "-" + strings.Repeat("7", 12), "price_recorder1": onNew, "web_server1": onNew,
		backups: backupsOurs + ":before-" + strings.Repeat("c", 12),
	} {
		if got := pinned.image(name); got != want {
			t.Errorf("%s is pinned to %s, for %s", name, got, want)
		}
	}
	if pinned.Text(toolsVariable) != onNew || m.images[onOld] != idOf("a") || m.images[onNew] != idOf("b") || len(m.remade()) > 0 {
		t.Error("the tools are on", pinned.Text(toolsVariable), "and made again:", m.remade())
	}
	// Made twice, nothing changes.
	first, _ := os.ReadFile(m.at.pins())
	m.refused("bootstrap")
	if second, _ := os.ReadFile(m.at.pins()); string(first) != string(second) {
		t.Errorf("made twice, they are:\n%s", second)
	}
}

func TestTheFirstDeployMovesTheBackupsWhoseImageNamesNoRelease(t *testing.T) {
	m := aServer(t)
	m.must(m.pin(backups, backupsOurs+":before-"+strings.Repeat("a", 12)))
	if step := m.plan()[backups]; step.Change != deploy.Changed || step.Reasons.Unknown == "" {
		t.Error("they are", step.Change, step.Reasons)
	}
}

func TestPruneKeepsTheNewestAndWhateverIsStillNamed(t *testing.T) {
	m := aServer(t)
	m.folder("0.52.1")
	m.folder("0.9.10")
	m.images[ours+":0.52.1"], m.images[backupsOurs+":0.52.1"] = idOf("1"), idOf("2")
	m.must(os.WriteFile(filepath.Join(m.at.packages, "wata_app_v0.60.0.zip"), nil, 0o600))
	m.must(os.WriteFile(filepath.Join(m.at.packages, "another.zip"), nil, 0o600))
	m.must(os.Mkdir(filepath.Join(m.at.packages, "wata_app_v0.61.0.zip"), 0o755)) // no package
	// 0.61.0 and 0.59.1 are the newest two, and every container is pinned to the second.
	removed, err := m.prune(t.Context(), 2)
	if err != nil || !slices.Equal(removed, []string{older, "0.52.1", "0.9.10"}) {
		t.Error("removed:", removed, err)
	}
	for _, version := range removed {
		if _, err := os.Lstat(m.path(version)); err == nil {
			t.Error("the folder of", version, "is still there")
		}
	}
	if _, err := os.Lstat(m.path(oldRelease)); err != nil || m.images[ours+":0.52.1"] != "" || m.images[backupsOurs+":0.52.1"] != "" || m.images[onOld] == "" {
		t.Error("the images are", m.images, err)
	}
	if left, _ := os.ReadDir(m.at.packages); len(left) != 2 || left[0].Name() != "another.zip" {
		t.Error("the packages are", left)
	}
	if m.asked("image rm " + ours + ":" + older) {
		t.Error("an image that is not there is removed")
	}
}

// A release whose folder was made a link is not removed through it.
func TestPruneNeverGoesThroughALink(t *testing.T) {
	m := aServer(t)
	elsewhere := t.TempDir()
	m.must(os.Rename(m.path(older), filepath.Join(elsewhere, "deployed")))
	m.must(os.Symlink(filepath.Join(elsewhere, "deployed"), m.path(older)))
	if removed, err := m.prune(t.Context(), 1); err != nil || !slices.Equal(removed, []string{older}) {
		t.Error("removed:", removed, err)
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "deployed", "deploy", "docker-compose.yml")); err != nil {
		t.Error("what the link led to is gone:", err)
	}
}

func TestAReleaseIsKeptForARollbackOnlyWhileItsImageIsThereAndEachKeptOneSaysWhy(t *testing.T) {
	m := aServer(t)
	m.folder("0.52.1")
	m.images[ours+":"+older] = idOf("5")
	// The last apply moved the trader from 0.58.0, whose image is there, and the engine from 0.52.1, whose image something
	// else removed (the server's own nightly prune did so to five of them, 2026-11-19).
	m.must(m.remember(pyjson.Obj("kind", "apply", "version", newRelease, "steps", []any{
		pyjson.Obj("container", "trader1", "before", ours+":"+older, "after", onNew), pyjson.Obj("container", engine, "before", ours+":0.52.1", "after", onNew),
	})))
	installed, err := m.at.installed()
	m.must(err)
	found, err := m.keptBy(t.Context(), installed, 1)
	m.must(err)
	for version, want := range map[string]string{
		newRelease: "newest pinned rollback, tools trader1 ta_engine1", older: "rollback, trader1", "0.52.1": "",
		oldRelease: "pinned created, admin1 pg_backup1 price_recorder1 ta_engine1 trader1 postgres1",
	} {
		got := ""
		if one := found[version]; one != nil {
			got = strings.Join(one.why, " ") + ", " + strings.Join(one.containers, " ")
		}
		if got != want {
			t.Errorf("%s is kept for %q, for %q", version, got, want)
		}
	}
	if removed, err := m.prune(t.Context(), 1); err != nil || !slices.Equal(removed, []string{"0.52.1"}) {
		t.Error("removed:", removed, err)
	}
	// Five changes of language, which the releases before 1.2.0 made, do not take the place of the applies that a rollback may
	// need, and five applies do.
	for range 5 {
		m.must(m.remember(pyjson.Obj("kind", "runtime", "steps", []any{})))
	}
	if found, err := m.keptBy(t.Context(), installed, 0); err != nil || found[older] == nil {
		t.Error("after five changes of language it is not kept:", err)
	}
	for range 5 {
		m.must(m.remember(pyjson.Obj("kind", "rollback", "steps", []any{})))
	}
	if found, err := m.keptBy(t.Context(), installed, 0); err != nil || found[older] != nil || found[newRelease].why[0] != "pinned" {
		t.Error("after five more it is still kept:", err)
	}
	if found, err := m.keptBy(t.Context(), installed, -2); err != nil || found[older] == nil == slices.Contains(installed[:2], older) {
		t.Error("counted from the oldest:", found[older], err)
	}
}

func TestTheLastReleaseWithPythonStaysHoweverManyComeAfterIt(t *testing.T) {
	m := aServer(t)
	for _, one := range []struct {
		version, letter string
		python          bool
	}{{"0.52.0", "5", true}, {"0.52.1", "6", true}, {"0.52.2", "7", false}} {
		m.folder(one.version)
		m.images[ours+":"+one.version] = idOf(one.letter)
		m.inside[idOf(one.letter)] = &content{version: one.version, python: one.python}
	}
	if removed, err := m.prune(t.Context(), 1); err != nil || slices.Contains(removed, "0.52.1") || !slices.Contains(removed, "0.52.0") ||
		!slices.Contains(removed, "0.52.2") {
		t.Error("removed:", removed, err)
	}
	status := &pyjson.Object{}
	m.must(m.releases(t.Context(), status))
	for _, one := range status.Objects("kept") {
		if one.Text("version") == "0.52.1" && slices.Contains(one.List("why"), any("python")) {
			return
		}
	}
	t.Error("the status does not say why it stays:", string(pyjson.MustMarshal(status, pyjson.Style{})))
}

func TestACleanupSaysWhatItGaveBackAndWhichReleasesAreLeft(t *testing.T) {
	m := aServer(t)
	m.folder("0.52.1")
	m.pruned["image"] = "Deleted Images:\nuntagged: x\n\nTotal reclaimed space: 4.857kB\n"
	record, err := m.cleanup(t.Context(), keptReleases, "operator", "")
	m.must(err)
	if got := said(record.Get("removed")) + said(record.Get("images_bytes")) + " " + said(record.Get("build_cache_bytes")); got != `["0.52.1"]4857 902600000` {
		t.Error("it is written down as", got)
	}
	status := m.readStatus()
	if status.In("cleanup").Get("id") != record.Get("id") || status.In("cleanup").Text("by") != "operator" {
		t.Error("the status has", said(status.In("cleanup")))
	}
	if got := said(status.Get("installed")) + said(status.Get("prunable")); got != fmt.Sprintf(`["%s", "%s", "%s"][]`, newRelease, oldRelease, older) {
		t.Error("what is left is said", got)
	}
	var why []string
	for _, one := range status.Objects("kept") {
		why = append(why, one.Text("version")+" "+strings.Join(textsOf(one.List("why")), " "))
	}
	if want := []string{newRelease + " newest pinned", oldRelease + " newest pinned created", older + " newest"}; !slices.Equal(why, want) {
		t.Error("kept:", why)
	}
	// The untagged images and the cache unused for a day, and never every one that nothing runs.
	for _, c := range m.calls {
		if slices.Contains(c.words, "prune") && (slices.Contains(c.words, "--all") || slices.Contains(c.words, "-a")) {
			t.Error("Docker is asked", c.words)
		}
	}
	// Docker not answering, the folders alone are said.
	m.meanwhile = func(string) (*answer, error) {
		return &answer{code: 1, wrong: "Cannot connect to the Docker daemon"}, nil
	}
	left := &pyjson.Object{}
	if err := m.releases(t.Context(), left); err != nil || said(left) != fmt.Sprintf(`{"installed": ["%s", "%s", "%s"], "kept": null, "prunable": null}`, newRelease, oldRelease, older) {
		t.Error("without Docker:", said(left), err)
	}
}

func textsOf(values []any) (texts []string) {
	for _, value := range values {
		texts = append(texts, fmt.Sprint(value))
	}
	return texts
}

func TestACleanupWaitsForNoApplyAndOnePartThatFailsLeavesTheOthersDone(t *testing.T) {
	m := aServer(t)
	free, err := hold(m.at.lock(), false)
	m.must(err)
	if _, err := m.cleanup(t.Context(), keptReleases, "operator", ""); !isRefusal(err) {
		t.Error("beside an apply:", err)
	}
	if m.asked("prune") || m.readStatus().In("cleanup").Text("error") != "Another apply is under way: one at a time" {
		t.Error("beside an apply it says", said(m.readStatus().In("cleanup")))
	}
	free()
	m.meanwhile = func(words string) (*answer, error) {
		if strings.HasPrefix(words, "image prune") {
			return &answer{code: 1, wrong: "permission denied\n"}, nil
		}
		return nil, nil
	}
	code, printed := m.types("prune")
	if want := "Removed: no release\nGiven back, build cache: 902.6 MB\nNot done: docker image prune --force failed: permission denied\n"; code != done || printed != want {
		t.Errorf("it ends with %d, and says:\n%s", code, printed)
	}
	if record := m.readStatus().In("cleanup"); record.Get("images_bytes") != nil || said(record.Get("errors")) != `["docker image prune --force failed: permission denied"]` {
		t.Error("it is written down as", said(record))
	}
	m.folder("0.52.1")
	m.meanwhile = nil
	if code, printed := m.types("prune", "--keep", "1"); code != done || printed != "Removed: 0.58.0, 0.52.1\nGiven back, untagged images: 0.0 MB\nGiven back, build cache: 902.6 MB\n" {
		t.Errorf("it ends with %d, and says:\n%s", code, printed)
	}
}

func TestConfigJSONIsCheckedByEveryImageInUse(t *testing.T) {
	m := aServer(t)
	m.apply(console)
	m.installs(nextOne)
	m.refuses[onOld] = "REFUSED ValueError: Missing required configuration sections: x"
	code, printed := m.types("check-config")
	want := onOld + " (price_recorder1, ta_engine1, trader1) REFUSES it: ValueError: Missing required configuration sections: x\n" +
		onNew + " (admin1) accepts it\n" + ours + ":" + nextOne + " (the newest release) accepts it\n"
	if code != refused || printed != want {
		t.Errorf("it ends with %d, and says:\n%s", code, printed)
	}
	var uses []string
	for _, one := range m.readStatus().In("config").Objects("images") {
		uses = append(uses, fmt.Sprint(one.Text("image"), one.Text("version"), one.Get("accepted"), len(one.List("containers"))))
	}
	if !slices.Equal(uses, []string{fmt.Sprint(onOld, oldRelease, false, 3), fmt.Sprint(onNew, newRelease, true, 1), fmt.Sprint(ours+":"+nextOne, nextOne, true, 0)}) {
		t.Error("the status has", uses)
	}
	delete(m.refuses, onOld)
	if code, _ := m.types("check-config"); code != done {
		t.Error("when each accepts it, it ends with", code)
	}
}

func TestAnImageIsCheckedBeforeItIsTheNewest(t *testing.T) {
	m := aServer(t)
	if code, printed := m.types("check-image", newRelease); code != done || printed != "ACCEPTED\n" {
		t.Errorf("it ends with %d, and says %q", code, printed)
	}
	m.refuses[onNew] = "FAILED  the system's certificates: none"
	if code, printed := m.types("check-image", newRelease); code != refused || !strings.Contains(printed, "FAILED  the system's certificates: none\n") {
		t.Errorf("it ends with %d, and says %q", code, printed)
	}
	if said := m.refused("check-image", "latest"); said != "Not a release: 'latest'" {
		t.Errorf("of what is no release: %q", said)
	}
}

// Its operator chose Python for it: it never comes back in Go without a word.
func TestAReleaseWithoutPythonIsRefusedWhileAContainerRunsIt(t *testing.T) {
	m := aServer(t)
	for _, env := range [][]string{{"PATH=/usr/bin", "WATA_RUNTIME=python"}, {"WATA_RUNTIME=both"}, {}} {
		m.containers["trader1"].env, m.calls = env, nil
		want := "trader1 still runs Python, which 0.61.0 does not hold: have it run Go first, with the release that is there now (watadeploy runtime trader1 go)"
		if said := m.refused("check-image", newRelease); said != want || m.asked("check-image") {
			t.Errorf("with %q: %q", env, said)
		}
	}
	delete(m.containers, "trader1")
	if said := m.refused("check-image", newRelease); said != "" {
		t.Errorf("without that container: %q", said)
	}
}

func TestWhatACommandAnswersOfItsSizeIsRead(t *testing.T) {
	for _, c := range []struct {
		printed string
		want    int64 // -1 for nothing said
	}{
		{"Deleted Images:\nuntagged: x\n\nTotal reclaimed space: 902.6MB\n", 902_600_000},
		// docker builder prune is buildx's once that is installed (Docker 29 on the server): a table, then its total.
		{"ID\t\tRECLAIMABLE\tSIZE\t\tLAST ACCESSED\noppb\t\ttrue\t\t933.2MB\t\t2 days ago\nTotal:\t1.527GB\n", 1_527_000_000},
		{"Total:\t0B\n", 0}, {"Total reclaimed space: 1.5GiB", 3 << 29}, {"Total: 2kB", 2000}, {"Total: 3 TB", 3_000_000_000_000}, {"Total: 1KiB", 1024},
		// Nothing said is not nothing given back.
		{"", -1}, {"ID RECLAIMABLE SIZE LAST ACCESSED\n", -1}, {"a Total: 5MB\n", -1},
	} {
		got := int64(-1)
		if bytes := reclaimed(c.printed); bytes != nil {
			got = *bytes
		}
		if got != c.want {
			t.Errorf("%q gives back %d, for %d", c.printed, got, c.want)
		}
	}
}
