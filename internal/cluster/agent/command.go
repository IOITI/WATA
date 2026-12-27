package agent

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/replica"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/pause"
)

const usage = `usage: watacluster <command>

  status                      the cluster as this server sees it
  create --name N --address HOST[:PORT] --vote bucket|servers
                              set a cluster up on this server; the bucket's address and key are asked for
  invite                      a code with which one server may ask to come in, good once and for 15 minutes
  join CODE --name N [--address HOST[:PORT]] [--vote-only] [--replace]
                              ask to come in, from the new server; with --replace, the leader's data take the place of those here
  let-in KEY | turn-away      take in the server that waits, once its key is the one it shows; or not
  hold | release              switch automatic takeover off, or on again
  remove NAME                 take a server out of the cluster
  vote-check                  prove that the bucket can hold the vote
  lead [--force]              have this server lead; with --force, without the agreement of the others, when the one that
                              led is off and stays off, or all the others are if this server led last
  leave [--alone [--force]]   forget the cluster, its agent stopped; the data stay. WATA then trades here no more, unless with
                              --alone, for the last server that is left; with --force, though the others could not be removed,
                              the vote being lost for good: they are off and stay off
  start [--force]             what create and join end with: once more if it was cut short or held back
  leads                       succeed where this server leads or is alone, and say who leads otherwise
  rests | resumes             said by watastop and watastart: WATA is stopped here by hand, or runs again
  may-renew | at-work         asked by a deploy before it starts this server's agent again, and after
  serve                       the agent itself, which systemd runs
`

// places are where a server keeps what the agent needs.
type places struct {
	base, folder, lease string
	console             string // the folder of the console's sockets
	postgres            string // the folder of the two sockets of the database
	shows               func(ctx context.Context, out io.Writer, name string, arguments ...string) error
	host                func() Host
	lookEvery           time.Duration
	listen              string     // instead of the usual port: a test's
	store               vote.Store // instead of the bucket: a test's
}

func usual() places {
	base := "/app/wata"
	folder := filepath.Join(base, "cluster")
	return places{base: base, folder: folder, lease: lease.Folder, console: "/run/wata-console", postgres: "/run/wata-postgres", shows: shows, host: func() Host { return linux{folder, runs} },
		lookEvery: 500 * time.Millisecond}
}

// Command is watacluster.
func Command(ctx context.Context, arguments []string, in io.Reader, out, wrong io.Writer) int {
	if len(arguments) == 1 && (arguments[0] == "--help" || arguments[0] == "-h") {
		fmt.Fprint(out, usage)
		return 0
	}
	ctx, end := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer end()
	err := usual().command(ctx, arguments, in, out, wrong)
	switch {
	case errors.Is(err, errUsage):
		fmt.Fprint(wrong, usage)
		return 2
	case err != nil:
		fmt.Fprintln(wrong, err)
		return 1
	}
	return 0
}

var errUsage = errors.New("usage")

