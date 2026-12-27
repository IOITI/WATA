package elsewhere

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/process"
)

// other is the server that waits: a shell script stands for its programs.
type other struct {
	*Host

	socket string
	holds  atomic.Bool
	after  atomic.Int32 // the programs that ended there
	server *http.Server
	ended  context.CancelFunc
	// given stands before what answers how a program goes, when a test sets it before anything is asked.
	given func(w http.ResponseWriter, r *http.Request, answers http.Handler)
}

func waiting(t *testing.T, script string) *other {
	t.Helper()
	folder, err := os.MkdirTemp("", "away") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(folder) })
	o := &other{socket: filepath.Join(folder, "s")}
	o.holds.Store(true)
	o.Host = &Host{
		Version: "1.4.0", Log: slog.New(slog.DiscardHandler), Alone: time.Second, Folder: folder, After: func() { o.after.Add(1) },
		Database: func(_ context.Context, written string) (bool, error) { return o.holds.Load() && written == "0/17", nil },
		// Whoever copies the files is two days behind this program: only its own clock counts.
		Files: func(context.Context, string) (time.Time, error) { return time.Now().Add(-48 * time.Hour), nil },
		Hurry: func(context.Context, string) (time.Time, error) {
			return time.Now().Add(-48*time.Hour - time.Millisecond), nil
		},
		Start: func(name string, arguments []string, output string) (Child, error) {
			child, err := process.Start(append([]string{"/bin/sh", "-c", script, name}, arguments...), folder, output)
			if err != nil {
				return nil, err
			}
			return child, nil
		},
	}
	listener, err := new(net.ListenConfig).Listen(t.Context(), "unix", o.socket)
	if err != nil {
		t.Fatal(err)
	}
	ctx, end := context.WithCancel(t.Context())
	answers := o.Handler(ctx)
	o.server, o.ended = &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && o.given != nil {
			o.given(w, r, answers)
			return
		}
		answers.ServeHTTP(w, r)
	})}, end
	go func() { _ = o.server.Serve(listener) }()
	t.Cleanup(func() {
		end()
		_ = o.server.Close()
		o.Wait()
		left, _ := filepath.Glob(filepath.Join(folder, "wata-elsewhere-*"))
		if len(left) > 0 {
			t.Errorf("left there: %v", left)
		}
	})
	return o
}

// asks is a run to be made there: its folder, and what it printed.
func (o *other) asks(t *testing.T) (*Away, string, *strings.Builder) {
	t.Helper()
	run := filepath.Join(t.TempDir(), "20261226-101500-ab12cd")
	for name, text := range map[string]string{"request.json": "what is asked", "sources/one.pine": "a script", "status.json": "of the leader"} {
		at := filepath.Join(run, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	var said strings.Builder
	return &Away{
		Socket: o.socket, Version: "1.4.0", Program: "wata-backtest", Arguments: []string{"--run", run, "--data", "model:" + run + "/turbo_model.json"},
		Places: []string{run}, Database: "0/17", Files: []string{"settings"}, Output: &said, Lost: 2 * time.Second,
	}, run, &said
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Error(err)
	}
	return string(text)
}

func TestARunIsMadeThereAndBroughtBack(t *testing.T) {
	t.Parallel()
	o := waiting(t, `cat "$2/request.json" "$2/sources/one.pine" > "$2/summary.json"; mkdir "$2/more"; echo "$3 $4" > "$2/more/data"
		echo half > "$2/progress.json"; echo begun; sleep 1.3; echo whole > "$2/progress.json"; echo over; exit 3`)
	a, run, said := o.asks(t)
	a.Answer = filepath.Join(run, "summary.json") // which explains why it ends as it does
	halfway := make(chan string, 1)
	go func() {
		for end := time.Now().Add(1200 * time.Millisecond); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if text, err := os.ReadFile(filepath.Join(run, "progress.json")); err == nil {
				halfway <- string(text)
				return
			}
		}
		halfway <- "nothing"
	}()
	if err := os.WriteFile(filepath.Join(run, "status.json"), []byte("of the leader"), 0o600); err != nil {
		t.Fatal(err)
	}
	exit, err := a.Run(t.Context())
	if exit != 3 || err != nil || said.String() != "begun\nover\n" {
		t.Errorf("it ended with %d, %v, and said %q", exit, err, said)
	}
	if o.Wait(); o.after.Load() != 1 {
		t.Errorf("what follows was done %d times", o.after.Load())
	}
	if text := <-halfway; text != "half\n" {
		t.Errorf("on its way: %q", text)
	}
	if text := read(t, run, "summary.json"); text != "what is askeda script" {
		t.Errorf("its summary: %q", text)
	}
	if text := read(t, run, "progress.json"); text != "whole\n" {
		t.Errorf("its progress: %q", text)
	}
	data := read(t, run, "more", "data")
	if !strings.HasPrefix(data, "--data model:") || !strings.HasSuffix(data, "/0/"+filepath.Base(run)+"/turbo_model.json\n") || strings.Contains(data, run) {
		t.Errorf("its arguments there: %q", data)
	}
}

