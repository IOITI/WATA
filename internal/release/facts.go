package release

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/market"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// facts are what a plan is made of, gathered once.
type facts struct {
	newest     string
	containers []deploy.Container
	situation  *deploy.Situation
	holds      map[string]string // what else holds a container back, by its name
}

// container is one of them, nil when it has none here and its profile is off.
func (f *facts) container(name string) *deploy.Container {
	for i := range f.containers {
		if f.containers[i].Name == name {
			return &f.containers[i]
		}
	}
	return nil
}

// wanted is what is asked of a plan: the containers named, nil for all that change.
type wanted struct {
	containers      []string
	force, platform bool
}

// plan says what the newest release changes of what runs, and what may go now.
func (h *host) plan(ctx context.Context, w wanted) (*facts, []*deploy.Step, error) {
	found, err := h.look(ctx)
	if err != nil {
		return nil, nil, err
	}
	steps, err := deploy.Plan(found.containers, found.situation, deploy.Asked{
		Wanted: w.containers, Target: found.newest, Holds: found.holds, Force: w.force, Platform: w.platform,
	})
	return found, steps, err
}

// survey is what the containers are told by: what runs, on which pins, and what the newest release would make of it.
type survey struct {
	*host
	newest      string
	image       *pyjson.Object // the newest release's, as Docker describes it
	manifest    *pyjson.Object
	running     *pyjson.Object
	pins        pins
	definitions *pyjson.Object
	former      map[string]*pyjson.Object // those of the files that made a container, by their names; nil once they are gone
}

// look gathers the facts.
func (h *host) look(ctx context.Context) (*facts, error) {
	now := h.clock.now()
	newest, err := h.at.newest()
	if err != nil {
		return nil, err
	}
	s := survey{host: h, newest: newest, former: map[string]*pyjson.Object{}}
	name := ours + ":" + newest
	if s.image, err = h.docker.image(ctx, name); err != nil {
		return nil, err
	}
	if s.image == nil {
		return nil, refusef("%s is not built on this server: install %s first", name, newest)
	}
	if s.manifest, err = h.manifest(ctx, s.image.Text("Id")); err != nil {
		return nil, err
	}
	if s.running, err = h.docker.containers(ctx); err != nil {
		return nil, err
	}
	if s.pins, err = readPins(h.at.pins()); err != nil {
		return nil, err
	}
	listed, err := h.docker.compose(ctx, newest, nil, command{words: []string{"config", "--services"}})
	if err != nil {
		return nil, err
	}
	if s.definitions, err = h.define(ctx, newest, nil); err != nil {
		return nil, err
	}
	found := &facts{newest: newest}
	for _, one := range project {
		if !s.running.Has(one.name) && !slices.Contains(pytext.Fields(listed), one.name) {
			continue
		}
		c := deploy.Container{Name: one.name, Role: one.role, Kind: one.kind, Runtime: deploy.Python, Pinned: deploy.Python}
		if err := s.describe(ctx, &c); err != nil {
			return nil, err
		}
		found.containers = append(found.containers, c)
	}
	found.situation, found.holds, err = h.situation(ctx, now, s.running)
	return found, err
}

// define gives each service's definition as compose resolves it, from a release's files or from those given, nil when it
// cannot.
func (h *host) define(ctx context.Context, version string, files []string) (*pyjson.Object, error) {
	var value any
	printed, err := h.docker.compose(ctx, version, files, command{words: []string{"config", "--format", "json"}, within: time.Minute})
	if err == nil {
		value, err = pyjson.UnmarshalString(printed)
	}
	switch {
	case errors.Is(err, context.Canceled), isOSError(err):
		return nil, err
	case err != nil:
		return nil, nil
	}
	all, _ := value.(*pyjson.Object)
	if defined := all.In("services"); defined != nil {
		return defined, nil
	}
	return &pyjson.Object{}, nil
}

