package agent

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/lease"
)

const usage = `usage: watacluster <command>

  status                      the cluster as this server sees it
  create --name N --address HOST[:PORT] --vote bucket|servers
                              set a cluster up on this server; the bucket's address and key are asked for
  invite                      a code with which one server may ask to come in, good once and for 15 minutes
  join CODE --name N [--address HOST[:PORT]] [--vote-only]
                              ask to come in, from the new server
  let-in KEY | turn-away      take in the server that waits, once its key is the one it shows; or not
  hold | release              switch automatic takeover off, or on again
  remove NAME                 take a server out of the cluster
  vote-check                  prove that the bucket can hold the vote
  serve                       the agent itself, which systemd runs
`

// places are where a server keeps what the agent needs.
type places struct{ base, folder, lease string }

func usual() places {
	base := "/app/wata"
	return places{base: base, folder: filepath.Join(base, "cluster"), lease: lease.Folder}
}

// Command is watacluster.
func Command(ctx context.Context, arguments []string, in io.Reader, out, wrong io.Writer) int {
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
	name, address, by, voteOnly := flags.String("name", "", ""), flags.String("address", "", ""), flags.String("vote", "", ""), flags.Bool("vote-only", false, "")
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
		fmt.Fprint(out, s.Words(time.Now()))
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
		fmt.Fprintf(out, "The cluster is set up, and %s is to lead it. Start its agent: systemctl enable --now watacluster\n", *name)
		return nil
	case "join":
		if *name == "" {
			return errUsage
		}
		if err := Joins(ctx, p.folder, given[0], *name, withPort(*address), ":"+strconv.Itoa(Port), *voteOnly, func(text string) { fmt.Fprintln(out, text) }); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s is in the cluster. Start its agent: systemctl enable --now watacluster\n", *name)
		return nil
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
	s, err := Load(p.folder)
	if err != nil {
		return err
	}
	release, _ := os.ReadFile(filepath.Join(p.base, "VERSION"))
	return Run(ctx, Options{
		Folder: p.folder, Lease: p.lease, Config: filepath.Join(p.base, "etc", "config.json"), Release: strings.TrimSpace(string(release)),
		Log: log, Timing: cluster.Usual, Database: noCopies(s.Begins || len(s.Members) == 1), Online: Online,
	})
}

// noCopies is the database of a server whose data are not copied: the first one's is WATA's own, and no other can lead.
type noCopies bool

func (n noCopies) Look() Copies       { return Copies{Primary: bool(n)} }
func (noCopies) Carry(cluster.Orders) {}

// outside are three places that have nothing in common: one that answers is the internet reached.
var outside = []string{"gateway.saxobank.com:443", "www.google.com:443", "one.one.one.one:443"}

// Online says whether this server reaches the internet.
func Online(ctx context.Context) bool {
	ctx, end := context.WithTimeout(ctx, 4*time.Second)
	defer end()
	reached := make(chan bool, len(outside))
	for _, one := range outside {
		go func() {
			c, err := new(net.Dialer).DialContext(ctx, "tcp", one)
			if err == nil {
				_ = c.Close()
			}
			reached <- err == nil
		}()
	}
	for range outside {
		if <-reached {
			return true
		}
	}
	return false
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
func (s State) Words(now time.Time) string {
	var w strings.Builder
	switch {
	case s.Leader == "" && s.VoteOnly:
		fmt.Fprintf(&w, "%s only votes.\n", s.Server)
	case s.Leader == "":
		fmt.Fprintf(&w, "%s does not know who leads.\n", s.Server)
	case s.Ready == "":
		fmt.Fprintf(&w, "%s leads (term %d). No server is ready to take over.\n", s.Leader, s.Term)
	case s.Hold:
		fmt.Fprintf(&w, "%s leads (term %d). %s is ready, but automatic takeover is switched off.\n", s.Leader, s.Term, s.Ready)
	default:
		fmt.Fprintf(&w, "%s leads (term %d). %s is ready to take over.\n", s.Leader, s.Term, s.Ready)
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
		fmt.Fprintf(&w, "  %-12s %s%s: %s\n", m.Name, m.Address, role, reached)
	}
	if c := s.Coming; c != nil {
		fmt.Fprintf(&w, "%s asks to come in, from %s, to be reached at %s. If its key is the one it shows:\n  watacluster let-in %s\n", c.Name, c.Seen, c.Address, Readable(c.Key))
	}
	return w.String()
}