func (p places) command(ctx context.Context, arguments []string, in io.Reader, out, wrong io.Writer) error {
	if len(arguments) == 0 {
		return errUsage
	}
	what, rest := arguments[0], arguments[1:]
	flags := flag.NewFlagSet(what, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	name, address, by := flags.String("name", "", ""), flags.String("address", "", ""), flags.String("vote", "", "")
	voteOnly, force, alone, replace := flags.Bool("vote-only", false, ""), flags.Bool("force", false, ""), flags.Bool("alone", false, ""), flags.Bool("replace", false, "")
	var given []string
	for len(rest) > 0 { // what is named may come before or after what is not
		if err := flags.Parse(rest); err != nil {
			return errUsage
		}
		if rest = flags.Args(); len(rest) > 0 {
			given, rest = append(given, rest[0]), rest[1:]
		}
	}
	wanted := map[string]int{"join": 1, "let-in": 1, "remove": 1}[what]
	if what == "let-in" && len(given) > 1 {
		given = []string{strings.Join(given, "")} // a key as it is shown, in parts
	}
	if len(given) != wanted {
		return errUsage
	}
	tell := func(path string, asked any, done string) error {
		if err := Tell(ctx, p.folder, path, asked, nil); err != nil {
			return err
		}
		fmt.Fprintln(out, done)
		return nil
	}
	switch what {
	case "status":
		var s State
		if err := Tell(ctx, p.folder, "/state", nil, &s); err != nil {
			return err
		}
		fmt.Fprint(out, words(s, time.Now()))
		return nil
	case "create":
		if *name == "" || *address == "" {
			return errUsage
		}
		s := Settings{Name: *name, Address: withPort(*address), Listen: ":" + strconv.Itoa(Port), VoteBy: VoteBy(*by)}
		if s.VoteBy == ByBucket {
			place, err := asksPlace(in, out)
			if err != nil {
				return err
			}
			s.Place = &place
		}
		if err := Creates(ctx, p.folder, s); err != nil {
			return err
		}
		fmt.Fprintf(out, "The cluster is set up, and %s is to lead it.\n", *name)
		return p.starts(ctx, out, false)
	case "join":
		if *name == "" {
			return errUsage
		}
		if err := p.mayJoin(*voteOnly, *replace); err != nil {
			return err
		}
		if err := Joins(ctx, p.folder, given[0], *name, withPort(*address), ":"+strconv.Itoa(Port), *voteOnly, func(text string) { fmt.Fprintln(out, text) }); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s is in the cluster.\n", *name)
		return p.starts(ctx, out, false)
	case "start":
		return p.starts(ctx, out, *force)
	case "leads":
		return p.standing()
	case "may-renew":
		return p.mayRenew(ctx)
	case "at-work":
		return p.atWork(ctx)
	case "rests":
		return p.rests(ctx, out)
	case "resumes":
		return p.resumes(ctx, out)
	case "invite":
		var code coded
		if err := Tell(ctx, p.folder, "/invite", nil, &code); err != nil {
			return err
		}
		fmt.Fprintf(out, "Good once, for 15 minutes. On the new server:\n\n  watacluster join %s --name NAME\n", code.Code)
		return nil
	case "let-in":
		return tell("/let-in", keyed{strings.ReplaceAll(given[0], " ", "")}, "It is in the cluster.")
	case "turn-away":
		return tell("/turn-away", nil, "The code is good no more.")
	case "lead":
		var before State
		if err := Tell(ctx, p.folder, "/state", nil, &before); err != nil {
			return err
		}
		if err := Tell(ctx, p.folder, "/lead", switched{*force}, nil); err != nil {
			return err
		}
		return p.untilItLeads(ctx, out, before.Term)
	case "leave":
		return p.leaves(ctx, out, *alone, *force)
	case "hold", "release":
		done := map[string]string{"hold": "Automatic takeover is switched off.", "release": "Automatic takeover is switched on."}[what]
		return tell("/hold", switched{what == "hold"}, done)
	case "remove":
		return tell("/remove", named{given[0]}, given[0]+" is out of the cluster. It had a copy of every secret of WATA: change them if it is no longer yours.")
	case "vote-check":
		s, err := Load(p.folder)
		if err != nil {
			return err
		}
		if s.VoteBy != ByBucket {
			return errors.New("The servers of this cluster vote themselves: there is no bucket to prove.")
		}
		bucket, err := vote.NewBucket(*s.Place, nil)
		if err == nil {
			err = bucket.Prove(ctx)
		}
		if err == nil {
			fmt.Fprintln(out, "The bucket can hold the vote.")
		}
		return err
	case "serve":
		return p.serve(ctx, wrong)
	}
	return errUsage
}

func (p places) serve(ctx context.Context, out io.Writer) error {
	log := slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{} // systemd's journal says it
		}
		return a
	}}))
	release, _ := os.ReadFile(filepath.Join(p.base, "VERSION"))
	b := &begins{}
	b.do = func(ctx context.Context, force bool) error { return p.starts(ctx, b, force) }
	s, err := Load(p.folder)
	for errors.Is(err, ErrNoCluster) && ctx.Err() == nil { // a server that is alone waits to be one of several
		if err := p.idles(ctx, strings.TrimSpace(string(release)), b); err != nil {
			return err
		}
		s, err = Load(p.folder)
	}
	if ctx.Err() != nil {
		return nil //nolint:nilerr // asked to stop, whatever was read meanwhile
	}
	if err != nil {
		return err
	}
	o := Options{
		Folder: p.folder, Base: p.base, Lease: p.lease, Config: filepath.Join(p.base, "etc", "config.json"), Release: strings.TrimSpace(string(release)),
		Log: log, Timing: cluster.Usual, Outside: Sees, Database: p.database(s, log), Host: p.host(), Console: p.console, Begins: b,
	}
	for {
		if err := Run(ctx, o); !errors.Is(err, errAgain) {
			return err
		}
	}
}

