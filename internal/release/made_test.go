package release

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
)

// The releases that the made-up server has: what runs there is of the second, and the third is the newest.
const (
	older      = "0.58.0"
	oldRelease = "0.59.1"
	newRelease = "0.61.0"
	nextOne    = "0.62.0" // for a test to install
)

const (
	onOld = ours + ":" + oldRelease
	onNew = ours + ":" + newRelease
	rules = "src/trade/rules.py" // which every service runs
)

// services are WATA's there, with the file that each has of its own.
var services = map[string]string{
	"admin1":          "src/admin/app.py",
	"trader1":         "src/trader/__init__.py",
	"ta_engine1":      "src/ta_engine/engine.py",
	"price_recorder1": "src/price_recorder/__init__.py",
}

// Friday 15 January 2027, in the hours that the made-up configuration trades in (02:00 to 16:00 in New York), and after them.
var (
	marketOpen   = time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC)
	marketClosed = time.Date(2027, 1, 15, 22, 0, 0, 0, time.UTC)
)

// made is a made-up server of WATA's: its folders under a temporary one, and a Docker kept in memory, which answers what a
// deploy asks as Docker does. A test changes either as it likes.
type made struct {
	*host
	t     *testing.T
	now   time.Time
	lines []string // what was said to whoever runs the command
	calls []command

	images     map[string]string   // the id of each image, by its name
	inside     map[string]*content // what each runs, by its id
	containers map[string]*box
	made       int // how many containers so far

	crash     map[string]bool   // an image's id, or a container and a language ("trader1 go"): it exits at once
	mute      map[string]bool   // a container, or one and a language: it runs, and is never seen at work
	refuses   map[string]string // an image and a language: why it does not start on config.json
	positions string            // the open ones, "" for a database that does not answer
	beat      string            // the position monitor's heartbeat
	top       map[string]string // the commands that run in a container; none is a Docker that does not say
	pruned    map[string]string // what each prune prints
	defines   map[string]string // what the newest compose files add to a container's definition ("trader1": "mem_limit")

	// meanwhile comes to pass at each call, and may answer in Docker's place.
	meanwhile func(words string) (instead *answer, err error)
}

// content is what an image runs.
type content struct {
	version string
	files   map[string]string   // the digest of each file
	runs    map[string][]string // the files of a container in a language ("trader1 go")
	python  string              // its platform
	golang  string
}

func (c *content) manifest() *pyjson.Object {
	entry := func(container, language string) *pyjson.Object {
		files, is := c.runs[container+" "+language]
		if !is {
			return nil
		}
		code := ""
		for _, path := range files {
			code += path + "=" + c.files[path] + " "
		}
		return pyjson.Obj("files", files, "code", code, "libraries", "l", "distributions", pyjson.Obj("fastapi", "1"))
	}
	containers, files := &pyjson.Object{}, &pyjson.Object{}
	for name := range services {
		one := entry(name, deploy.Python)
		if inGo := entry(name, deploy.Go); inGo != nil {
			one.Set("go", inGo)
		}
		containers.Set(name, one)
	}
	for path, digest := range c.files {
		files.Set(path, digest)
	}
	return pyjson.Obj("manifest", 1, "version", c.version, "files", files, "containers", containers, "platform", pyjson.Obj(
		"digest", c.python, "python", c.python, "go_digest", c.golang, "go", c.golang, "node", "v24"))
}

// box is a container.
type box struct {
	name, id, image, language string // image is the name of the one it was made on, and id is that image's
	files                     string // compose's, which made it
	started                   string
	exited                    bool
}

func (b *box) inspected() *pyjson.Object {
	state := pyjson.Obj("Running", true, "Restarting", false, "Status", "running", "StartedAt", b.started)
	if b.exited {
		state = pyjson.Obj("Running", false, "Restarting", false, "Status", "exited", "ExitCode", 1, "StartedAt", b.started)
	}
	return pyjson.Obj("Id", b.name+"-id", "Image", b.id, "Name", "/"+b.name, "State", state, "Config", pyjson.Obj(
		"Image", b.image, "Env", []string{"PATH=/usr/bin", "WATA_RUNTIME=" + b.language}, "Labels", pyjson.Obj(
			"com.docker.compose.service", b.name, "com.docker.compose.project", "deploy", "com.docker.compose.project.config_files", b.files)))
}

