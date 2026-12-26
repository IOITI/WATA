package program

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
	"github.com/IOITI/wata/internal/vault"
)

// As a program of its own, this test is a service that takes a moment to finish what it has in hand.
func TestMain(m *testing.M) {
	if os.Getenv("PROGRAM_TEST") == "" {
		os.Exit(m.Run())
	}
	os.Exit(Run("wata-test", func(ctx context.Context, _ *config.Config, log *logging.Log) error {
		log.Info("WATA test is running")
		fmt.Println("running")
		<-ctx.Done()
		if os.Getenv("PROGRAM_TEST") == "endless" {
			fmt.Println("told")
			select {}
		}
		if os.Getenv("PROGRAM_TEST") == "at once" {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
		log.Info("WATA test stopped")
		return nil
	}))
}

// aConfiguration is the tests' own, its logs in a folder of this test.
func aConfiguration(t *testing.T, change func(*pyjson.Object)) (path, logs string) {
	t.Helper()
	content, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	path, logs = filepath.Join(folder, "config.json"), filepath.Join(folder, "log")
	settings := value.(*pyjson.Object)
	settings.Get("logging").(*pyjson.Object).Set("persistant", pyjson.Obj("log_path", logs))
	if change != nil {
		change(settings)
	}
	if err := os.WriteFile(path, pyjson.MustMarshal(settings, pyjson.Style{}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, logs
}

func written(t *testing.T, logs, application string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(logs, application, application+".log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestAServiceFinishesWhatItHasInHandOnceDockerStopsIt(t *testing.T) {
	path, logs := aConfiguration(t, nil)
	program := exec.Command(os.Args[0])
	program.Env = append(os.Environ(), "PROGRAM_TEST=1", "WATA_CONFIG_PATH="+path)
	out, err := program.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := program.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = program.Process.Kill() })
	if _, err := io.ReadFull(out, make([]byte, len("running"))); err != nil {
		t.Fatal(err)
	}
	for range 2 { // told twice, it does not hurry
		if err := program.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
	}
	if err := program.Wait(); err != nil {
		t.Errorf("its exit code is not 0: %v", err)
	}
	said := written(t, logs, "wata-test")
	for _, line := range []string{" - INFO - root - -------------------------------- Started wata-test application\n", " - INFO - root - WATA test is running\n", " - INFO - root - WATA test stopped\n"} {
		if !strings.Contains(said, line) {
			t.Errorf("no line %q in\n%s", line, said)
		}
	}
}

// member is a program of a server that is one of several, and what decides whether it leads.
type member struct {
	*exec.Cmd
	t      *testing.T
	folder string // of the lease
	logs   string
	out    *bufio.Reader
	wrong  *bytes.Buffer // read once it has ended
}

func aMember(t *testing.T, does string) *member {
	t.Helper()
	path, logs := aConfiguration(t, nil)
	m := &member{Cmd: exec.Command(os.Args[0]), t: t, folder: t.TempDir(), logs: logs, wrong: &bytes.Buffer{}}
	m.Env = append(os.Environ(), "PROGRAM_TEST="+does, "WATA_CONFIG_PATH="+path, "WATA_CLUSTER=on", "WATA_LEASE_DIR="+m.folder,
		"GORACE=atexit_sleep_ms=0") // the race detector's own second at the end of a program is not the program's
	m.Stderr = m.wrong
	out, err := m.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	m.out = bufio.NewReader(out)
	return m
}

func (m *member) begin() {
	m.t.Helper()
	if err := m.Start(); err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() { _ = m.Process.Kill() })
}

// leads writes that its server does for so long, or that another one does.
func (m *member) leads(long time.Duration) {
	m.t.Helper()
	now, err := lease.Clock()
	if err != nil {
		m.t.Fatal(err)
	}
	boot, err := lease.Boot()
	if err != nil {
		m.t.Fatal(err)
	}
	state := lease.State{Server: "srv2", Leader: "srv1", Term: 4}
	if long > 0 {
		state = lease.State{Server: "srv2", Leader: "srv2", Term: 5, Leads: true, Until: now + long, Boot: boot}
	}
	if err := lease.Write(m.folder, state); err != nil {
		m.t.Fatal(err)
	}
}

func (m *member) says(line string) {
	m.t.Helper()
	if said, err := m.out.ReadString('\n'); err != nil || said != line+"\n" {
		m.t.Fatalf("it says %q, not %q: %v", said, line, err)
	}
}

// ends waits for its end, and gives how long that took.
func (m *member) ends(code int) time.Duration {
	m.t.Helper()
	began := time.Now()
	_ = m.Wait()
	if m.ProcessState.ExitCode() != code {
		m.t.Errorf("its exit code is %d, not %d: %s", m.ProcessState.ExitCode(), code, m.wrong)
	}
	return time.Since(began)
}

func TestAServiceBeginsOnceItsServerLeadsAndEndsWithItsLead(t *testing.T) {
	t.Parallel()
	m := aMember(t, "1")
	m.leads(0)
	m.begin()
	time.Sleep(500 * time.Millisecond)
	if _, err := os.Stat(m.logs); err == nil {
		t.Error("it began while another server leads")
	}
	m.leads(time.Minute)
	m.says("running")
	m.leads(0)
	if long := m.ends(1); long > inHand {
		t.Errorf("it took %v to finish what takes a tenth of a second", long)
	}
	for _, line := range []string{"wata-test: Waiting for the lead. srv1 leads, not this server (srv2).\n", "wata-test ended: srv1 leads, not this server (srv2).\n"} {
		if !strings.Contains(m.wrong.String(), line) {
			t.Errorf("no line %q in\n%s", line, m.wrong)
		}
	}
	said := written(t, m.logs, "wata-test")
	for _, line := range []string{"This server leads (term 5): wata-test begins.\n", "wata-test ends, and waits for the lead: srv1 leads, not this server (srv2).\n", "WATA test stopped\n"} {
		if !strings.Contains(said, line) {
			t.Errorf("no line %q in\n%s", line, said)
		}
	}
}

// A service that has nothing in hand ends as fast as why it ends is written: that is in its log all the same, and is the last
// thing that Docker hears of it.
func TestWhyAServiceEndsIsSaidHoweverFastItDoes(t *testing.T) {
	t.Parallel()
	for range 12 {
		m := aMember(t, "at once")
		m.leads(time.Minute)
		m.begin()
		m.says("running")
		m.leads(0)
		m.ends(1)
		if said := written(t, m.logs, "wata-test"); strings.Count(said, "wata-test ends, and waits for the lead: srv1 leads") != 1 {
			t.Errorf("its log says\n%s", said)
		}
		if !strings.HasSuffix(m.wrong.String(), "wata-test ended: srv1 leads, not this server (srv2).\n") {
			t.Errorf("it says\n%s", m.wrong)
		}
	}
}

func TestAServiceThatWaitsForTheLeadStopsAtOnceOnDockersStop(t *testing.T) {
	t.Parallel()
	m := aMember(t, "1") // without a file at all
	m.begin()
	time.Sleep(500 * time.Millisecond)
	if err := m.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if long := m.ends(0); long > time.Second {
		t.Errorf("it took %v", long)
	}
	if !strings.Contains(m.wrong.String(), "Waiting for the lead. Nothing says that this server leads") {
		t.Errorf("it says\n%s", m.wrong)
	}
}

// Whatever a service does, it is gone before another server may trade: told by the end of its lead, or by Docker's stop before
// that, which gives it a minute.
func TestAServiceThatDoesNotFinishIsGoneSoonAfterItsLead(t *testing.T) {
	t.Parallel()
	for name, stopped := range map[string]bool{"told by the end of its lead": false, "told by Docker's stop": true} {
		m := aMember(t, "endless")
		m.leads(time.Minute)
		m.begin()
		m.says("running")
		if stopped {
			if err := m.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			m.says("told")
		}
		m.leads(time.Nanosecond)
		if long := m.ends(1); long < inHand-100*time.Millisecond || long > inHand+time.Second {
			t.Errorf("%s: it is gone after %v", name, long)
		}
		if !strings.Contains(m.wrong.String(), "wata-test ended: The lead of this server ended ") {
			t.Errorf("%s: it says\n%s", name, m.wrong)
		}
	}
}

func TestWhatKeepsAServiceFromStartingIsSaid(t *testing.T) {
	const password = "a-password-of-the-queue"
	never := func(context.Context, *config.Config, *logging.Log) error {
		t.Error("the service ran")
		return nil
	}
	sound, _ := aConfiguration(t, func(c *pyjson.Object) {
		c.Set("rabbitmq", pyjson.Obj("hostname", "nowhere", "authentication", pyjson.Obj("username", "wata", "password", password)))
	})
	wrong, _ := aConfiguration(t, func(c *pyjson.Object) { c.Delete("trade") })
	noLog, logs := aConfiguration(t, nil)
	if err := os.WriteFile(logs, nil, 0o600); err != nil { // a file where its folder would be
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		path    string
		service Service
		code    int
		said    string
	}{
		"no configuration named":      {"", never, 10, "FATAL: WATA_CONFIG_PATH not set\n"},
		"a configuration not there":   {filepath.Join(t.TempDir(), "none.json"), never, 1, "wata-test ended: "},
		"a configuration refused":     {wrong, never, 1, "wata-test ended: "},
		"a log that cannot be opened": {noLog, never, 1, "wata-test ended: the log "},
		"a service that cannot start": {sound, func(context.Context, *config.Config, *logging.Log) error {
			return errors.New("RabbitMQ refuses " + password)
		}, 1, "wata-test ended: RabbitMQ refuses ***"},
		"a service that is done": {sound, func(context.Context, *config.Config, *logging.Log) error { return nil }, 0, ""},
	} {
		var said bytes.Buffer
		code := run(t.Context(), c.path, "wata-test", nil, c.service, &said)
		if code != c.code || !strings.Contains(said.String(), c.said) || strings.Contains(said.String(), password) {
			t.Errorf("%s: %d, and said %q", name, code, said.String())
		}
	}
}

func TestWhatTheConfigurationWarnsOfIsSaidBeforeTheLogIsOpen(t *testing.T) {
	const warning = "Logging format not specified, using default format"
	path, logs := aConfiguration(t, nil)
	var said bytes.Buffer
	code := run(t.Context(), path, "wata-test", nil, func(context.Context, *config.Config, *logging.Log) error { return nil }, &said)
	if code != 0 || said.String() != warning+"\n" {
		t.Errorf("%d, and said %q", code, said.String())
	}
	if strings.Contains(written(t, logs, "wata-test"), warning) {
		t.Error("the log says it too, which Python's does not")
	}
}

func TestTheKeysAreTheContainersOrThoseATestNames(t *testing.T) {
	c, err := config.Load("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	log := &logging.Log{Logger: slog.New(slog.DiscardHandler), Secrets: &logging.Secrets{}}
	db, err := postgres.FromConfig(c, log.Logger)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for given, folder := range map[string]string{"": vault.KeysFolder, "/keys/of/a/test": "/keys/of/a/test"} {
		t.Setenv("WATA_KEYS_DIR", given)
		reader := Credentials("telegram", db, c, log)
		if reader.Keys.Folder != folder || reader.Role != "telegram" || reader.Config != c || reader.Secrets != log.Secrets || reader.Log != log.Logger || reader.Rows == nil {
			t.Errorf("%q: %+v", given, reader)
		}
	}
}

func TestAServiceIsHeardAsOftenAsPythons(t *testing.T) {
	type question struct {
		Every, Silent int
		Within        reference.Float
	}
	reference.Each(t, "heartbeat", func(q question) error {
		if beatEvery.Seconds() != float64(q.Every) || beatWithin.Seconds() != float64(q.Within) || SilentAfter.Seconds() != float64(q.Silent) {
			return reference.Different("the heartbeat", []time.Duration{beatEvery, beatWithin, SilentAfter}, q)
		}
		return nil
	})
}

func TestAServiceBeatsAtOnceThenEveryFifteenSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type beat struct {
			after            time.Duration
			service, version string
			figures          string
		}
		var beats []beat
		var said bytes.Buffer
		began, seen := time.Now(), 0
		ctx, stop := context.WithCancel(t.Context())
		heart := Heartbeat{
			Service: "trader", Version: "1.2.3", Log: slog.New(slog.NewTextHandler(&said, nil)),
			Figures: func() *pyjson.Object { seen++; return pyjson.Obj("seen", seen) },
			Write: func(ctx context.Context, service string, started time.Time, version string, figures *pyjson.Object) error {
				beats = append(beats, beat{time.Since(began), service, version, string(pyjson.MustMarshal(figures, pyjson.Style{}))})
				if !started.Equal(began) {
					t.Errorf("started at %s, not %s", started, began)
				}
				switch len(beats) {
				case 2: // the database does not answer
					<-ctx.Done()
					return ctx.Err()
				case 4: // the service stops while a beat is written
					stop()
					<-ctx.Done()
					return ctx.Err()
				}
				return nil
			},
		}
		heart.Run(ctx)
		want := []beat{
			{0, "trader", "1.2.3", `{"seen": 1}`}, {15 * time.Second, "trader", "1.2.3", `{"seen": 2}`},
			{35 * time.Second, "trader", "1.2.3", `{"seen": 3}`}, {50 * time.Second, "trader", "1.2.3", `{"seen": 4}`},
		}
		if !slices.Equal(beats, want) {
			t.Errorf("%v", beats)
		}
		if strings.Count(said.String(), "\n") != 1 || !strings.Contains(said.String(), `level=WARN msg="Could not write the heartbeat of trader: TimeoutError" logger=src.heartbeat`) {
			t.Errorf("%s", said.String())
		}

		// Stopped between two beats, it writes no more.
		ctx, stop = context.WithTimeout(t.Context(), 20*time.Second)
		defer stop()
		beats = make([]beat, 4)
		began = time.Now()
		heart.Run(ctx)
		if len(beats) != 6 || time.Since(began) != 20*time.Second {
			t.Errorf("%d beats in %s", len(beats)-4, time.Since(began))
		}
	})
}

func TestWhatIsInHandHasSomeTimeToFinish(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type key struct{}
		began := time.Now()
		ctx, stop := context.WithTimeout(context.WithValue(t.Context(), key{}, "kept"), 10*time.Second)
		defer stop()
		finishing, cancel := Grace(ctx, 7*time.Second)
		if finishing.Value(key{}) != "kept" {
			t.Error("it is not ctx's own")
		}
		<-finishing.Done()
		if took := time.Since(began); took != 17*time.Second {
			t.Errorf("it ended after %s", took)
		}
		cancel()

		// Finished before that, it ends at once, whether ctx has ended or not.
		for _, over := range []bool{false, true} {
			ctx, stop := context.WithCancel(t.Context())
			finishing, cancel := Grace(ctx, time.Minute)
			if over {
				stop()
				synctest.Wait()
			}
			if finishing.Err() != nil {
				t.Errorf("over %v: it ended", over)
			}
			cancel()
			if finishing.Err() == nil {
				t.Errorf("over %v: it goes on", over)
			}
			stop()
		}
	})
}