// mayJoin says why this server may not come into a cluster as it is, nil when it may. Whoever comes in holds a copy of the leader's
// WATA: one that is there would be put aside.
func (p places) mayJoin(voteOnly, replace bool) error {
	switch has := replica.HasOwn(p.data()); {
	case has && voteOnly:
		return errors.New("This server has a WATA of its own, which would go on trading beside the cluster: one that only votes has none.")
	case has && !replace:
		return errors.New("This server has a WATA of its own. To come in is to hold a copy of the leader's: its data, its settings and its keys take the place of those here, " +
			"which are set aside. If this is what you want, add --replace. If this is the WATA to keep, set the cluster up on this server instead (watacluster create).")
	}
	return nil
}

func (p places) data() string { return filepath.Join(p.base, "var/lib/postgresql/data") }

const leadsWithin = 2*time.Minute + 30*time.Second // more than an order to lead stands

// untilItLeads waits for the lead that was ordered, whose term is later than the one before: the server that is made to lead by
// force may be the leader, and has to stop first.
func (p places) untilItLeads(ctx context.Context, out io.Writer, before int64) error {
	ctx, end := context.WithTimeout(ctx, leadsWithin)
	defer end()
	why := ""
	for {
		var s State
		if err := Tell(ctx, p.folder, "/state", nil, &s); err == nil {
			if s.Leads && s.Term > before {
				fmt.Fprintf(out, "%s leads (term %d).\n", s.Server, s.Term)
				return nil
			}
			why = s.Refusal
		}
		if pause.For(ctx, 500*time.Millisecond) != nil {
			return errors.New(strings.TrimSpace("This server does not lead yet. " + why + " watacluster status says how it stands."))
		}
	}
}

// leftBy comes between the name of the agent's folder, once it is set aside, and the moment.
const leftBy = ".left-"

// leaves forgets the cluster. What it knew is set aside: a server that comes back does so with another key.
func (p places) leaves(ctx context.Context, out io.Writer, alone, force bool) error {
	s, err := Load(p.folder)
	if errors.Is(err, ErrNoCluster) {
		last, _ := filepath.Glob(p.folder + leftBy + "*")
		if !alone || len(last) == 0 {
			return err
		}
		// It was cut short, the last time. Or this server left without going on alone, and the others trade: what it knew says so.
		left := slices.Max(last)
		if s, err = Load(left); err == nil {
			err = p.tradesAlone(ctx, left, s, force)
		}
		if err != nil {
			return fmt.Errorf("This server left its cluster, and could not go on alone then: %w", err)
		}
		return p.isAlone(ctx, out)
	}
	if alone {
		if err := errors.Join(err, p.tradesAlone(ctx, p.folder, s, force)); err != nil {
			return err
		}
	}
	if Tell(ctx, p.folder, "/state", nil, nil) == nil {
		return errors.New("The agent of this server runs: stop it first (systemctl disable --now watacluster).")
	}
	aside := p.folder + leftBy + time.Now().UTC().Format("20060102-150405")
	if err := os.Rename(p.folder, aside); err != nil {
		return err
	}
	fmt.Fprintf(out, "This server is in no cluster any more. What it knew of it is in %s.\n", aside)
	switch {
	case alone:
		return p.isAlone(ctx, out)
	case !s.VoteOnly:
		fmt.Fprintln(out, "WATA trades here no more: its programs wait for a lead that nobody gives.")
	}
	return nil
}