func idOf(letter string) string { return "sha256:" + strings.Repeat(letter, 64) }

func aServer(t *testing.T) *made {
	t.Helper()
	m := &made{
		t: t, now: marketOpen,
		images: map[string]string{onOld: idOf("a"), onNew: idOf("b"), backupsOurs + ":" + oldRelease: idOf("c"), backupsOurs + ":" + newRelease: idOf("d")},
		inside: map[string]*content{}, containers: map[string]*box{}, crash: map[string]bool{}, mute: map[string]bool{}, refuses: map[string]string{},
		positions: "0", top: map[string]string{console: "python -u /app/src/admin/__init__.py", backups: "sh /pg_backup.sh"},
		pruned: map[string]string{"image": "Total reclaimed space: 0B\n", "builder": "Total:\t902.6MB\n"}, defines: map[string]string{},
	}
	m.host = &host{
		at:     layout{base: filepath.Join(t.TempDir(), "wata"), packages: t.TempDir()},
		docker: &docker{run: m.answer},
		say:    func(line string) { m.lines = append(m.lines, line) },
		clock: clock{now: func() time.Time { return m.now }, wait: func(ctx context.Context, long time.Duration) error {
			m.now = m.now.Add(long)
			return ctx.Err()
		}},
	}
	m.docker.at = m.at
	for _, version := range []string{older, oldRelease, newRelease} {
		m.folder(version)
	}
	m.write("VERSION", newRelease+"\n")
	m.write("etc/config.json", `{"trade": {"config": {"general": {"timezone": "Europe/Paris"}, "price_recorder": {"enabled": true}}, "rules": [
		{"rule_type": "market_hours", "rule_config": {"trading_start_hour": 2, "trading_end_hour": 16, "timezone": "America/New_York"}}]}}`)
	pinned := pins{pyjson.Obj(toolsVariable, onNew)}
	for name := range services {
		m.containers[name] = m.box(name, onOld, deploy.Python, oldRelease)
		pinned.Set(imageVariable(name), onOld)
	}
	for _, id := range []string{idOf("a"), idOf("b")} {
		one := &content{version: oldRelease, files: map[string]string{rules: "r1"}, runs: map[string][]string{}, python: "3.14.10", golang: "go1.27.5"}
		if id == idOf("b") {
			one.version = newRelease
		}
		for name, path := range services {
			one.files[path], one.runs[name+" "+deploy.Python] = "1", []string{path, rules}
		}
		m.inside[id] = one
	}
	m.containers[backups] = m.box(backups, backupsOurs+":"+oldRelease, deploy.Python, oldRelease)
	m.containers["postgres1"] = m.box("postgres1", "postgres:16-alpine", deploy.Python, oldRelease)
	pinned.Set(imageVariable(backups), backupsOurs+":"+oldRelease)
	m.must(pinned.write(m.at.pins()))
	m.changes(services[console])
	return m
}

func (m *made) must(err error) {
	m.t.Helper()
	if err != nil {
		m.t.Fatal(err)
	}
}

func (m *made) path(name string) string { return filepath.Join(m.at.base, filepath.FromSlash(name)) }

func (m *made) write(name, text string) {
	m.t.Helper()
	m.must(os.MkdirAll(filepath.Dir(m.path(name)), 0o755))
	m.must(os.WriteFile(m.path(name), []byte(text), 0o600))
}

// folder is a release's, as the install leaves it.
func (m *made) folder(version string) {
	m.t.Helper()
	for name, text := range map[string]string{
		"deploy/docker-compose.yml": "services: {}\n", "deploy/pg_backup.Dockerfile": "FROM postgres:16-alpine\n", "deploy/pg_backup.sh": "echo dump\n",
		"src/release/manifest.py": "print('what this image runs')\n",
	} {
		m.write(version+"/"+name, text)
	}
}

