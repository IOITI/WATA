package lease

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// machine is one whose clock is a test's: it started an hour before the test did.
type machine struct {
	started time.Time
	boot    string
}

func aMachine() *machine { return &machine{time.Now().Add(-time.Hour), "first"} }

func (m *machine) clocks() clocks {
	return clocks{
		now:  func() (time.Duration, error) { return time.Since(m.started), nil },
		boot: func() (string, error) { return m.boot, nil },
	}
}

func (m *machine) in(long time.Duration) time.Duration { return time.Since(m.started) + long }

func put(t *testing.T, folder string, s State) {
	t.Helper()
	if err := Write(folder, s); err != nil {
		t.Fatal(err)
	}
}

func TestAServerThatIsAloneIsNeverHeldBack(t *testing.T) {
	t.Setenv(elsewhere, filepath.Join(t.TempDir(), "no-such-folder"))
	l, err := Wait(t.Context(), "", func(text string) { t.Errorf("it says %q", text) })
	if l != nil || err != nil {
		t.Fatalf("it waits: %v, %v", l, err)
	}
	if l.Err() != nil || l.Term() != 0 {
		t.Error("no lead is not the lead of a server that is alone")
	}
	for name, ctx := range map[string]context.Context{"a program": With(t.Context(), l), "a command": t.Context()} {
		if l, err := Of(ctx); l != nil || err != nil {
			t.Errorf("%s is held back: %v, %v", name, l, err)
		}
	}
	ctx, end := context.WithCancel(t.Context())
	end()
	if err := l.Watch(ctx); err != nil {
		t.Errorf("its watch ends with %v", err)
	}
}

// The variable alone, the file alone: either says that the server is one of several. A container made before its server
// joined others has no variable, and a server that has just started has no file.
func TestAServerThatIsOneOfSeveralWaitsWhateverIsMissing(t *testing.T) {
	folder := t.TempDir()
	t.Setenv(elsewhere, folder)
	waits := func(named string) {
		t.Helper()
		ctx, end := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer end()
		said := ""
		if l, err := Wait(ctx, "", func(text string) { said = text }); l != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: it does not wait: %v, %v", named, l, err)
		}
		if !strings.HasPrefix(said, "Waiting for the lead. ") {
			t.Errorf("%s: it says %q", named, said)
		}
	}
	t.Setenv(Variable, "on")
	waits("the variable, no file")
	t.Setenv(Variable, "")
	put(t, folder, State{Server: "srv2", Leader: "srv1", Term: 4})
	waits("the file, no variable")
	if err := os.WriteFile(filepath.Join(folder, file), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	waits("a file that cannot be read")
}

// A command never stood at the gate: it is refused where its server does not lead, at once.
func TestACommandHasTheLeadOfItsServerOrNone(t *testing.T) {
	folder := t.TempDir()
	t.Setenv(elsewhere, folder)
	put(t, folder, State{Server: "srv2", Leader: "srv1", Term: 4})
	if l, err := Of(t.Context()); l != nil || !errors.Is(err, ErrLost) || err.Error() != "srv1 leads, not this server (srv2)." {
		t.Errorf("on a standby: %v, %v", l, err)
	}
	now, err := Clock()
	if err != nil {
		t.Fatal(err)
	}
	boot, err := Boot()
	if err != nil {
		t.Fatal(err)
	}
	put(t, folder, State{Server: "srv2", Leader: "srv2", Term: 5, Leads: true, Until: now + time.Minute, Boot: boot})
	l, err := Of(t.Context())
	if err != nil || l.Term() != 5 || l.Err() != nil {
		t.Errorf("on the leader: %v, %v", l, err)
	}
	// What a program carries is its own, whatever its server has now.
	put(t, folder, State{Server: "srv2", Leader: "srv2", Term: 6, Leads: true, Until: now + time.Minute, Boot: boot})
	if carried, err := Of(With(t.Context(), l)); err != nil || carried != l || !errors.Is(carried.Err(), ErrLost) {
		t.Errorf("in a program of the term before: %v, %v", carried, err)
	}
}