// isAlone has the programs of this server, which is in no cluster, wait for no lead any more, and its database for no other one.
// Done again, it changes nothing.
func (p places) isAlone(ctx context.Context, out io.Writer) error {
	copied := replica.IsCopy(p.data())
	if err := replica.WaitForNobody(p.data()); err != nil {
		return err
	}
	if err := p.shows(ctx, out, "watadeploy", "gate", "off"); err != nil {
		return err
	}
	if err := lease.Forget(p.lease); err != nil { // what the agent said last: they would wait for its lead, which nobody gives
		return err
	}
	if err := p.shows(ctx, out, "systemctl", "enable", "--now", "watacluster"); err != nil { // to wait for another one to be set up
		return err
	}
	if err := replica.FollowNobody(p.data()); err != nil { // the last, for a copy to be known as one until all is done
		return err
	}
	if copied {
		fmt.Fprintln(out, "Its copy of the data is the database from now on. What did not reach it before the other server was lost is lost too.")
	}
	fmt.Fprintln(out, "WATA has one server again, this one. Make its containers again to have them trade: watadeploy full")
	return nil
}

// database is what keeps this server's PostgreSQL.
func (p places) database(s Settings, log *slog.Logger) func(replica.Others) Database {
	return func(others replica.Others) Database {
		at := replica.Place{Data: p.data(), Socket: filepath.Join(p.postgres, "own"),
			Link: filepath.Join(p.postgres, "leader"), Inside: "/run/wata-leader", User: "wata", Kept: p.folder}
		return replica.New(s.Name, at, replica.Container{Name: "postgres", Stopped: filepath.Join(p.folder, StoppedFile)}, others, log)
	}
}

// outside are three places that have nothing in common: one that answers is the internet reached. The first is Saxo.
var outside = [3]string{"gateway.saxobank.com:443", "www.google.com:443", "one.one.one.one:443"}

// Sees says what this server reaches.
func Sees(ctx context.Context) Outside {
	ctx, end := context.WithTimeout(ctx, 4*time.Second)
	defer end()
	var reached [len(outside)]bool
	var each sync.WaitGroup
	for i, one := range outside {
		each.Go(func() {
			c, err := new(net.Dialer).DialContext(ctx, "tcp", one)
			if err == nil {
				_ = c.Close()
			}
			reached[i] = err == nil
		})
	}
	each.Wait()
	return Outside{Internet: slices.Contains(reached[:], true), Saxo: reached[0]}
}

func withPort(address string) string {
	if address == "" {
		return ""
	}
	if _, _, err := net.SplitHostPort(address); err == nil {
		return address
	}
	return net.JoinHostPort(strings.Trim(address, "[]"), strconv.Itoa(Port))
}

// asksPlace asks for the bucket line by line: a key given as an argument would stay in the shell's history.
func asksPlace(in io.Reader, out io.Writer) (p vote.Place, err error) {
	lines := bufio.NewScanner(in)
	for _, one := range []struct {
		words string
		into  *string
	}{
		{"Endpoint of the bucket (https://…): ", &p.Endpoint}, {"Region (auto for Cloudflare R2): ", &p.Region}, {"Name of the bucket: ", &p.Bucket},
		{"Folder in it (may be empty): ", &p.Folder}, {"Id of its key: ", &p.KeyID}, {"Secret of its key: ", &p.SecretKey},
	} {
		fmt.Fprint(out, one.words)
		if !lines.Scan() {
			return p, errors.New("The bucket was not given whole.")
		}
		*one.into = strings.TrimSpace(lines.Text())
	}
	fmt.Fprintln(out)
	return p, p.Check()
}

