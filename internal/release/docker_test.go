package release

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// shell runs a script in place of Docker's own command.
func shell(t *testing.T, ctx context.Context, script string, c command) (answer, error) { //nolint:revive // as testing's own helpers
	t.Helper()
	c.words, c.within = append([]string{"-c", script, "docker"}, c.words...), max(c.within, 10*time.Second)
	return run(ctx, "/bin/sh", c)
}

func TestACommandIsRunWhereAndWithWhatItIsGiven(t *testing.T) {
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATA_IMAGE_X", "kept")
	a, err := shell(t, t.Context(), `printf '%s|%s|%s\r\n' "$PWD" "$WATA_IMAGE_X" "$*"; echo wrong >&2; exit 3`, command{words: []string{"a", "b c"}, folder: folder})
	if want := (answer{3, folder + "|kept|a b c\n", "wrong\n"}); err != nil || a != want {
		t.Errorf("%+v, %v", a, err)
	}
	if a, err := shell(t, t.Context(), "kill -9 $$", command{}); err != nil || a.code != -9 {
		t.Errorf("killed: %+v, %v", a, err)
	}
	if _, err := shell(t, t.Context(), `printf '\377'`, command{}); err == nil {
		t.Error("what is no text is taken for one")
	}
	if _, err := run(t.Context(), "/nonexistent/docker", command{within: time.Second}); !errors.Is(err, fs.ErrNotExist) {
		t.Error("a program that is not there:", err)
	}
	if _, err := run(t.Context(), "no-such-docker", command{within: time.Second}); !errors.Is(err, fs.ErrNotExist) || !isOSError(err) {
		t.Error("one that is not on the PATH:", err)
	}
}

func TestACommandThatDoesNotEndIsGivenUp(t *testing.T) {
	began := time.Now()
	_, err := run(t.Context(), "/bin/sh", command{words: []string{"-c", "sleep 30"}, within: 50 * time.Millisecond})
	if !isRefusal(err) || err.Error() != "docker -c gave no answer within 0 s" || time.Since(began) > 10*time.Second {
		t.Error("after", time.Since(began), "it says", err)
	}
	// Stopped by hand, it is not said to have given no answer.
	ctx, cancel := context.WithTimeoutCause(t.Context(), 50*time.Millisecond, nil)
	defer cancel()
	if _, err := run(ctx, "/bin/sh", command{words: []string{"-c", "sleep 30"}, within: time.Minute}); isRefusal(err) || err == nil {
		t.Error("stopped by hand it says", err)
	}
}

func TestACommandThatFailsIsSaidByItsLastLine(t *testing.T) {
	for _, c := range []struct {
		words []string
		a     answer
		want  string
	}{
		{[]string{"compose", "up", "-d", "x"}, answer{1, "", "first\nError: no space left\n\n"}, "docker compose up -d failed: Error: no space left"},
		{[]string{"tag", "x"}, answer{17, "", ""}, "docker tag x failed: 17"},
		{[]string{"ps"}, answer{1, "said on its output\n", ""}, "docker ps failed: said on its output"},
		{[]string{"ps"}, answer{1, "x", " \n"}, "docker ps failed: 1"},
		{[]string{"ps"}, answer{0, "", "a warning"}, ""},
	} {
		d := &docker{run: func(_ context.Context, asked command) (answer, error) {
			if asked.within != usualWait {
				t.Error(asked.words, "may take", asked.within)
			}
			return c.a, nil
		}}
		if _, err := d.do(t.Context(), command{words: c.words}); (err == nil) != (c.want == "") || err != nil && err.Error() != c.want {
			t.Errorf("%v: %v, for %q", c.a, err, c.want)
		}
	}
}