func (m *made) box(name, image, language, release string) *box {
	m.made++
	return &box{name: name, image: image, id: cmp.Or(m.images[image], idOf("e")), language: language, files: m.path(release + "/deploy/docker-compose.yml"),
		started: fmt.Sprintf("2027-01-15T%02d:%02d:00.000000001Z", m.made/60, m.made%60)}
}

// of is what a release's image runs, to be changed: it is then as another image, and is read again.
func (m *made) of(version string) *content {
	m.t.Helper()
	m.must(os.RemoveAll(m.at.manifests()))
	return m.inside[m.images[ours+":"+version]]
}

// changes has the newest release change some files.
func (m *made) changes(paths ...string) {
	m.t.Helper()
	version, err := m.at.newest()
	m.must(err)
	for _, path := range paths {
		m.of(version).files[path] += "'"
	}
}

// inGo gives some releases a Go program of a container's service, all of them the same.
func (m *made) inGo(container string, versions ...string) {
	m.t.Helper()
	for _, version := range versions {
		one := m.of(version)
		one.runs[container+" "+deploy.Go], one.files["cmd/"+container+".go"] = []string{"cmd/" + container + ".go"}, "1"
	}
}

// makesBacktests gives the console of some releases the Go program that makes backtests.
func (m *made) makesBacktests(versions ...string) {
	m.t.Helper()
	const program = "cmd/wata-backtest/main.go"
	for _, version := range versions {
		one := m.of(version)
		one.runs[console+" "+deploy.Python], one.files[program] = append(one.runs[console+" "+deploy.Python], program), "1"
	}
}

// installs a newer release, whose content is that of the newest until now, without a Go program.
func (m *made) installs(version string) {
	m.t.Helper()
	newest, err := m.at.newest()
	m.must(err)
	one := *m.of(newest)
	one.version, one.files, one.runs = version, maps.Clone(one.files), maps.Clone(one.runs)
	maps.DeleteFunc(one.runs, func(who string, _ []string) bool { return strings.HasSuffix(who, " "+deploy.Go) })
	m.images[ours+":"+version], m.images[backupsOurs+":"+version] = idOf("f"), idOf("9")
	m.inside[idOf("f")] = &one
	m.folder(version)
	m.write("VERSION", version)
}

// runs has a container run a release already, in a language, its pins saying so.
func (m *made) runs(name, version, language string) {
	m.t.Helper()
	m.containers[name] = m.box(name, ours+":"+version, language, version)
	m.must(m.pin(name, ours+":"+version, language, ""))
}

func (m *made) pins() pins {
	m.t.Helper()
	pinned, err := readPins(m.at.pins())
	m.must(err)
	return pinned
}

func (m *made) past() []*pyjson.Object {
	m.t.Helper()
	records, err := m.host.past(200)
	m.must(err)
	return records
}

// The commands that a test asks, which must not be refused.

func (m *made) plan() map[string]*deploy.Step {
	m.t.Helper()
	_, steps, err := m.host.plan(m.t.Context(), wanted{})
	m.must(err)
	found := map[string]*deploy.Step{}
	for _, step := range steps {
		found[step.Container] = step
	}
	return found
}

func (m *made) apply(containers ...string) *pyjson.Object {
	m.t.Helper()
	record, err := m.host.apply(m.t.Context(), wanted{containers: containers}, errand{by: "a test", dump: true})
	m.must(err)
	return record
}

func (m *made) switches(container, language string) *pyjson.Object {
	m.t.Helper()
	record, err := m.switchTo(m.t.Context(), language, container, errand{by: "a test", dump: true})
	m.must(err)
	return record
}