// describe says what a container runs, and what it would on the newest release.
func (s *survey) describe(ctx context.Context, c *deploy.Container) error {
	made := s.running.In(c.Name)
	if made != nil {
		c.Running = pyjson.Truthy(made.In("State").Get("Running"))
		if err := s.redefined(ctx, c, made); err != nil {
			return err
		}
	}
	if c.Kind == deploy.Infrastructure {
		return nil
	}
	c.Image = cmp.Or(s.pins.image(c.Name), made.In("Config").Text("Image"))
	if c.Kind == deploy.Backups {
		c.Version = versionOf(c.Image)
		c.Current, c.Target = s.at.backupsFingerprint(c.Version), s.at.backupsFingerprint(s.newest)
		return nil
	}
	c.Pinned = s.pins.language(c.Name)
	c.Runtime = c.Pinned
	c.Target = fingerprint(s.manifest, c.Name, c.Pinned)
	if made == nil {
		return nil
	}
	c.Runtime = languageOf(made)
	id := made.Text("Image")
	if id == "" {
		return nil
	}
	current, err := s.host.manifest(ctx, id)
	if err != nil {
		return err
	}
	c.Version = current.Text("version")
	c.Current = fingerprint(current, c.Name, c.Runtime)
	if c.Runtime == deploy.Go {
		c.Linked = deploy.ChangedFiles(fingerprint(current, c.Name, deploy.Python), fingerprint(s.manifest, c.Name, deploy.Python))
	}
	image, err := s.docker.image(ctx, id)
	c.ImageSettings = image != nil && !pyjson.Equal(settingsOf(image), settingsOf(s.image))
	return err
}

// settingsOf are what an image makes of its containers by itself.
func settingsOf(image *pyjson.Object) *pyjson.Object {
	settings := &pyjson.Object{}
	for _, key := range []string{"Env", "Cmd", "Entrypoint", "WorkingDir", "User"} {
		settings.Set(key, image.In("Config").Get(key))
	}
	return settings
}

// redefined says which keys of a container's compose definition changed since it was made. The image of one of WATA's is its
// pin's and is left out, that of the infrastructure is compared. The order of starting says nothing of the container itself.
func (s *survey) redefined(ctx context.Context, c *deploy.Container, made *pyjson.Object) error {
	files := labels(made).Text("com.docker.compose.project.config_files")
	former, looked := s.former[files]
	if !looked {
		paths := slices.DeleteFunc(strings.Split(files, ","), func(path string) bool { return path == "" })
		if len(paths) > 0 && !slices.ContainsFunc(paths, func(path string) bool { return !isFile(path) }) {
			var err error
			if former, err = s.define(ctx, s.newest, paths); err != nil {
				return err
			}
		}
		s.former[files] = former
	}
	after := s.definitions.In(c.Name)
	if former == nil || after == nil {
		c.ComposeGone = true
		return nil
	}
	before := former.In(c.Name) // nil when those files had no such service: all of it is new
	keys := slices.AppendSeq(slices.Collect(before.Keys()), after.Keys())
	slices.Sort(keys)
	for _, key := range slices.Compact(keys) {
		if key == "depends_on" || key == "image" && c.Kind != deploy.Infrastructure {
			continue
		}
		if !pyjson.Equal(before.Get(key), after.Get(key)) {
			c.Compose = append(c.Compose, key)
		}
	}
	return nil
}

// The console's own processes that its restart would stop, as their command lines name them: Python's modules, and the Go
// programs that take their place.
var (
	backtests = []string{"-m src.backtest.run", "-m src.backtest.turbo_model", "/bin/wata-backtest", "/bin/wata-turbo-model"}
	studies   = []string{"-m src.research.study", "/bin/wata-study"}
	dumps     = []string{"pg_dump", "pg_restore"}
)

// onlyCompared is in the command line of one that is made again to be compared, by the folder it works in. It is nobody's,
// and holds nothing back.
const onlyCompared = "/backtests/_go/"

// naming counts the lines that name one of those.
func naming(lines, names []string) int {
	count := 0
	for _, line := range lines {
		if slices.ContainsFunc(names, func(name string) bool { return strings.Contains(line, name) }) {
			count++
		}
	}
	return count
}