// The command lines that the server runs, as they are typed.
func TestDockersCommandLinesAreTheOnesMeant(t *testing.T) {
	var asked command
	m := aServer(t)
	m.docker.run = func(_ context.Context, c command) (answer, error) {
		asked = c
		return answer{out: "3\n"}, nil
	}
	ctx, config := t.Context(), m.at.config()+":/app/etc/config.json:ro"
	for _, c := range []struct {
		what   string
		ask    func() error
		words  []string
		within time.Duration
	}{
		{"compose", func() error {
			_, err := m.docker.compose(ctx, newRelease, []string{"/a", "/b"}, command{words: []string{"config"}, within: time.Minute})
			return err
		}, []string{"compose", "-f", "/a", "-f", "/b", "--env-file", m.path(".env"), "--env-file", m.path("release/images.env"), "config"}, time.Minute},
		{"compose, which may take long", func() error {
			_, err := m.docker.compose(ctx, newRelease, nil, command{words: []string{"down"}})
			return err
		}, []string{"compose", "--env-file", m.path(".env"), "--env-file", m.path("release/images.env"), "down"}, 5 * time.Minute},
		{"the containers", func() error {
			_, err := m.docker.do(ctx, command{words: []string{"ps"}})
			return err
		}, []string{"ps"}, 2 * time.Minute},
		{"the database", func() error {
			text, known, err := m.docker.psql(ctx, "SELECT 1")
			if text != "3" || !known {
				t.Errorf("the database answers %q", text)
			}
			return err
		}, []string{"exec", "postgres", "psql", "-X", "-q", "-U", "wata", "-d", "wata", "-tA", "-v", "ON_ERROR_STOP=1", "-c", "SELECT 1"}, 30 * time.Second},
		{"the queues", func() error {
			_, err := m.docker.consumes(ctx, "x")
			return err
		}, []string{"exec", "rabbitmq", "rabbitmqctl", "-q", "list_queues", "name", "consumers"}, 30 * time.Second},
		// Docker 29 refuses it without the PID column.
		{"what a container runs", func() error {
			_, _, err := m.docker.processes(ctx, console)
			return err
		}, []string{"top", console, "-eo", "pid,args"}, 30 * time.Second},
		{"whether an image takes the configuration", func() error {
			_, _, err := m.docker.accepts(ctx, onNew)
			return err
		}, []string{"run", "--rm", "--network", "none", "-v", config, "--entrypoint", "/app/bin/watactl", onNew, "check-config", "/app/etc/config.json"}, 2 * time.Minute},
		{"whether a release would run", func() error {
			_, err := m.docker.check(ctx, newRelease)
			return err
		}, []string{"run", "--rm", "--network", "none", "-v", config, "--entrypoint", "/app/bin/watactl", onNew, "check-image"}, 15 * time.Minute},
		{"a name for an image", func() error { return m.docker.tag(ctx, "a", "b") }, []string{"tag", "a", "b"}, 2 * time.Minute},
		{"an image that goes", func() error { return m.docker.removeImage(ctx, "a") }, []string{"image", "rm", "a"}, 2 * time.Minute},
		{"the untagged images", func() error {
			_, err := m.docker.untagged(ctx)
			return err
		}, []string{"image", "prune", "--force"}, 10 * time.Minute},
		{"the build cache", func() error {
			_, err := m.docker.buildCache(ctx)
			return err
		}, []string{"builder", "prune", "--force", "--filter", "until=24h"}, 10 * time.Minute},
	} {
		if err := c.ask(); err != nil || !slices.Equal(asked.words, c.words) || asked.within != c.within {
			t.Errorf("%s: %q within %s, for %q within %s (%v)", c.what, asked.words, asked.within, c.words, c.within, err)
		}
	}
	if _, err := m.docker.compose(ctx, newRelease, nil, command{words: []string{"down"}}); err != nil || asked.folder != m.path(newRelease+"/deploy") {
		t.Error("compose is run from", asked.folder, err)
	}
}

