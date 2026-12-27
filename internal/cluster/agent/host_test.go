package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/replica"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/lease"
)

// box is a server's containers and firewall, made up.
type box struct {
	mu       sync.Mutex
	ungated  []string
	noWays   bool
	stopped  []string
	admitted [][]string
}

func (b *box) Ungated(context.Context) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.ungated), nil
}
func (b *box) Stop(_ context.Context, names []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopped, b.ungated = append(b.stopped, names...), nil
	return nil
}
func (b *box) Ways(context.Context) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.noWays, nil
}
func (b *box) Admits(_ context.Context, from []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.admitted = append(b.admitted, slices.Clone(from))
	return nil
}
func (b *box) Machine(context.Context) (Machine, error) {
	return Machine{DiskFree: 74, Containers: []Container{{Name: "trader1", State: "running", Release: "1.3.0", Since: "Up 3 hours"}}}, nil
}
func (b *box) set(ungated []string, noWays bool) {
	b.mu.Lock()
	b.ungated, b.noWays = ungated, noWays
	b.mu.Unlock()
}
func (b *box) seen() (stopped []string, admitted [][]string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.stopped), slices.Clone(b.admitted)
}

func TestNothingTradesUnaskedBesideTheLeader(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	here, there := &box{ungated: []string{"trader1"}}, &box{}
	a.host, b.host = here, there
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	a.keepsFile(".env", "# mine\nPOSTGRES_PASSWORD='p w'\nAPI_DOMAIN=one.example\nADMIN_DOMAIN=one.example\nADMIN_PORT=0.0.0.0:8443\n")
	a.creates(ByBucket)
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	if err := a.tell("/invite", nil, nil); err == nil || !strings.Contains(err.Error(), "trader1") {
		t.Errorf("another is invited while a program here would trade beside it: %v", err)
	}
	here.set(nil, true)
	if err := a.tell("/invite", nil, nil); err == nil || !strings.Contains(err.Error(), "cannot be copied") {
		t.Errorf("%v", err)
	}
	here.set(nil, false)
	b.comes(a, false)
	b.run(bucket, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return a.state().Ready == "srv2" })

	// The firewall was opened for the newcomer, then to the other server alone.
	until(t, "the firewall is closed again", func() bool {
		_, admitted := here.seen()
		return len(admitted) >= 3 && len(admitted[len(admitted)-2]) == 0 && slices.Equal(admitted[len(admitted)-1], []string{"127.0.0.1"})
	})

	until(t, "srv2 has the common part of .env", func() bool { return b.file(".env") != "" })
	if text := b.file(".env"); text != "POSTGRES_PASSWORD='p w'\nADMIN_PORT=0.0.0.0:8443\nAPI_DOMAIN=127.0.0.1\nADMIN_DOMAIN=127.0.0.1\n" {
		t.Errorf("%s", text)
	}

	// A release from before the cluster is started on the server that waits: it would trade.
	there.set([]string{"trader1"}, false)
	here.set([]string{"web_server1"}, false)
	until(t, "it is stopped", func() bool { stopped, _ := there.seen(); return slices.Equal(stopped, []string{"trader1"}) })
	if stopped, _ := here.seen(); len(stopped) > 0 {
		t.Errorf("stopped on the server that leads: %s", stopped)
	}

	// The agent of the server that leads is made again, as each update does: what trades there never notices.
	hands, over := make(chan bool, 1), make(chan struct{})
	go func() {
		for always := true; ; {
			select {
			case <-over:
				hands <- always
				return
			case <-time.After(5 * time.Millisecond):
				always = always && a.acts()
			}
		}
	}()
	a.stop()
	a.run(bucket, data.has("srv1", true))
	until(t, "the new agent renews the lead", func() bool { s := a.state(); return s.Leads && s.Term == 1 })
	close(over)
	if !<-hands {
		t.Error("the lead was not taken up by the agent that followed")
	}
}