// situation is what the guards are given, read on the server at a moment. What cannot be read holds back what it guards.
func (h *host) situation(ctx context.Context, now time.Time, running *pyjson.Object) (*deploy.Situation, map[string]string, error) {
	found, holds := &deploy.Situation{MarketOpen: true}, map[string]string{}
	config, err := objectIn(h.at.config(), true) // the console writes it, and the operator may have made it a link
	if err != nil {
		return nil, nil, err
	}
	if err := h.monitored(ctx, now, found); err != nil {
		return nil, nil, err
	}
	if running.Has(console) {
		lines, known, err := h.docker.processes(ctx, console)
		if err != nil {
			return nil, nil, err
		}
		if !known {
			holds[console] = "its backtests and studies cannot be read"
		}
		lines = slices.DeleteFunc(lines, func(line string) bool { return strings.Contains(line, onlyCompared) })
		found.BacktestsRunning, found.StudyRunning = naming(lines, backtests), naming(lines, studies) > 0
	}
	if running.Has(backups) {
		lines, known, err := h.docker.processes(ctx, backups)
		if err != nil {
			return nil, nil, err
		}
		if !known || naming(lines, dumps) > 0 {
			holds[backups] = "a dump is being written or checked"
		}
	}
	answer, _, err := h.docker.psql(ctx, "SELECT count(*) FROM turbo_data_position WHERE position_status = 'Open'")
	if err != nil {
		return nil, nil, err
	}
	if count, err := strconv.Atoi(answer); err == nil && isDigits(answer) {
		found.PositionsOpen = &count
	}
	at := pytime.Timestamp(now)
	if config.Len() > 0 {
		if found.MarketOpen, err = deploy.MayTrade(config, at, market.Days()); err != nil {
			return nil, nil, err
		}
	}
	if found.LiveRules, err = h.liveRules(config); err != nil {
		return nil, nil, err
	}
	if config.Len() > 0 {
		if found.SchedulerJobNear, err = deploy.SchedulerJobNear(config, at); err != nil {
			return nil, nil, err
		}
	}
	found.AgentRequests, err = h.agentRequests(config)
	return found, holds, err
}

// monitored is what the position monitor's heartbeat says of the positions, when it still beats.
func (h *host) monitored(ctx context.Context, now time.Time, found *deploy.Situation) error {
	answer, known, err := h.docker.psql(ctx, "SELECT json_build_object('beat_at', beat_at, 'figures', figures) "+
		"FROM service_heartbeat WHERE service = 'position_monitor'")
	if err != nil || !known {
		return err
	}
	beat, err := objectOf([]byte(answer))
	if err != nil {
		return err
	}
	at, is := deploy.Moment(beat.Text("beat_at"))
	if !is || pytime.Timestamp(now)-pytime.Timestamp(at) > program.SilentAfter.Seconds() {
		return nil
	}
	figures, err := deploy.Part(beat, "figures")
	if err != nil {
		return err
	}
	return found.Monitored(figures)
}

// liveRules counts the signal rules that are live, in the console's file.
func (h *host) liveRules(config *pyjson.Object) (int, error) {
	folder, err := h.consoleFolder(config, "ta_path", "/app/var/lib/admin/ta")
	if err != nil {
		return 0, err
	}
	file, err := objectIn(filepath.Join(folder, "rules.json"), false)
	if err != nil {
		return 0, err
	}
	live := 0
	for _, rule := range file.Objects("rules") {
		if rule.Get("mode") == "live" {
			live++
		}
	}
	return live, nil
}

// agentRequests counts those of the AI agent that it takes up again after a restart.
func (h *host) agentRequests(config *pyjson.Object) (int, error) {
	folder, err := h.consoleFolder(config, "agent_path", "/app/var/lib/admin/agent")
	if err != nil {
		return 0, err
	}
	folder = filepath.Join(folder, "conversations")
	conversations, _ := os.ReadDir(folder) // none yet
	requests := 0
	for _, conversation := range conversations {
		meta, err := objectIn(filepath.Join(folder, conversation.Name(), "meta.json"), false)
		if err != nil {
			return 0, err
		}
		switch meta.Get("status") {
		case "queued", "running", "waiting":
			requests++
		}
	}
	return requests, nil
}

// consoleFolder is, on the server, a folder that the console's settings name (admin.persistant).
func (h *host) consoleFolder(config *pyjson.Object, key, usual string) (string, error) {
	settings, err := deploy.Part(config, "admin")
	if err == nil {
		settings, err = deploy.Part(settings, "persistant")
	}
	if err != nil {
		return "", err
	}
	if !settings.Has(key) {
		return h.at.onHost(usual), nil
	}
	path, is := settings.Get(key).(string)
	if !is {
		return "", &deploy.Crash{
			Kind: "AttributeError", Said: fmt.Sprintf("'%s' object has no attribute 'startswith'", pyjson.TypeName(settings.Get(key))),
		}
	}
	return h.at.onHost(path), nil
}