// A file that only the leader's console writes meanwhile is never written over by the one that was sent.
func TestWhatTheProgramDidNotTouchIsNotBroughtBack(t *testing.T) {
	t.Parallel()
	o := waiting(t, `sleep 1; echo x > "$2/summary.json"`)
	a, run, _ := o.asks(t)
	time.AfterFunc(400*time.Millisecond, func() { _ = os.WriteFile(filepath.Join(run, "status.json"), []byte("running"), 0o600) })
	if _, err := a.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if text := read(t, run, "status.json"); text != "running" {
		t.Errorf("the leader's own file: %q", text)
	}
}

func TestItRunsHereWhenItCannotThere(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct {
		script string
		but    func(o *other, a *Away)
		said   string
	}{
		"no server is ready":     {"", func(_ *other, a *Away) { a.Socket += "none" }, "The other server's console does not answer."},
		"it has another release": {"", func(o *other, _ *Away) { o.Version = "1.4.1" }, "This server's console runs 1.4.1, not 1.4.0."},
		"no program of these":    {"", func(_ *other, a *Away) { a.Program = "sh" }, `"sh" is not run here.`},
		// It may be that server's own fault: its copy changed under a query, its disk is full, its memory short.
		"it failed there": {"echo 'canceling statement due to conflict with recovery'; exit 1", func(*other, *Away) {}, "On the other one, it ended with code 1."},
		"it was killed":   {"kill -9 $$", func(_ *other, a *Away) { a.Answer = a.Places[0] + "/summary.json" }, "On the other one, it was stopped by the kernel"},
		"it says so":      {`echo wrong > "$2/summary.json"; exit 76`, func(_ *other, a *Away) { a.Answer = a.Places[0] + "/summary.json" }, "may be that server's doing"},
		// A script goes on without a series that it was not given, and ends as if all were well.
		"its database was cut": {`echo wrong > "$2/summary.json"`, func(o *other, a *Away) {
			var asked atomic.Int64
			o.Unbroken, a.Answer = func(context.Context) (string, error) { return strconv.FormatInt(asked.Add(1), 10), nil }, a.Places[0]+"/summary.json"
		}, "Its copy of the database did not go on all the while."},
		"its database is gone": {"exit 0", func(o *other, _ *Away) {
			var asked atomic.Bool
			o.Unbroken = func(context.Context) (string, error) {
				if asked.Swap(true) {
					return "", errors.New("connection refused")
				}
				return "", nil
			}
		}, "Its copy of the database did not go on all the while."},
		"its memory is short": {"", func(o *other, a *Away) {
			o.Memory, a.Room = func() (process.Usage, bool) { return process.Usage{Used: 900 << 20, Limit: 1000 << 20}, true }, 200
		}, "Its console has 100 MB of memory free, and 200 are needed."},
		"the server is lost": {"sleep 30", func(o *other, _ *Away) { time.AfterFunc(time.Second, func() { _ = o.server.Close() }) }, "connect"},
		"it takes the lead":  {"sleep 30", func(o *other, _ *Away) { time.AfterFunc(time.Second, o.ended) }, "The other server knows nothing of it any more."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := waiting(t, one.script)
			a, _, said := o.asks(t)
			one.but(o, a)
			if _, err := a.Run(t.Context()); !errors.Is(err, ErrHere) || !strings.Contains(said.String(), one.said) {
				t.Errorf("%v, and it said %q", err, said)
			}
			if _, err := os.Stat(a.Answer); a.Answer != "" && err == nil {
				t.Error("what it answered there would be read as this server's answer")
			}
		})
	}
}