func TestALeadThatIsOverIsNotTakenUp(t *testing.T) {
	t.Parallel()
	now := 10 * time.Second
	left := lease.State{Server: "a", Leader: "a", Leads: true, Term: 4, Until: 12 * time.Second}
	led := func(leader string, term int64) *cluster.Rules {
		r := cluster.New("a", now, swift, func() string { return "x" })
		if leader != "" {
			r.Saw(now, cluster.Document{Cluster: "c", Serial: 9, Leader: leader, Term: term, Members: []cluster.Member{{Name: "a"}, {Name: "b"}}})
		}
		return r
	}
	for name, one := range map[string]struct {
		rules *cluster.Rules
		now   time.Duration
		o     cluster.Orders
		up    bool
	}{
		"not read yet":        {rules: led("", 0), now: now, up: true},
		"still its lead":      {rules: led("a", 4), now: now, up: true},
		"another leads":       {rules: led("b", 5), now: now},
		"a later term":        {rules: led("a", 5), now: now},
		"it ran out":          {rules: led("a", 4), now: left.Until},
		"it is given":         {rules: led("a", 4), now: now, o: cluster.Orders{Release: true}},
		"renewed by this one": {rules: led("a", 4), now: now, o: cluster.Orders{Leads: true}},
	} {
		a := &Agent{rules: one.rules, inherited: left, settings: Settings{Name: "a"}}
		if up := a.takesUp(one.now, one.o); up != one.up || (!up && a.inherited.Leads) {
			t.Errorf("%s: %t", name, up)
		}
	}
}

// commands keeps the commands that a server was asked to run, and answers them.
type commands struct {
	ran  []string
	says func(line string) (string, error)
}

func (c *commands) run(_ context.Context, name string, arguments ...string) (string, error) {
	line := strings.Join(append([]string{name}, arguments...), " ")
	c.ran = append(c.ran, line)
	if c.says == nil {
		return "", nil
	}
	return c.says(line)
}

func TestTheContainersThatWouldNotAsk(t *testing.T) {
	t.Parallel()
	c := &commands{says: func(line string) (string, error) {
		if strings.HasPrefix(line, "docker ps") {
			return "1\n2", nil
		}
		return strings.Join([]string{
			"/trader1|wata-base:1.2.0|WATA_APP_ROLE=trader|WATA_RUNTIME=go", "/web_server1|wata-base:1.3.0|WATA_APP_ROLE=web_server|WATA_CLUSTER=on",
			"/scheduler1|wata-base:1.3.0|WATA_APP_ROLE=scheduler|WATA_CLUSTER=", "/service_control1|wata-base:1.3.0|WATA_APP_ROLE=service_control",
			"/postgres|postgres:16-alpine", "/other|theirs:1",
			"/eager_curie|wata-base:1.4.0", "/wata-trader1-run-5|wata-base:1.4.0|WATA_APP_ROLE=trader|WATA_CLUSTER=on", // a deploy's own, and a command's
		}, "\n"), nil
	}}
	names, err := linux{run: c.run}.Ungated(t.Context())
	if err != nil || !slices.Equal(names, []string{"scheduler1", "trader1"}) || !strings.HasSuffix(c.ran[1], " 1 2") {
		t.Errorf("%s, %v: %s", names, err, c.ran)
	}
	if strings.Contains(c.ran[1], "{{range .Config.Env}}|{{.}}") {
		t.Errorf("every password of every container is printed: %s", c.ran[1])
	}
	// What a command says that failed is its complaint, and no part of what it had to say.
	if said, err := runs(t.Context(), "sh", "-c", "echo POSTGRES_PASSWORD=secret; echo no such container >&2; exit 3"); err == nil || said != "" ||
		strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "no such container") {
		t.Errorf("%q, %v", said, err)
	}
	if said, err := runs(t.Context(), "sh", "-c", "echo yes; echo a warning >&2"); err != nil || said != "yes" {
		t.Errorf("%q, %v", said, err)
	}
}

func TestTheFirewallKeepsTheOperatorsOwnRules(t *testing.T) {
	t.Parallel()
	c := &commands{}
	l := linux{folder: t.TempDir(), run: c.run}
	for _, one := range []struct {
		from []string
		ran  []string
	}{
		{nil, []string{"ufw allow proto tcp from any to any port 7443 comment wata cluster"}},
		{[]string{"203.0.113.7"}, []string{"ufw allow proto tcp from 203.0.113.7 to any port 7443 comment wata cluster", "ufw --force delete allow proto tcp from any to any port 7443"}},
	} {
		c.ran = nil
		if err := l.Admits(t.Context(), one.from); err != nil || !slices.Equal(c.ran, one.ran) {
			t.Errorf("%v: %q", err, c.ran)
		}
	}
	// Cut short: the rule that stays is still known, and goes the next time.
	c.says = func(line string) (string, error) {
		if strings.Contains(line, "delete") {
			return "", errors.New("cut")
		}
		return "", nil
	}
	if l.Admits(t.Context(), []string{"203.0.113.8"}) == nil {
		t.Error("a rule that stays is not said")
	}
	c.says, c.ran = nil, nil
	if err := l.Admits(t.Context(), []string{"203.0.113.8"}); err != nil || !slices.Contains(c.ran, "ufw --force delete allow proto tcp from 203.0.113.7 to any port 7443") {
		t.Errorf("%v: %q", err, c.ran)
	}
}