// Words are the state as a command says it.
func words(s State, now time.Time) string {
	var w strings.Builder
	leads := "leads"
	if acts, known := s.Acts(s.Leader, now); known && !acts {
		leads = "led last, and does not trade now"
	}
	switch {
	case s.Leader == "" && s.VoteOnly:
		fmt.Fprintf(&w, "%s only votes.\n", s.Server)
	case s.Leader == "":
		fmt.Fprintf(&w, "%s does not know who leads.\n", s.Server)
	case s.Ready == "":
		fmt.Fprintf(&w, "%s %s (term %d). No server is ready to take over.\n", s.Leader, leads, s.Term)
	case s.Hold:
		fmt.Fprintf(&w, "%s %s (term %d). %s is ready, but automatic takeover is switched off.\n", s.Leader, leads, s.Term, s.Ready)
	default:
		fmt.Fprintf(&w, "%s %s (term %d). %s is ready to take over.\n", s.Leader, leads, s.Term, s.Ready)
	}
	ago := func(at time.Time) string {
		if at.IsZero() {
			return "never"
		}
		return fmt.Sprintf("%.0f s ago", now.Sub(at).Seconds())
	}
	if !s.VoteOnly {
		fmt.Fprintf(&w, "Vote (%s): answered %s, in %d ms.", s.Vote.By, ago(s.Vote.At), s.Vote.Milliseconds)
		if s.Vote.Voters == 1 {
			fmt.Fprint(&w, " The leader alone votes until the servers are three: another can take over by hand only.")
		}
		if s.Vote.Error != "" {
			fmt.Fprintf(&w, " Now: %s", s.Vote.Error)
		}
		fmt.Fprintln(&w)
	}
	if s.Refusal != "" && (s.Leader != s.Server || s.ByOrder) {
		fmt.Fprintf(&w, "%s would not take over by itself now: %s\n", s.Server, s.Refusal)
	}
	for _, name := range slices.Sorted(maps.Keys(s.Files)) {
		fmt.Fprintf(&w, "The leader's files (%s): all copied %s.", name, ago(s.Files[name].At))
		if s.Files[name].Error != "" {
			fmt.Fprintf(&w, " Now: %s", s.Files[name].Error)
		}
		fmt.Fprintln(&w)
	}
	if s.Database.Silent {
		fmt.Fprintln(&w, "This server's database does not answer.")
	}
	if s.Database.Doing != "" {
		fmt.Fprintf(&w, "This server is %s.\n", s.Database.Doing)
	}
	if !s.VoteOnly && s.Online && !s.Saxo {
		fmt.Fprintln(&w, "This server does not reach Saxo.")
	}
	if !s.Online {
		fmt.Fprintln(&w, "This server does not reach the internet.")
	}
	for _, m := range s.Members {
		reached := "this server, " + s.Release
		if m.Name != s.Server {
			r := s.Reached[m.Name]
			reached = fmt.Sprintf("answered %s, in %d ms, %s", ago(r.At), r.Milliseconds, r.Release)
			if r.Error != "" {
				reached = fmt.Sprintf("answered %s. Now: %s", ago(r.At), r.Error)
			}
		}
		role := ""
		if m.VoteOnly {
			role = " (votes only)"
		}
		if m.Lost {
			role += " (left behind: have it leave the cluster, remove it here, then have it join again)"
		}
		fmt.Fprintf(&w, "  %-12s %s%s: %s\n", m.Name, m.Address, role, reached)
	}
	if c := s.Coming; c != nil {
		fmt.Fprintf(&w, "%s asks to come in, from %s, to be reached at %s. If its key is the one it shows:\n  watacluster let-in %s\n", c.Name, c.Seen, c.Address, Readable(c.Key))
	}
	return w.String()
}