func TestALeadIsOneOfThisMachineNowForItsTerm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		folder, m := t.TempDir(), aMachine()
		l := &Lead{folder: folder, term: 4, clocks: m.clocks()}
		leads := State{Server: "srv1", Leader: "srv1", Term: 4, Leads: true, Until: m.in(15 * time.Second), Boot: "first"}
		for name, c := range map[string]struct {
			change func(s *State)
			after  time.Duration
			why    string
		}{
			"it leads":                     {func(*State) {}, 0, ""},
			"until the last moment":        {func(*State) {}, 15*time.Second - 1, ""},
			"and no longer":                {func(*State) {}, 15 * time.Second, "ended 0.0 s ago"},
			"long after":                   {func(*State) {}, time.Minute, "ended 45.0 s ago"},
			"another leads":                {func(s *State) { s.Leads, s.Leader = false, "srv2" }, 0, "srv2 leads, not this server (srv1)."},
			"nobody is known to":           {func(s *State) { s.Leads, s.Leader = false, "" }, 0, "No server is known to lead."},
			"it is to, and may not yet":    {func(s *State) { s.Leads = false }, 0, "No server is known to lead."},
			"it leads anew":                {func(s *State) { s.Term = 6 }, 0, "under term 6"},
			"a lead of before the machine": {func(s *State) { s.Boot = "before" }, 0, "before the machine started again"},
		} {
			s := leads
			c.change(&s)
			s.Until = m.in(15 * time.Second)
			put(t, folder, s)
			time.Sleep(c.after)
			err := l.Err()
			if c.why == "" && err != nil || c.why != "" && (err == nil || !errors.Is(err, ErrLost) || !strings.Contains(err.Error(), c.why)) {
				t.Errorf("%s: %v, want %q", name, err, c.why)
			}
		}
		if err := os.Remove(filepath.Join(folder, file)); err != nil {
			t.Fatal(err)
		}
		if err := l.Err(); !errors.Is(err, ErrLost) || !strings.Contains(err.Error(), "Nothing says that this server leads") {
			t.Errorf("without a file: %v", err)
		}
	})
}

func TestAProgramIsLetThroughOnceItsServerLeadsAndEndsWithItsLead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		folder, m := t.TempDir(), aMachine()
		put(t, folder, State{Server: "srv2", Leader: "srv1", Term: 4})
		began, said := time.Now(), []string{}
		time.AfterFunc(time.Minute, func() { put(t, folder, State{Server: "srv2", Term: 4}) })
		time.AfterFunc(2*time.Minute, func() {
			put(t, folder, State{Server: "srv2", Leader: "srv2", Term: 5, Leads: true, Until: m.in(15 * time.Second), Boot: "first"})
		})
		l, err := m.clocks().wait(t.Context(), folder, "", func(text string) { said = append(said, text) })
		if err != nil || l.Term() != 5 || l.Err() != nil {
			t.Fatalf("%v, %v", l, err)
		}
		if waited := time.Since(began); waited < 2*time.Minute || waited > 2*time.Minute+lookedEvery {
			t.Errorf("it waited %v", waited)
		}
		want := []string{"Waiting for the lead. srv1 leads, not this server (srv2).", "Waiting for the lead. No server is known to lead."}
		if strings.Join(said, "|") != strings.Join(want, "|") {
			t.Errorf("it says %q", said)
		}
		led := time.Now()
		if why := l.Watch(t.Context()); !errors.Is(why, ErrLost) {
			t.Errorf("its lead ends for %v", why)
		}
		if long := time.Since(led); long < 14*time.Second || long > 15*time.Second+lookedEvery {
			t.Errorf("its lead lasted %v", long)
		}
	})
}

