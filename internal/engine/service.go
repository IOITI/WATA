package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/bars"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/telegram"
	"github.com/IOITI/wata/internal/vault"
)

const (
	role = "ta_engine"
	// An engine that has nothing to run says so this often: an old state is that of an engine that is down.
	idleEvery = time.Minute
	// The measures of the last ticks have this long to be written, of the ten seconds Docker gives for the whole stop.
	flushWithin = 2 * time.Second
	// What the shadow rules' runner gives way by to the live rules'.
	shadowNiceness = "10"
)

// Run is the service, a program.Service.
func Run(ctx context.Context, c *config.Config, log *logging.Log) error {
	version, own := program.Version(), logging.Named(log.Logger, "__main__")
	own.Info("--- Starting WATA TA Engine v" + version + " ---")
	db, err := postgres.Open(postgres.Address(c), postgres.Options{Min: 1, Max: 2}, log.Logger)
	if err != nil {
		return over(ctx, own, nil, err)
	}
	defer db.Close()
	if err := db.CreateEngineTables(ctx); err != nil {
		return over(ctx, own, nil, err)
	}
	settings, err := pine.ReadEngineSettings(c)
	node, there := runner.FindNode(pine.Node)
	script := filepath.Join(program.Root(), "src", "ta_engine", "runner", "runner.mjs")
	idle := idleEngine{db, version, own}
	switch {
	case err != nil:
		idle.run(ctx, "invalid_config", fmt.Sprintf("Invalid configuration of the TA engine: %v.", err))
		return over(ctx, own, nil, nil)
	case !settings.Enabled:
		idle.run(ctx, "disabled", "The TA engine is switched off (trade.config.ta_engine.enabled).")
		return over(ctx, own, nil, nil)
	case !there:
		idle.run(ctx, "no_runner", "No Node in this image: nothing can run.")
		return over(ctx, own, nil, nil)
	case !isFile(script):
		idle.run(ctx, "no_runner", "No the Pine runner (built by package.sh) in this image: nothing can run.")
		return over(ctx, own, nil, nil)
	}
	credentials := program.Credentials(role, db, c, log)
	if _, err := credentials.Read(ctx); err != nil {
		return over(ctx, own, nil, err)
	}
	operator := telegram.NewSender(c, log.Logger)
	defer operator.Close()
	client := ask.New(settings.RequestTimeout, keepConnection)
	defer client.Close()

	folder := cmp.Or(os.Getenv("WATA_TA_DIR"), pine.EngineFolder) // the variable is a test's
	r := reached{
		db: db, tell: operator.Send, ask: client.Do, folder: folder,
		token: func(ctx context.Context) (string, error) { return internalToken(ctx, credentials) },
		ended: func() { _ = over(ctx, own, operator, nil) },
	}
	if err := serveOn(ctx, c, version, settings, node, script, r, log); err != nil {
		return over(ctx, own, operator, err)
	}
	return nil
}

// reached is what the engine reaches outside itself.
type reached struct {
	db     *postgres.DB // the feed's tables and its own
	tell   func(ctx context.Context, text string) error
	ask    func(ctx context.Context, request ask.Request) (*ask.Answer, error) // the web server's
	token  func(ctx context.Context) (string, error)
	folder string // of the scripts and the rules
	ended  func() // said once it has stopped looking
}

