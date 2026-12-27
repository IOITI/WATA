package agent

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/replica"
)

// hasConsole gives a server the folder that its console has in common with its agent.
func (s *server) hasConsole() {
	s.t.Helper()
	s.console = filepath.Join(s.folder, "k")
	for _, one := range []string{"agent", "own"} {
		if err := os.MkdirAll(filepath.Join(s.console, one), 0o700); err != nil {
			s.t.Fatal(err)
		}
	}
}

func through(at string) *http.Client {
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", at)
	}}}
}

func (s *server) asks(path string, asked, into any) error {
	return call(s.t.Context(), through(filepath.Join(s.console, consoleAgent)), path, asked, into)
}

// page is what the console of this server's folder shows, reached by a socket.
func (s *server) page(socket string) string {
	r, err := http.NewRequestWithContext(s.t.Context(), http.MethodGet, "http://wata/", nil)
	if err != nil {
		s.t.Fatal(err)
	}
	answer, err := through(filepath.Join(s.console, socket)).Do(r)
	if err != nil {
		return ""
	}
	defer answer.Body.Close()
	text, _ := io.ReadAll(answer.Body)
	return string(text)
}

func (s *server) shows(text string) {
	s.t.Helper()
	socket, err := new(net.ListenConfig).Listen(s.t.Context(), "unix", filepath.Join(s.console, consoleOwn))
	if err != nil {
		s.t.Fatal(err)
	}
	pages := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, text) }), ReadHeaderTimeout: time.Second}
	go func() { _ = pages.Serve(socket) }()
	s.t.Cleanup(func() { _ = pages.Close() })
}

func TestTheConsoleOfAServerThatWaitsIsTheLeaders(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	a.hasConsole()
	b.hasConsole()
	a.host, b.host = &box{}, &box{}
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	a.creates(ByBucket)
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(bucket, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return a.state().Ready == "srv2" && b.state().Leader == "srv1" })

	a.shows("srv1's page")
	b.shows("srv2's page")
	if page := b.page(consoleLeader); page != "srv1's page" {
		t.Errorf("%q", page)
	}
	if page := a.page(consoleLeader); page != "" {
		t.Errorf("the leader is led to itself: %q", page)
	}

	// What each knows of the other's machine, and of what it would do.
	until(t, "srv1 knows how srv2 is", func() bool {
		var s State
		if err := a.asks("/state", struct{}{}, &s); err != nil {
			return false
		}
		own := s.Reached["srv2"].Own
		return s.Machine != nil && own != nil && own.Machine != nil && own.Machine.DiskFree == 74 && own.Online && own.Refusal == "" && own.Vote.By == ByBucket
	})
	if ahead := a.state().Reached["srv2"].Ahead; ahead < -500 || ahead > 500 {
		t.Errorf("one machine has two clocks: %d ms", ahead)
	}

	// It may not ask for what is none of its business.
	if err := a.asks("/nothing", struct{}{}, nil); err == nil || !strings.Contains(err.Error(), "may not ask") {
		t.Errorf("%v", err)
	}
	if err := a.asks("/hold", switched{true}, nil); err != nil || !a.state().Hold {
		t.Errorf("%v", err)
	}
	if err := a.asks("/hold", switched{false}, nil); err != nil {
		t.Error(err)
	}
	until(t, "the lead is given", func() bool { return a.asks("/give", named{"srv2"}, nil) == nil })
	until(t, "srv2 leads", b.acts)
	until(t, "srv1's console is srv2's", func() bool { return a.page(consoleLeader) == "srv2's page" })
}