// An image says it itself. One of before 1.2.0 is asked through its Python, and so is one of its containers.
func TestAnImageOfBeforeIsAskedThroughItsPython(t *testing.T) {
	for _, c := range []struct {
		env, manifest, answers string
	}{
		{"NODE_VERSION=24.1.0", "/app/bin/watactl " + idOf("b") + " manifest", "/app/bin/watactl answers http://localhost:80/docs"},
		{"PYTHON_VERSION=3.14.11", "python " + idOf("b") + " /app/src/release/manifest.py --root /app", "python -c import sys, urllib.request, urllib.error\n"},
	} {
		var last string
		d := &docker{run: func(_ context.Context, asked command) (answer, error) {
			last = strings.Join(asked.words, " ")
			if strings.Contains(last, "inspect") {
				return answer{out: listed(pyjson.Obj("Config", pyjson.Obj("Env", []string{"PATH=/usr/bin", c.env})))}, nil
			}
			return answer{out: "200"}, nil
		}}
		if _, err := d.manifest(t.Context(), idOf("b")); err != nil || last != "run --rm --network none --entrypoint "+c.manifest {
			t.Errorf("with %s, what it runs is asked by %s (%v)", c.env, last, err)
		}
		is, how, err := d.answers(t.Context(), "web_server1", "http://localhost:80/docs")
		if !is || how != "answering (200)" || err != nil || !strings.HasPrefix(last, "exec web_server1 "+c.answers) || !strings.Contains(last, " http://localhost:80/docs") {
			t.Errorf("with %s, its server is asked by %s: %v, %s (%v)", c.env, last, is, how, err)
		}
	}
}