// piecewise writes an answer a few bytes at a time, and may stop short of its end.
type piecewise struct {
	http.ResponseWriter

	pause time.Duration
	most  int // bytes; 0: all of them
	wrote int
}

func (p *piecewise) Write(text []byte) (int, error) {
	for at := 0; at < len(text); at += 4096 {
		piece := text[at:min(at+4096, len(text))]
		if p.most > 0 && p.wrote+len(piece) > p.most {
			return at, errors.New("the way is cut")
		}
		if _, err := p.ResponseWriter.Write(piece); err != nil {
			return at, err
		}
		p.wrote += len(piece)
		_ = http.NewResponseController(p.ResponseWriter).Flush()
		time.Sleep(p.pause)
	}
	return len(text), nil
}

// large is a file that is there whole at once: one that is looked at while it is written is sent again once it is.
const large = `head -c 60000 /dev/zero > "$2.part"; mv "$2.part" "$2/data"; echo done > "$2/summary.json"; echo over`

// What takes long to cross is waited for, as long as it comes.
func TestALongAnswerComesWhole(t *testing.T) {
	t.Parallel()
	o := waiting(t, large)
	var sent atomic.Int32
	o.given = func(w http.ResponseWriter, r *http.Request, answers http.Handler) {
		p := &piecewise{ResponseWriter: w, pause: 100 * time.Millisecond}
		if answers.ServeHTTP(p, r); p.wrote > 60000 {
			sent.Add(1)
		}
	}
	a, run, said := o.asks(t)
	a.Silent = 600 * time.Millisecond // the answer takes 1.5 s, more than anybody goes unheard here
	exit, err := a.Run(t.Context())
	if exit != 0 || err != nil || said.String() != "over\n" || sent.Load() != 1 || len(read(t, run, "data")) != 60000 {
		t.Errorf("it ended with %d, %v, said %q, and was sent %d times", exit, err, said, sent.Load())
	}
}

// An answer that is cut on its way is asked for again, whether the cut can be seen or not, and not for ever.
func TestAnAnswerThatIsCutIsNoAnswer(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct {
		cuts   int32
		seen   bool
		wanted error
	}{
		"once":                       {1, true, nil},
		"twice, as if it were whole": {2, false, nil},
		"each time":                  {1000, true, ErrHere},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := waiting(t, large)
			var cut atomic.Int32
			o.given = func(w http.ResponseWriter, r *http.Request, answers http.Handler) {
				if cut.Load() >= one.cuts {
					answers.ServeHTTP(w, r)
					return
				}
				p := &piecewise{ResponseWriter: w, most: 30000}
				defer func() {
					if p.wrote > 4096 {
						cut.Add(1)
					}
					if broken := recover(); broken != nil && one.seen {
						panic(broken)
					}
				}()
				answers.ServeHTTP(p, r)
			}
			a, run, said := o.asks(t)
			a.Lost = time.Minute // it is there all the time
			exit, err := a.Run(t.Context())
			if exit != 0 || !errors.Is(err, one.wanted) {
				t.Errorf("it ended with %d, %v, and said %q", exit, err, said)
			}
			if one.wanted == nil && (len(read(t, run, "data")) != 60000 || read(t, run, "summary.json") != "done\n" || said.String() != "over\n") {
				t.Errorf("not all came, and it said %q", said)
			}
			if one.wanted != nil && cut.Load() != mostCut {
				t.Errorf("it was asked for %d times", cut.Load())
			}
		})
	}
}