func TestTheSharedPartOfEnv(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	at := filepath.Join(base, ".env")
	mine := "# my own words\nAPI_DOMAIN=two.example\nPOSTGRES_PASSWORD=old\nBACKUP_S3_BUCKET=gone\nADMIN_PORT=1:1\nMINE=1\nPOSTGRES_PASSWORD=twice\n"
	if err := os.WriteFile(at, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	theirs := env{Shared: map[string]string{"POSTGRES_PASSWORD": `"new"`, "COMPOSE_PROFILES": "admin"}, First: map[string]string{"ADMIN_PORT": "2:2", "ACME_EMAIL": "a@b"}, Admin: true}
	changed, err := theirs.takes(base, "203.0.113.7:7443")
	text, _ := os.ReadFile(at)
	wanted := "# my own words\nAPI_DOMAIN=two.example\nPOSTGRES_PASSWORD=\"new\"\nADMIN_PORT=1:1\nMINE=1\nCOMPOSE_PROFILES=admin\nACME_EMAIL=a@b\nADMIN_DOMAIN=203.0.113.7\n"
	if err != nil || !changed || string(text) != wanted {
		t.Errorf("%t %v\n%s", changed, err, text)
	}
	if changed, err := theirs.takes(base, "203.0.113.7:7443"); changed || err != nil {
		t.Errorf("written again for nothing: %v", err)
	}
	if e, err := envOf(base); err != nil || e.Shared["POSTGRES_PASSWORD"] != `"new"` || e.Shared["API_DOMAIN"] != "" || e.First["API_DOMAIN"] != "" {
		t.Errorf("%+v %v", e, err)
	}

	// A leader whose file is gone, or was emptied, gives nothing; and nothing of it is taken: the others would strike out theirs.
	other := t.TempDir()
	for _, text := range []string{"", "# nothing here\nMINE=1\n"} {
		if _, err := envOf(other); err == nil {
			t.Errorf("a leader gives what is in %q", text)
		}
		if err := os.WriteFile(filepath.Join(other, ".env"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if changed, err := (env{}).takes(base, "203.0.113.7:7443"); changed || err == nil {
		t.Error("the passwords are struck out")
	}
	if err := os.Mkdir(filepath.Join(t.TempDir(), ".env"), 0o700); err != nil {
		t.Fatal(err)
	}
	unread := t.TempDir()
	if err := os.Mkdir(filepath.Join(unread, ".env"), 0o700); err != nil {
		t.Fatal(err)
	}
	if changed, err := theirs.takes(unread, "203.0.113.7:7443"); changed || err == nil {
		t.Error("a file that cannot be read is written over")
	}
	first := t.TempDir()
	if changed, err := theirs.takes(first, "203.0.113.7:7443"); !changed || err != nil {
		t.Errorf("a new server is given none: %v", err)
	}
}

// at are the places of a made-up server, whose commands are only written down.
func (s *server) at(ran *[]string, fails func(line string) bool) places {
	return places{base: s.base, folder: s.folder, lease: s.lease, lookEvery: 20 * time.Millisecond, host: func() Host { return s.host },
		shows: func(_ context.Context, _ io.Writer, name string, arguments ...string) error {
			line := strings.Join(append([]string{name}, arguments...), " ")
			*ran = append(*ran, line)
			if fails != nil && fails(line) {
				return errors.New("held back")
			}
			return nil
		}}
}

func TestAServerBeginsInItsClusterAndIsStoppedByHand(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	here := &box{ungated: []string{"trader1"}}
	a.host, b.host = here, &box{}
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	var ran []string
	var out bytes.Buffer
	command := func(p places, words ...string) error {
		ran = nil
		out.Reset()
		ctx, end := context.WithTimeout(t.Context(), 20*time.Second)
		defer end()
		return p.command(ctx, words, strings.NewReader(""), &out, io.Discard)
	}
	ofA, ofB := a.at(&ran, func(line string) bool { return line == "watadeploy full" }), b.at(&ran, nil)
	if err := errors.Join(command(ofA, "leads"), command(ofA, "may-renew"), command(ofA, "at-work")); err != nil {
		t.Errorf("a server that is alone: %v", err)
	}
	if err := errors.Join(command(ofA, "rests"), command(ofA, "resumes")); err != nil || out.Len() > 0 {
		t.Errorf("a server that is alone: %v %s", err, &out)
	}

	a.creates(ByBucket)
	a.run(bucket, data.has("srv1", true))
	begun := []string{"watadeploy gate on", "systemctl enable --now watacluster"}
	if err := command(ofA, "start"); err == nil || !strings.Contains(err.Error(), "trades as before") || !slices.Equal(ran, append(slices.Clone(begun), "watadeploy full")) {
		t.Errorf("%v %q", err, ran)
	}
	if err := command(ofA, "start", "--force"); err != nil || ran[2] != "watadeploy full --force" {
		t.Errorf("%v %q", err, ran)
	}
	here.set(nil, false)
	if err := command(ofA, "start"); err != nil || !slices.Equal(ran, begun) {
		t.Errorf("%v %q", err, ran)
	}
	b.comes(a, false)
	b.run(bucket, data.has("srv2", false))
	if err := command(ofB, "start"); err != nil || !slices.Equal(ran, append(slices.Clone(begun), "watastart --make", "watastart")) || !strings.Contains(out.String(), "ready to take over") {
		t.Errorf("%v %q %s", err, ran, &out)
	}
	if err := errors.Join(command(ofA, "may-renew"), command(ofB, "may-renew"), command(ofA, "at-work"), command(ofB, "at-work")); err != nil {
		t.Error(err)
	}
	if err := command(ofB, "leads"); err == nil || !strings.Contains(err.Error(), "srv1 leads") {
		t.Errorf("%v", err)
	}
	if err := command(ofA, "leads"); err != nil {
		t.Errorf("%v", err)
	}

	// Stopped by hand: nobody takes the lead meanwhile, and all is as before afterwards.
	if err := command(ofB, "rests"); err != nil || a.state().Hold {
		t.Errorf("the end of a server that waits holds nothing back: %v", err)
	}
	if err := errors.Join(command(ofB, "resumes"), command(ofA, "rests"), command(ofA, "rests")); err != nil || !a.state().Hold {
		t.Errorf("%v", err)
	}
	if err := command(ofA, "resumes"); err != nil || a.state().Hold {
		t.Errorf("%v", err)
	}
	if err := a.tell("/hold", switched{true}, nil); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(command(ofA, "rests"), command(ofA, "resumes")); err != nil || !a.state().Hold {
		t.Errorf("switched on again, though the operator had switched it off: %v", err)
	}
	if err := a.tell("/hold", switched{false}, nil); err != nil {
		t.Fatal(err)
	}

	// It cannot be switched off: WATA is not stopped, and nothing says that it is.
	bucket.cut(true)
	until(t, "the vote is silent", func() bool { return a.state().Vote.Error != "" && b.state().Vote.Error != "" })
	for _, one := range []places{ofA, ofB} {
		if err := command(one, "may-renew"); err == nil || !strings.Contains(err.Error(), "what trades could stop") {
			t.Errorf("an agent may be made again, which would know nothing of the lead: %v", err)
		}
	}
	short, end := context.WithTimeout(t.Context(), time.Second)
	if err := ofA.rests(short, io.Discard); err == nil || !strings.Contains(err.Error(), "would begin to trade") {
		t.Errorf("%v", err)
	}
	end()
	if _, err := os.Stat(filepath.Join(a.folder, StoppedFile)); err == nil {
		t.Error("it is said to be stopped by hand, and goes on")
	}
	bucket.cut(false)
	until(t, "the vote answers again", func() bool { return a.acts() && a.state().Vote.Error == "" && a.state().Ready == "srv2" })
	if a.state().Hold && a.tell("/hold", switched{false}, nil) != nil {
		t.Error("it cannot be switched on again")
	}

	// Stopped by hand, it is made sure of each time that it is said: the operator may have switched it on meanwhile.
	if err := errors.Join(command(ofA, "rests"), a.tell("/hold", switched{false}, nil), command(ofA, "rests")); err != nil || !a.state().Hold {
		t.Errorf("%v", err)
	}
	// The other one was made to lead before WATA runs here again. It alone switches takeover on, and here all goes on.
	data.stops("srv1")
	a.stop()
	if err := command(ofA, "may-renew"); err != nil {
		t.Errorf("one that does not run could not be started again: %v", err)
	}
	until(t, "srv1 is not reached", func() bool { return b.state().Reached["srv1"].Error != "" })
	if err := b.tell("/lead", switched{true}, nil); err != nil {
		t.Fatal(err)
	}
	until(t, "srv2 leads", b.acts)
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 knows it", func() bool { return a.state().Leader == "srv2" })
	if err := command(ofA, "resumes"); err != nil || !strings.Contains(out.String(), "watacluster release, on srv2") {
		t.Errorf("%v %s", err, &out)
	}
	if _, err := os.Stat(filepath.Join(a.folder, StoppedFile)); err == nil {
		t.Error("its database is left stopped for good")
	}
	if err := errors.Join(command(ofA, "resumes"), b.tell("/hold", switched{false}, nil)); err != nil {
		t.Errorf("%v", err)
	}

	// Two that would trade: the one that leaves may not go on alone.
	a.stop()
	if err := command(ofA, "leave", "--alone"); err == nil || !strings.Contains(err.Error(), "two servers would trade") {
		t.Errorf("%v", err)
	}
	if err := command(ofA, "leave"); err != nil || len(ran) > 0 || !strings.Contains(out.String(), "trades here no more") {
		t.Errorf("%v %q %s", err, ran, &out)
	}
	if err := command(ofA, "leave", "--alone"); err == nil || !strings.Contains(err.Error(), "two servers would trade") || len(ran) > 0 {
		t.Errorf("once it has left: %v %q", err, ran)
	}
}

func TestTheLastServerMayGoOnAlone(t *testing.T) {
	t.Parallel()
	s := newServer(t, "srv1")
	var ran []string
	p := s.at(&ran, nil)
	kept := Settings{Cluster: "c", Name: "srv1", Address: s.address, Listen: s.address, VoteBy: ByBucket, Place: &vote.Place{}, Secret: make([]byte, 32),
		Members: []cluster.Member{{Name: "srv1"}, {Name: "vote", VoteOnly: true}}}
	if err := kept.Save(s.folder); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := lease.Write(s.lease, lease.State{Server: "srv1", Leader: "srv1"}); err != nil {
		t.Fatal(err)
	}
	const waits = "max_slot_wal_keep_size = '4GB'\nsynchronous_standby_names = '%s'\n" // of an agent that was ended as srv2 was removed
	s.keepsFile("var/lib/postgresql/data/wata.conf", fmt.Sprintf(waits, `FIRST 1 ("srv2")`))
	// Cut short by whatever fails, it is done again.
	fails := s.at(&ran, func(line string) bool { return line == "watadeploy gate off" })
	if err := fails.command(t.Context(), []string{"leave", "--alone"}, nil, &out, io.Discard); err == nil {
		t.Error("what failed is not said")
	}
	ran = nil
	if err := p.command(t.Context(), []string{"leave", "--alone"}, nil, &out, io.Discard); err != nil || !slices.Equal(ran, []string{"watadeploy gate off", "systemctl enable --now watacluster"}) {
		t.Errorf("%v %q", err, ran)
	}
	if _, err := lease.Read(s.lease); err == nil {
		t.Error("the programs still wait for a lead that nobody gives")
	}
	if now := s.file("var/lib/postgresql/data/wata.conf"); now != fmt.Sprintf(waits, "") {
		t.Errorf("a purchase waits for a server that is gone: %s", now)
	}
	left, _ := filepath.Glob(s.folder + ".left-*")
	for _, one := range left {
		_ = os.RemoveAll(one)
	}
	if len(left) != 1 {
		t.Errorf("%s", left)
	}
	ran = nil
	if err := p.command(t.Context(), []string{"leave", "--alone"}, nil, &out, io.Discard); !errors.Is(err, ErrNoCluster) || len(ran) > 0 {
		t.Errorf("a server that was in no cluster: %v %q", err, ran)
	}
}

// The bucket is lost for good: nobody can be removed any more, and the next start of its agent would end what the leader trades. It
// goes on alone by the operator's word, once neither the vote nor another server can say otherwise.
func TestTheOneThatLedLastGoesOnAloneOnceTheVoteIsLostForGood(t *testing.T) {
	t.Parallel()
	a, b := newServer(t, "srv1"), newServer(t, "srv2")
	bucket, data := &sheet{}, &copying{all: map[string]*made{}}
	a.creates(ByBucket)
	a.run(bucket, data.has("srv1", true))
	until(t, "srv1 leads", a.acts)
	b.comes(a, false)
	b.run(bucket, data.has("srv2", false))
	until(t, "srv2 is ready", func() bool { return b.state().Ready == "srv2" })
	if err := a.tell("/hold", switched{true}, nil); err != nil {
		t.Fatal(err)
	}
	var ran []string
	var fails func(string) bool
	var out bytes.Buffer
	leaves := func(s *server, how ...string) error {
		p := s.at(&ran, fails)
		p.store = bucket
		out.Reset()
		return p.command(t.Context(), append([]string{"leave", "--alone"}, how...), nil, &out, io.Discard)
	}
	alone := []string{"watadeploy gate off", "systemctl enable --now watacluster"}
	refused := func(err error, why string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), why) || len(ran) > 0 {
			t.Errorf("%v, not %q: %q", err, why, ran)
		}
	}
	a.stop()
	refused(leaves(a), "add --force")
	refused(leaves(a, "--force"), "The bucket answers")
	bucket.cut(true)
	refused(leaves(a, "--force"), "srv2 answers: it is not off")
	b.stop()
	refused(leaves(b, "--force"), "srv1 led last, and this server has no copy")

	t.Cleanup(func() {
		for _, s := range []*server{a, b} {
			left, _ := filepath.Glob(s.folder + leftBy + "*")
			for _, one := range left {
				_ = os.RemoveAll(one)
			}
		}
	})
	fails = func(string) bool { return true }
	if err := leaves(a, "--force"); err == nil {
		t.Error("what failed is not said")
	}
	fails, ran = nil, nil
	refused(leaves(a), "add --force") // what it knew of the others is not forgotten
	if err := leaves(a, "--force"); err != nil || !slices.Equal(ran, alone) || strings.Contains(out.String(), "copy") {
		t.Errorf("%v %q %s", err, ran, &out)
	}

	// Were srv1 lost with the bucket, the other one would go on with its copy, which stays one until all is done.
	const signal = "var/lib/postgresql/data/standby.signal"
	b.keepsFile(signal, "")
	fails = func(line string) bool { return line == alone[1] }
	if err := leaves(b, "--force"); err == nil {
		t.Error("what failed is not said")
	}
	fails, ran = nil, nil
	if err := leaves(b, "--force"); err != nil || !slices.Equal(ran, alone) || !strings.Contains(out.String(), "Its copy of the data is the database from now on") {
		t.Errorf("%v %q %s", err, ran, &out)
	}
	if replica.IsCopy(filepath.Join(b.base, "var/lib/postgresql/data")) {
		t.Error("its database would wait for a leader that nobody is")
	}
}

func TestAServerWithAWATAOfItsOwnDoesNotLoseItByJoining(t *testing.T) {
	t.Parallel()
	s := newServer(t, "srv2")
	var ran []string
	p := s.at(&ran, nil)
	p.folder = filepath.Join(s.folder, "cluster")
	join := func(words ...string) string {
		err := p.command(t.Context(), append([]string{"join", "wata-xx", "--name", "srv2"}, words...), nil, io.Discard, io.Discard)
		if err == nil {
			return ""
		}
		return err.Error()
	}
	if why := join(); !strings.Contains(why, "no code") {
		t.Errorf("a new server: %s", why)
	}
	s.keepsFile("var/lib/postgresql/data/PG_VERSION", "16\n")
	if why := join(); !strings.Contains(why, "add --replace") {
		t.Errorf("one that trades: %s", why)
	}
	if why := join("--vote-only"); !strings.Contains(why, "a WATA of its own") {
		t.Errorf("one that trades, to vote only: %s", why)
	}
	if why := join("--replace"); !strings.Contains(why, "no code") {
		t.Errorf("at the operator's word: %s", why)
	}
	s.keepsFile("var/lib/postgresql/data/standby.signal", "")
	if why := join(); !strings.Contains(why, "no code") {
		t.Errorf("one that held a copy before: %s", why)
	}
}