func TestWhatAnImageRunsIsAskedOnceAndKept(t *testing.T) {
	m := aServer(t)
	reads := 0
	m.docker.run = func(ctx context.Context, c command) (answer, error) {
		if c.words[0] == "image" {
			return m.answer(ctx, c)
		}
		if reads++; c.within != 3*time.Minute {
			t.Error("it may take", c.within)
		}
		return answer{out: `{"version": "é", "containers": {}}`}, nil
	}
	path := filepath.Join(m.at.manifests(), strings.Repeat("b", 64)+".json")
	m.must(os.RemoveAll(m.at.manifests()))
	for range 2 {
		found, err := m.manifest(t.Context(), idOf("b"))
		if err != nil || found.Text("version") != "é" {
			t.Error("it is said to be", found, err)
		}
	}
	if kept, err := os.ReadFile(path); reads != 1 || err != nil || string(kept) != `{"containers": {}, "version": "\u00e9"}` {
		t.Errorf("read %d times, and kept as %s (%v)", reads, kept, err)
	}
	// One that is spoilt is read again.
	m.must(os.WriteFile(path, []byte("{"), 0o600))
	if _, err := m.manifest(t.Context(), idOf("b")); err != nil || reads != 2 {
		t.Error("read", reads, "times:", err)
	}
	for _, id := range []string{"", "sha256:../../etc/x", "ABCDEF012345", "0123456789a", strings.Repeat("a", 65)} {
		if _, err := m.manifest(t.Context(), id); !isRefusal(err) || !strings.HasPrefix(err.Error(), "Not an image id: ") {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestTheContainersAreThoseOfTheProject(t *testing.T) {
	m := aServer(t)
	container := func(id, service, oneoff string) *pyjson.Object {
		return pyjson.Obj("Id", id, "Config", pyjson.Obj("Labels", pyjson.Obj("com.docker.compose.service", service, "com.docker.compose.oneoff", oneoff)))
	}
	answers := map[string]answer{
		"ps -a -q --no-trunc --filter label=com.docker.compose.project=wata": {out: "b\na\n"},
		"inspect b a": {out: listed(container("b", "trader1", "False"), container("a", "admin1", ""), container("c", "admin1", "True"), container("d", "", ""))},
	}
	m.docker.run = func(_ context.Context, c command) (answer, error) {
		a, known := answers[strings.Join(c.words, " ")]
		if !known {
			t.Errorf("Docker is asked %s", c.words)
		}
		return a, nil
	}
	m.write(".env", "COMPOSE_PROJECT_NAME=other\n COMPOSE_PROJECT_NAME = 'wata' \nX=1\n")
	found, err := m.docker.containers(t.Context())
	if err != nil || strings.Join(slices.Collect(found.Keys()), " ") != "trader1 admin1" || found.In(console).Text("Id") != "a" {
		t.Error("the containers are", said(found), err)
	}
	for text, want := range map[string]string{"": "deploy", "COMPOSE_PROJECT_NAME=\n": "deploy", "XCOMPOSE_PROJECT_NAME=x": "deploy", "COMPOSE_PROJECT_NAME=\"a b\"\r\n": "a b"} {
		m.write(".env", text)
		if got, err := m.at.project(); err != nil || got != want {
			t.Errorf("%q names %q, for %q (%v)", text, got, want, err)
		}
	}
	m.must(os.Remove(m.at.env()))
	if got, err := m.at.project(); err != nil || got != "deploy" {
		t.Error("without a file:", got, err)
	}
}

func TestTheNamesOfPinsAndReleases(t *testing.T) {
	if got := imageVariable("pg_backup1") + " " + imageVariable("a-b.c"); got != "WATA_IMAGE_PG_BACKUP1 WATA_IMAGE_A_B_C" {
		t.Error(got)
	}
	for image, want := range map[string]string{
		"wata-base:0.61.0": "0.61.0", "wata-base:0.59.1-abcdef123456": "0.59.1", "registry:5000/wata-base:1.2.3": "1.2.3",
		"wata-base:latest": "", "wata-backup:before-abc": "", "wata-base": "", "": "", "0.61.0": "",
	} {
		if got := versionOf(image); got != want {
			t.Errorf("%s is of %q, for %q", image, got, want)
		}
	}
	if imageFor(backups, "1.2.3") != "wata-backup:1.2.3" || imageFor("trader1", "1.2.3") != "wata-base:1.2.3" {
		t.Error("the images of a release are", imageFor(backups, "1.2.3"), imageFor("trader1", "1.2.3"))
	}
}

func TestThePinsAreWrittenWholeAndReadBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release", "images.env")
	if pinned, err := readPins(path); err != nil || pinned.Len() != 0 {
		t.Error("where there is no file:", pinned, err)
	}
	if err := (pins{pyjson.Obj("WATA_RUNTIME_TRADER1", "go", "WATA_IMAGE_ADMIN1", onNew)}).write(path); err != nil {
		t.Fatal(err)
	}
	want := "# The image each container runs, written by watadeploy: compose reads it after /app/wata/.env.\n" +
		"# Change it with watadeploy (apply, rollback), never by hand while one runs.\nWATA_IMAGE_ADMIN1=" + onNew + "\nWATA_RUNTIME_TRADER1=go\n"
	written, _ := os.ReadFile(path)
	about, err := os.Stat(path)
	if string(written) != want || err != nil || about.Mode().Perm() != 0o644 {
		t.Errorf("written with the rights %s:\n%s", about.Mode(), written)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Error("it leaves behind", left)
	}
	pinned, err := readPins(path)
	if err != nil || pinned.image(console) != onNew || pinned.Text("WATA_RUNTIME_TRADER1") != "go" || pinned.image("trader1") != "" {
		t.Error("read back as", pinned, err)
	}
	if err := os.WriteFile(path, []byte("#WATA_IMAGE_X=1\n  WATA_IMAGE_ADMIN1 =  a=b \r\nno pin\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if pinned, err := readPins(path); err != nil || said(pinned.Object) != `{"WATA_IMAGE_ADMIN1": "a=b"}` {
		t.Error("one written by hand is read as", said(pinned.Object), err)
	}
}

func TestTheNewestReleaseIsTheOneThatVERSIONNames(t *testing.T) {
	m := aServer(t)
	for text, want := range map[string]string{
		"0.62.0\n": "", " 0.62.0 ": "", "latest": m.path("VERSION") + " does not name a release: 'latest'", "": m.path("VERSION") + " does not name a release: ''",
		"0.61.0 0.62.0": m.path("VERSION") + " does not name a release: '0.61.0 0.62.0'",
	} {
		m.write("VERSION", text)
		got, err := m.at.newest()
		if (err == nil) != (want == "") || err != nil && err.Error() != want || err == nil && got != nextOne {
			t.Errorf("%q: %q, %v", text, got, err)
		}
	}
	m.must(os.Remove(m.path("VERSION")))
	if _, err := m.at.newest(); err == nil || err.Error() != "No release is installed ("+m.path("VERSION")+": No such file or directory)" {
		t.Error("without it:", err)
	}
	m.write("0.100.0/deploy/docker-compose.yml", "")
	m.write("0.99.0/deploy/another.yml", "")
	m.write("latest/deploy/docker-compose.yml", "")
	if got, err := m.at.installed(); err != nil || !slices.Equal(got, []string{"0.100.0", newRelease, oldRelease, older}) {
		t.Error("installed:", got, err)
	}
}

func TestADefinitionIsComparedWithoutThePinsAndWithTheInfrastructuresImage(t *testing.T) {
	m := aServer(t)
	m.of(newRelease).files[services[console]] = "1" // no code changes
	if found := m.plan(); found[console].Change != "unchanged" || found["postgres1"].Change != "unchanged" {
		t.Error("the console is", found[console].Change, found[console].Reasons, "and the database", found["postgres1"].Change)
	}
	m.defines = map[string]string{"trader1": "mem_limit", console: "image", engine: "depends_on", "postgres1": "image"}
	found := m.plan()
	if !slices.Equal(found["trader1"].Reasons.Compose, []string{"mem_limit"}) || found["trader1"].Change != "change" {
		t.Error("the trader is", found["trader1"].Change, found["trader1"].Reasons)
	}
	if found[console].Change != "unchanged" || found[engine].Change != "unchanged" {
		t.Error("the console is", found[console].Reasons, "and the engine", found[engine].Reasons)
	}
	if !slices.Equal(found["postgres1"].Reasons.Compose, []string{"image"}) || found["postgres1"].Change != "infrastructure" {
		t.Error("the database is", found["postgres1"].Change, found["postgres1"].Reasons)
	}
	// The files that made it are gone: what changed is not known.
	m.defines = map[string]string{}
	m.containers["trader1"].files = m.path("0.1.0/deploy/docker-compose.yml")
	m.containers[console].files = ""
	if found := m.plan(); found["trader1"].Change != "change" || found[console].Change != "change" || found[engine].Change != "unchanged" {
		t.Error("the trader is", found["trader1"].Change, found["trader1"].Reasons, "and the console", found[console].Change)
	}
}

func TestAContainerThatIsNotThere(t *testing.T) {
	m := aServer(t)
	delete(m.containers, engine)
	if step := m.plan()[engine]; step != nil {
		t.Error("one whose profile is off is", step)
	}
	m.docker.run = func(ctx context.Context, c command) (answer, error) {
		a, err := m.answer(ctx, c)
		if strings.HasSuffix(strings.Join(c.words, " "), "config --services") {
			a.out += "\n" + engine
		}
		return a, err
	}
	if step := m.plan()[engine]; step == nil || step.Change != "absent" || step.When != "skip" {
		t.Error("one whose profile is on is", step)
	}
	delete(m.images, onNew)
	if _, _, err := m.host.plan(t.Context(), wanted{}); err == nil || err.Error() != onNew+" is not built on this server: install "+newRelease+" first" {
		t.Error("without the newest image:", err)
	}
}