// serveOn builds the engine on what it reaches and runs it until ctx ends.
func serveOn(ctx context.Context, c *config.Config, version string, settings pine.EngineSettings, node, script string, r reached, log *logging.Log) error {
	own := logging.Named(log.Logger, "__main__")
	e, err := newEngine(settings)
	if err != nil {
		return err
	}
	e.version, e.log = version, logging.Named(log.Logger, "src.ta_engine.engine")
	e.sources = rules.SourcesFrom(c.Value(rules.SignalSourcesPath))
	e.feed, e.journal, e.tell = r.db, r.db, r.tell
	e.measured = newMonitoring(r.db, settings.MonitoringDays, logging.Named(log.Logger, "src.ta_engine.monitoring"))
	e.hand = &sender{
		address: settings.WebServer, ask: r.ask, log: logging.Named(log.Logger, "src.ta_engine.sender"),
		// Read at the first signal, and once it was refused: it may have been rotated since the start.
		read: r.token,
	}
	e.programs = pine.NewRules(pine.NewScripts(r.folder)).Watch().Programs
	options := runner.Options{
		Timeout: settings.RunTimeout, Log: log.Logger,
		Series: func(ctx context.Context, ask runner.Ask) ([]bars.Candle, error) { return e.series(ctx, ask) },
	}
	e.live = liveSlot(runner.New(runner.Command(node, script, settings.RunnerMemory), options), settings)
	command := runner.Command(node, script, settings.ShadowRunnerMemory)
	if nice, err := exec.LookPath("nice"); err == nil {
		command = append([]string{nice, "-n", shadowNiceness}, command...)
	}
	options.FirstStopped = true
	e.shadow = shadowSlot(runner.New(command, options), settings)

	own.Info(fmt.Sprintf(
		"TA Engine startup complete: rules from %s, %d day(s) of history, restart at %s UTC, measures kept %d day(s).",
		r.folder, settings.HistoryDays, settings.RestartTime, settings.MonitoringDays,
	))
	e.serve(ctx, r.ended)
	return nil
}

// serve runs the engine until ctx ends, says so, then lets go of what it holds.
func (e *engine) serve(ctx context.Context, say func()) {
	writing, end := context.WithCancel(context.WithoutCancel(ctx))
	var writer sync.WaitGroup
	writer.Go(func() { e.measured.run(writing) })
	e.run(ctx)
	say()
	e.measured.flush(flushWithin)
	end()
	writer.Wait()
	e.live.runner.Stop()
	e.shadow.runner.Stop()
}

func liveSlot(scripts scripts, settings pine.EngineSettings) *slot {
	return &slot{
		name: string(pine.Live), called: "Pine runner", setting: "runner_memory_mb", heap: settings.RunnerMemory, runner: scripts,
	}
}

func shadowSlot(scripts scripts, settings pine.EngineSettings) *slot {
	return &slot{
		name: string(pine.Shadow), called: "shadow rules' Pine runner", setting: "shadow_runner_memory_mb",
		heap: settings.ShadowRunnerMemory, runner: scripts,
	}
}

// internalToken is the token of what the services ask the web server, as the database has it now.
func internalToken(ctx context.Context, credentials *vault.Reader) (string, error) {
	read, err := credentials.Read(ctx, vault.InternalToken)
	if err != nil {
		return "", errors.New("CredentialsUnavailable")
	}
	token, err := credentials.WebTokens(read).Internal()
	if err != nil {
		return "", errors.New("NoWebServerToken")
	}
	return token, nil
}

// over says that the service ends, and what it could not start without: in the log, and to the operator once there is a way
// to.
func over(ctx context.Context, log *slog.Logger, operator *telegram.Sender, err error) error {
	if ctx.Err() != nil {
		err = nil // asked to stop, whatever that cut short: Python says nothing of a stop while it starts
	}
	if err != nil {
		log.Log(ctx, logging.LevelCritical, "Unhandled startup error: "+err.Error())
	}
	if err != nil && operator != nil {
		telling, end := context.WithTimeout(ctx, tellWithin)
		defer end()
		_ = operator.Send(telling, "TA Engine CRITICAL FAILURE: "+err.Error())
	}
	log.Info("--- Shutting down WATA TA Engine ---")
	return err
}

func isFile(path string) bool {
	there, err := os.Stat(path)
	return err == nil && there.Mode().IsRegular()
}

// idleEngine is an engine that has nothing to run. It stays up and says why: Docker would start one that ended again, for
// ever.
type idleEngine struct {
	journal interface {
		WriteEngineState(ctx context.Context, state postgres.EngineState) error
	}
	version string
	log     *slog.Logger
}

func (i idleEngine) run(ctx context.Context, state, why string) {
	i.log.Warn(why + " The TA engine stays idle.")
	started := pytime.Now()
	for ended := false; !ended; ended = pause.For(ctx, idleEvery) != nil {
		err := i.journal.WriteEngineState(ctx, postgres.EngineState{
			UpdatedAt: pytime.Now(), StartedAt: started, Version: i.version, State: state, Detail: why,
		})
		if err != nil {
			i.log.Debug("The engine's state could not be written: " + err.Error())
		}
	}
}