// refused is why a command is, "" when it is not.
func (m *made) refused(words ...string) string {
	m.t.Helper()
	a, err := read(words)
	m.must(err)
	_, err = m.run(m.t.Context(), a)
	if err != nil && !isRefusal(err) {
		m.t.Fatalf("%s: %v", words, err)
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

// types runs a command as it is typed, and gives its code and what it said, its complaints included.
func (m *made) types(words ...string) (int, string) {
	m.t.Helper()
	m.lines = nil
	var out, wrong bytes.Buffer
	code := m.command(m.t.Context(), words, &out, &wrong)
	return code, out.String() + strings.Join(append(m.lines, wrong.String()), "\n")
}

// became says what a record says became of each container.
func became(record *pyjson.Object) map[string]string {
	found := map[string]string{}
	for _, step := range moved(record) {
		found[step.Text("container")] = step.Text("state")
	}
	return found
}

// step is a record's only one.
func (m *made) step(record *pyjson.Object) *pyjson.Object {
	m.t.Helper()
	steps := moved(record)
	if len(steps) != 1 {
		m.t.Fatalf("%d containers moved, for one asked: %v", len(steps), became(record))
	}
	return steps[0]
}

// remade are the containers made again so far, in order.
func (m *made) remade() []string {
	var names []string
	for _, c := range m.calls {
		if slices.Contains(c.words, "--force-recreate") {
			names = append(names, c.words[len(c.words)-1])
		}
	}
	return names
}

// asked says whether Docker was asked something that holds these words.
func (m *made) asked(words string) bool {
	return slices.ContainsFunc(m.calls, func(c command) bool { return strings.Contains(strings.Join(c.words, " "), words) })
}

// What Docker answers.

func (m *made) answer(ctx context.Context, c command) (answer, error) {
	m.calls = append(m.calls, c)
	if m.meanwhile != nil {
		if instead, err := m.meanwhile(strings.Join(c.words, " ")); instead != nil || err != nil {
			return *cmp.Or(instead, &answer{}), err
		}
	}
	if err := ctx.Err(); err != nil {
		return answer{}, err
	}
	out, err := m.does(c)
	if err != nil {
		return answer{code: 1, out: out, wrong: "Error response from daemon: " + err.Error() + "\n"}, nil //nolint:nilerr // Docker's
	}
	return answer{out: out}, nil
}

var errNoSuch = errors.New("no such object")

func listed(objects ...*pyjson.Object) string {
	return string(pyjson.MustMarshal(objects, pyjson.Style{Indent: 4}))
}

func (m *made) does(c command) (string, error) {
	last := c.words[len(c.words)-1]
	switch words := c.words; words[0] {
	case "ps":
		return strings.Join(slices.Sorted(maps.Keys(m.containers)), "\n"), nil
	case "inspect":
		var found []*pyjson.Object
		for _, name := range words[1:] {
			if m.containers[name] == nil {
				return "[]\n", errNoSuch
			}
			found = append(found, m.containers[name].inspected())
		}
		return listed(found...), nil
	case "image", "builder":
		switch words[1] {
		case "inspect":
			for name, id := range m.images {
				if name == last || id == last {
					return listed(pyjson.Obj("Id", id, "Config", pyjson.Obj("Env", []string{"A=1"}, "Cmd", []string{"start"}))), nil
				}
			}
			return "[]\n", errNoSuch
		case "rm":
			delete(m.images, last)
			return "", nil
		case "prune":
			return m.pruned[words[0]], nil
		}
	case "tag":
		m.images[last] = words[1]
		return "", nil
	case "top":
		lines, known := m.top[words[1]]
		if !known {
			return "", errNoSuch
		}
		return "    PID COMMAND\n  1996182 " + strings.ReplaceAll(lines, "\n", "\n  1996190 "), nil
	case "run":
		return m.inImage(c)
	case "exec":
		return m.within(words[1], words[2:])
	case "compose":
		return m.compose(c)
	}
	m.t.Errorf("a deploy asks Docker nothing like it: %s", c.words)
	return "", errNoSuch
}

// inImage is a program run in an image.
func (m *made) inImage(c command) (string, error) {
	at := slices.Index(c.words, "--entrypoint")
	program, image, rest := c.words[at+1], c.words[at+2], strings.Join(c.words[at+3:], " ")
	if c.input != "" {
		if program != "python" || rest != "- --root /app" || c.input != "print('what this image runs')\n" {
			m.t.Errorf("not how an image is read: %s", c.words)
		}
		return string(pyjson.MustMarshal(m.inside[image].manifest(), pyjson.Style{})), nil
	}
	language := deploy.Python
	if program == "/app/bin/watactl" && rest == "check-config /app/etc/config.json" {
		language = deploy.Go
	} else if program != "python" || !strings.HasPrefix(rest, "-c \nimport logging, sys") && !strings.HasPrefix(rest, "-m src.release.check") {
		m.t.Errorf("not how an image is asked whether it takes the configuration: %s", c.words)
	}
	if why, is := m.refuses[image+" "+language]; is {
		return "a line of its own\n" + why + "\n", errors.New("exit status 1")
	}
	return "ACCEPTED\n", nil
}

// within is a program run in a container.
func (m *made) within(name string, words []string) (string, error) {
	switch said := strings.Join(words, " "); {
	case name == queue:
		return "name\tconsumers\ntrading-ops\t1\ntelegram_channel\t1\n", nil
	case name == backups && said == "sh /pg_backup.sh now":
		return "dumped\n", nil
	case strings.Contains(said, "urlopen"):
		if m.silent(name) {
			return "", errors.New("connection refused")
		}
		return "200\n", nil
	case name == database && strings.Contains(said, "turbo_data_position"):
		if m.positions == "" {
			return "", errors.New("the database system is starting up")
		}
		return m.positions + "\n", nil
	case name == database && strings.Contains(said, "json_build_object"):
		return m.beat + "\n", nil
	case name == database && strings.Contains(said, "SELECT extract(epoch FROM max("):
		for table, of := range map[string]string{"service = 'trader'": "trader1", "ta_engine_state": "ta_engine1", "price_recorder_coverage": "price_recorder1"} {
			if strings.Contains(said, table) && !m.silent(of) {
				started, _ := deploy.Moment(m.containers[of].started)
				return fmt.Sprintf("%d.5\n", started.Unix()), nil
			}
		}
		return "\n", nil
	}
	m.t.Errorf("a deploy asks %s nothing like it: %s", name, words)
	return "", errNoSuch
}

func (m *made) silent(name string) bool {
	return m.mute[name] || m.mute[name+" "+m.containers[name].language]
}

func (m *made) compose(c command) (string, error) {
	words, files := c.words[1:], 0
	for words[0] == "-f" || words[0] == "--env-file" {
		if words[0] == "-f" {
			files++
		}
		words = words[2:]
	}
	switch said := strings.Join(words, " "); {
	case said == "config --services":
		return strings.Join(slices.Sorted(maps.Keys(m.containers)), "\n"), nil
	case said == "config --format json":
		defined := &pyjson.Object{}
		for name := range m.containers {
			// The images differ from a release to the next, and so does what is started first: neither says anything.
			one := pyjson.Obj("environment", []string{"X=1"}, "image", ours+":"+m.release(c), "depends_on", files)
			if name == "postgres1" {
				one.Set("image", "postgres:16-alpine")
			}
			if key := m.defines[name]; key != "" && files == 0 {
				one.Set(key, "changed")
			}
			defined.Set(name, one)
		}
		return string(pyjson.MustMarshal(pyjson.Obj("services", defined), pyjson.Style{})), nil
	case said == "down":
		clear(m.containers)
		return "", nil
	case said == "up -d --pull never":
		for _, name := range append(watas(), backups) {
			if services[name] != "" || name == backups {
				m.makes(name, c)
			}
		}
		return "", nil
	case strings.HasPrefix(said, "up -d --no-deps --force-recreate --pull never ") && len(words) == 7:
		m.makes(words[6], c)
		return "", nil
	}
	m.t.Errorf("a deploy asks compose nothing like it: %s", c.words)
	return "", errNoSuch
}

// release is the one whose folder a compose command is run from.
func (m *made) release(c command) string { return filepath.Base(filepath.Dir(c.folder)) }

// makes a container on what its pins say, which a variable given to the command counts before.
func (m *made) makes(name string, c command) {
	pinned := m.pins()
	for _, given := range c.given {
		variable, value, _ := strings.Cut(given, "=")
		pinned.Set(variable, value)
	}
	one := m.box(name, pinned.image(name), pinned.language(name), m.release(c))
	one.exited = m.crash[one.id] || m.crash[name+" "+one.language]
	m.containers[name] = one
}