// config.json is mounted alone in its container, which goes on showing the file it started with once another took its place.
func TestAProgramThatWaitsStartsAgainForAConfigurationThatChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		folder, m := t.TempDir(), aMachine()
		config := filepath.Join(folder, "config.json")
		write := func(text string) {
			if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		write("the first")
		waiting := State{Server: "srv2", Leader: "srv1", Term: 4, Config: Digest(config)}
		put(t, folder, waiting)
		began := time.Now()
		time.AfterFunc(time.Hour, func() { waiting.Config = "of another file"; put(t, folder, waiting) })
		if _, err := m.clocks().wait(t.Context(), folder, config, func(string) {}); !errors.Is(err, ErrConfig) {
			t.Fatal(err)
		}
		if waited := time.Since(began); waited < time.Hour || waited > time.Hour+lookedEvery {
			t.Errorf("it waited %v", waited)
		}

		// One that has just started has the file there is: a digest that is wrong all the same keeps nothing from trading.
		leads := State{Server: "srv2", Leader: "srv2", Term: 5, Leads: true, Until: m.in(time.Hour), Boot: "first", Config: "of another file"}
		put(t, folder, leads)
		if l, err := m.clocks().wait(t.Context(), folder, config, func(string) {}); err != nil || l.Term() != 5 {
			t.Errorf("%v, %v", l, err)
		}

		// A file written in its place is read as it is now.
		put(t, folder, waiting)
		time.AfterFunc(time.Hour, func() {
			write("the second")
			waiting.Config = Digest(config)
			put(t, folder, waiting)
		})
		ctx, end := context.WithTimeout(t.Context(), 2*time.Hour)
		defer end()
		waiting.Config = Digest(config)
		put(t, folder, waiting)
		if _, err := m.clocks().wait(ctx, folder, config, func(string) {}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("it starts again for a file that it can read: %v", err)
		}
	})
}

// What the containers of a machine compare is the machine's own, and goes on.
func TestTheClockIsTheMachines(t *testing.T) {
	first, err := Clock()
	if err != nil || first <= 0 {
		t.Fatalf("%v, %v", first, err)
	}
	time.Sleep(20 * time.Millisecond)
	second, err := Clock()
	if passed := second - first; err != nil || passed < 20*time.Millisecond || passed > 5*time.Second {
		t.Errorf("%v passed, %v", passed, err)
	}
	boot, err := Boot()
	if again, _ := Boot(); err != nil || len(boot) < 32 || again != boot {
		t.Errorf("the machine's start is %q, then %q: %v", boot, again, err)
	}
}

// The agent reads the configuration at each step, and the console, which writes it, is a container.
func TestAConfigurationThatIsNoFileHoldsNobody(t *testing.T) {
	folder := t.TempDir()
	pipe, link := filepath.Join(folder, "pipe"), filepath.Join(folder, "link")
	if err := errors.Join(syscall.Mkfifo(pipe, 0o600), os.Symlink(pipe, link), os.WriteFile(filepath.Join(folder, "plain"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, one := range []string{pipe, link, folder, filepath.Join(folder, "absent")} {
		if d := Digest(one); d != "" {
			t.Errorf("%s has the digest %s", one, d)
		}
	}
	if Digest(filepath.Join(folder, "plain")) == "" {
		t.Error("an empty one has none")
	}
}

func TestAServerThatIsAloneAgainWaitsForNothing(t *testing.T) {
	folder := t.TempDir()
	put(t, folder, State{Server: "srv1", Leader: "srv1"})
	t.Setenv(elsewhere, folder)
	if _, err := Of(t.Context()); err == nil {
		t.Fatal("a server that is one of several asks for no lead")
	}
	if err := errors.Join(Forget(folder), Forget(folder)); err != nil {
		t.Fatal(err)
	}
	if l, err := Of(t.Context()); l != nil || err != nil {
		t.Errorf("%v, %v", l, err)
	}
}