func TestAClusterIsSetUpFromTheConsole(t *testing.T) {
	t.Parallel()
	s := newServer(t, "srv1")
	s.hasConsole()
	folder := filepath.Join(s.folder, "cluster")
	ran := make(chan string, 20)
	p := places{base: s.base, folder: folder, lease: s.lease, console: s.console, postgres: t.TempDir(), host: func() Host { return &box{} }, lookEvery: 20 * time.Millisecond, listen: s.address,
		shows: func(_ context.Context, out io.Writer, name string, arguments ...string) error {
			ran <- strings.Join(append([]string{name}, arguments...), " ")
			_, _ = io.WriteString(out, "done\n")
			return nil
		}}
	begun := &begins{}
	begun.do = func(ctx context.Context, force bool) error { return p.starts(ctx, begun, force) }
	idle := make(chan error, 1)
	go func() { idle <- p.idles(t.Context(), "1.3.0", begun) }()

	var now State
	until(t, "the agent answers", func() bool { return s.asks("/state", struct{}{}, &now) == nil })
	if !now.Alone || now.Release != "1.3.0" || now.Beginning != nil {
		t.Errorf("%+v", now)
	}
	if err := s.asks("/hold", switched{true}, nil); err == nil || !strings.Contains(err.Error(), "in no cluster") {
		t.Errorf("%v", err)
	}
	for _, wrong := range []cluster.Creating{{Name: "srv1", Address: s.address, VoteBy: "nobody"}, {Name: "Not A Name", Address: s.address, VoteBy: ByServers}, {Name: "srv1", Address: s.address, VoteBy: ByBucket}} {
		if err := s.asks("/create", wrong, nil); err == nil {
			t.Errorf("%+v is taken", wrong)
		}
	}
	if err := s.asks("/create", cluster.Creating{Name: "srv1", Address: s.address, VoteBy: ByServers}, nil); err != nil {
		t.Fatal(err)
	}
	if err := <-idle; err != nil {
		t.Fatal(err)
	}

	// The agent of the cluster follows, and says how far the server is.
	ctx, end := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	data := &copying{all: map[string]*made{}}
	go func() {
		ended <- Run(ctx, Options{Folder: folder, Base: s.base, Lease: s.lease, Release: "1.3.0", Log: slog.New(slog.NewTextHandler(s.log, nil)), Timing: swift, Database: s.database(data.has("srv1", true)),
			Outside: func(context.Context) Outside { return Outside{Internet: true, Saxo: true} }, Host: &box{}, Console: s.console, Begins: begun})
	}()
	var state State
	until(t, "it leads, in its place", func() bool {
		state = State{}
		return s.asks("/state", struct{}{}, &state) == nil && state.Leads && state.Beginning != nil && state.Beginning.Done
	})
	if state.Beginning.Error != "" || !slices.Contains(state.Beginning.Lines, "done") {
		t.Errorf("%+v", state.Beginning)
	}
	if first := <-ran; first != "watadeploy gate on" {
		t.Errorf("first of all: %s", first)
	}
	// Asked again, it is done again.
	if err := s.asks("/start", switched{}, nil); err != nil {
		t.Error(err)
	}
	until(t, "done again", func() bool { return s.asks("/state", struct{}{}, &state) == nil && state.Beginning.Done })
	end()
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

func TestNoLinkOfAContainersIsFollowed(t *testing.T) {
	t.Parallel()
	folder, err := os.MkdirTemp("", "wc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(folder) })
	docker, link, plain := filepath.Join(folder, "docker.sock"), filepath.Join(folder, "admin.sock"), filepath.Join(folder, "plain")
	socket, err := new(net.ListenConfig).Listen(t.Context(), "unix", docker)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	go func() {
		for {
			c, err := socket.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, "docker\n")
		}
	}()
	if err := os.Symlink(docker, link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plain, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{link, plain, filepath.Join(folder, "nothing")} {
		if c, err := replica.Socket(t.Context(), at); err == nil {
			_ = c.Close()
			t.Errorf("%s was opened", at)
		}
	}
	c, err := replica.Socket(t.Context(), docker)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if line, _ := bufio.NewReader(c).ReadString('\n'); line != "docker\n" {
		t.Errorf("%q", line)
	}
}