// A run without one of its files would read as a run that is done.
func TestAFileThatCannotBeReadThereIsNoRunThatEnded(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	o := waiting(t, `echo x > "$2/summary.json"; echo x > "$2/trades.json"; chmod 000 "$2/trades.json"`)
	a, _, said := o.asks(t)
	if _, err := a.Run(t.Context()); !errors.Is(err, ErrHere) || !strings.Contains(said.String(), "What it wrote cannot be read") {
		t.Errorf("%v, and it said %q", err, said)
	}
}

func TestItWaitsForTheCopy(t *testing.T) {
	t.Parallel()
	o := waiting(t, "exit 0")
	o.holds.Store(false)
	a, _, _ := o.asks(t)
	time.AfterFunc(1500*time.Millisecond, func() { o.holds.Store(true) })
	began := time.Now()
	if exit, err := a.Run(t.Context()); exit != 0 || err != nil || time.Since(began) < 1500*time.Millisecond {
		t.Errorf("it ended with %d, %v after %s", exit, err, time.Since(began))
	}
}

func TestItDoesNotWaitLongerThanItMay(t *testing.T) {
	t.Parallel()
	o := waiting(t, "exit 0")
	o.holds.Store(false)
	a, _, said := o.asks(t)
	a.Within = 300 * time.Millisecond
	began := time.Now()
	if _, err := a.Run(t.Context()); !errors.Is(err, ErrHere) || !strings.Contains(said.String(), "does not hold yet what the leader has") ||
		time.Since(began) > 4*time.Second {
		t.Errorf("%v after %s, and it said %q", err, time.Since(began), said)
	}
}

func TestItIsStoppedThere(t *testing.T) {
	t.Parallel()
	o := waiting(t, "exec sleep 30")
	a, _, _ := o.asks(t)
	ctx, stop := context.WithCancel(t.Context())
	time.AfterFunc(time.Second, stop)
	began := time.Now()
	exit, err := a.Run(ctx)
	// Given up on, it would end with an error; left alone, after 30 s.
	if exit != -process.Exit(syscall.SIGTERM) || err != nil || time.Since(began) > 15*time.Second {
		t.Errorf("it ended with %d, %v after %s", exit, err, time.Since(began))
	}
}

// One that nobody asks after is ended, before the other side runs it again.
func TestNothingGoesOnForNobody(t *testing.T) {
	t.Parallel()
	o := waiting(t, "exec sleep 30")
	a, _, _ := o.asks(t)
	a.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", a.Socket)
	}}}
	if _, err := a.sends(t.Context()); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { o.Wait(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("it still runs")
	}
	if aloneAfter >= lostAfter {
		t.Error("it could run on both servers at once")
	}
}

func TestNothingIsWrittenOutOfItsPlaces(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	places := []string{filepath.Join(folder, "run"), filepath.Join(folder, "run.json")}
	for _, name := range []string{"0/run/../../x", "0/other/x", "2/run/x", "x", "-1/run/x", "/etc/x"} {
		if err := keeps(places, name, strings.NewReader("x")); err == nil {
			t.Errorf("%q was taken", name)
		}
	}
	if err := errors.Join(os.Mkdir(places[0], 0o700), os.Symlink(t.TempDir(), filepath.Join(places[0], "out"))); err != nil {
		t.Fatal(err)
	}
	if err := keeps(places, "0/run/out/x", strings.NewReader("x")); err == nil {
		t.Error("it was written through a link")
	}
	if to := inPlaces("--a "+places[1]+" "+places[0]+"/b", places, false); to != "--a {place:1} {place:0}/b" {
		t.Errorf("in places: %q", to)
	}
}
