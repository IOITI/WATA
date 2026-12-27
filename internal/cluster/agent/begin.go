package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/replica"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/lease"
	"github.com/IOITI/wata/internal/pause"
)

// How a server begins in its cluster, and how WATA is stopped on one of them.

const (
	filesWithin = 10 * time.Minute
	workWithin  = time.Minute // an agent made again
	readyWithin = time.Hour   // the first copy of the database is some gigabytes
	voteLooks   = 40          // in a row that find the vote silent: 20 s
)

// shows runs one of the server's own commands, which speaks to the operator.
func shows(ctx context.Context, out io.Writer, name string, arguments ...string) error {
	c := exec.CommandContext(ctx, name, arguments...)
	c.Stdout, c.Stderr = out, out
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s did not succeed: %w", name, err)
	}
	return nil
}

// starts brings this server from settings that were just made to its place in the cluster. Each step is one that may be done
// again: a start that was cut short is started again.
func (p places) starts(ctx context.Context, out io.Writer, force bool) error {
	s, err := Load(p.folder)
	if err != nil {
		return err
	}
	if !s.VoteOnly { // before anything else: a container made from here on asks who leads
		if err := p.shows(ctx, out, "watadeploy", "gate", "on"); err != nil {
			return err
		}
	}
	if err := p.shows(ctx, out, "systemctl", "enable", "--now", "watacluster"); err != nil {
		return err
	}
	state, err := p.waits(ctx, 2*time.Minute, func(now State) bool { return now.Server != "" && (now.VoteOnly || now.Leader != "") })
	if err != nil {
		return fmt.Errorf("The agent does not know the cluster yet: %w", err)
	}
	switch {
	case state.VoteOnly:
		fmt.Fprintf(out, "%s votes.\n", s.Name)
		return nil
	case state.Leader == s.Name:
		if state, err = p.waits(ctx, 2*time.Minute, func(now State) bool { return now.Leads }); err != nil {
			return fmt.Errorf("%s does not lead yet: %w", s.Name, err)
		}
		return p.gates(ctx, out, force)
	}
	fmt.Fprintf(out, "%s leads. Its settings and its keys come first…\n", state.Leader)
	if _, err := p.waits(ctx, filesWithin, func(now State) bool { return !now.Files["settings"].At.IsZero() }); err != nil {
		return fmt.Errorf("The leader's settings are not here: %w", err)
	}
	if err := p.shows(ctx, out, "watastart", "--make"); err != nil { // the agent starts the database, once it is a copy
		return err
	}
	fmt.Fprintln(out, "Now the database, which takes some minutes…")
	if state, err = p.waits(ctx, readyWithin, func(now State) bool { return now.Ready == s.Name }); err != nil {
		return fmt.Errorf("The database is not in step yet (watacluster status), and WATA's programs are not started: %w", err)
	}
	if err := p.shows(ctx, out, "watastart"); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is ready to take over.\n", s.Name)
	if state.Files["history"].At.IsZero() {
		fmt.Fprintln(out, "Its backtests and its history of prices are still being copied (watacluster status): it is given the lead by order once they are here.")
	}
	return nil
}

// gates has the programs of the server that leads ask from now on whether it does: every container is made again.
func (p places) gates(ctx context.Context, out io.Writer, force bool) error {
	one := Agent{Options: Options{Host: p.host()}}
	if one.fits(ctx) == nil {
		fmt.Fprintln(out, "This server leads. watacluster invite lets another one come in.")
		return nil
	}
	words := []string{"full"}
	if force {
		words = append(words, "--force")
	}
	fmt.Fprintln(out, "WATA's containers are made again, so that they ask who leads…")
	if err := p.shows(ctx, out, "watadeploy", words...); err != nil {
		return fmt.Errorf("%w. This server leads, and trades as before; no other can come in until watacluster start has done it.", err)
	}
	fmt.Fprintln(out, "This server leads. watacluster invite lets another one come in.")
	return nil
}

// waits looks at the state until it is as wanted.
func (p places) waits(ctx context.Context, within time.Duration, so func(State) bool) (s State, err error) {
	ctx, end := context.WithTimeout(ctx, within)
	defer end()
	for {
		var now State
		if err = Tell(ctx, p.folder, "/state", nil, &now); err == nil && so(now) {
			return now, nil
		}
		if pause.For(ctx, p.lookEvery) != nil {
			if err == nil {
				err = fmt.Errorf("not within %s", within)
			}
			return s, err
		}
	}
}

// mayRenew says why the agent of this server is not to be made again now, nil when it may be. While the vote answers nobody, the
// server that leads goes on by the word that the agents give each other. One that was made again gives none and asks for none: it
// knows nothing of the lead before the vote answers it, not even whether it was taking it as it ended. An agent that does not run,
// one that only votes and one that was left behind have no part in that.
func (p places) mayRenew(ctx context.Context) error {
	if _, err := os.Lstat(filepath.Join(p.folder, settingsFile)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	silent := ""
	_, err := p.waits(ctx, voteLooks*p.lookEvery, func(now State) bool {
		if silent = now.Vote.Error; now.VoteOnly || now.LeftBehind {
			silent = ""
		}
		return silent == ""
	})
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil || silent == "":
		return nil
	}
	return fmt.Errorf("The vote does not answer this server: were its agent made again now, what trades could stop until it does. (%s)", silent)
}

// atWork waits until the agent of this server, just made again, has its part in what is decided: a deploy goes on to the next
// server then. A server that is in no cluster has nothing to wait for, and one that was left behind has no part to come.
func (p places) atWork(ctx context.Context) error {
	if _, err := os.Lstat(filepath.Join(p.folder, settingsFile)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	now, err := p.waits(ctx, workWithin, func(now State) bool {
		if now.LeftBehind {
			return true
		}
		if !now.VoteOnly {
			return !now.Vote.At.IsZero() && now.Vote.Error == ""
		}
		for _, one := range now.Reached {
			if !one.At.IsZero() && one.Error == "" {
				return true
			}
		}
		return false
	})
	switch {
	case err != nil:
		return fmt.Errorf("This server has no part in its cluster yet: %w", err)
	case now.LeftBehind:
		return errors.New(now.Refusal)
	}
	return nil
}

// standing is what this server is, for the commands of the others: nil where it is alone or leads, the reason otherwise.
func (p places) standing() error {
	if _, err := os.Lstat(filepath.Join(p.folder, settingsFile)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	s, err := Load(p.folder)
	if err != nil {
		return err
	}
	if s.VoteOnly {
		return errors.New("This server only votes: it holds nothing of WATA.")
	}
	now, err := lease.Now(p.lease)
	if err == nil {
		return nil
	}
	if now.Leader != "" && now.Leader != s.Name {
		return fmt.Errorf("%s leads, and this server (%s) holds a copy: do it there.", now.Leader, s.Name)
	}
	return err
}

// stopped is what is written down while WATA is stopped by hand on a server.
type stopped struct {
	Held bool `json:"held"` // automatic takeover was switched off for it
}

// StoppedFile is there meanwhile: the agent then leaves the database's container alone.
const StoppedFile = "stopped.json"

// rests is said before WATA is stopped by hand here: no other server is to take it for a server that died.
func (p places) rests(ctx context.Context, out io.Writer) error {
	at := filepath.Join(p.folder, StoppedFile)
	if _, err := Load(p.folder); errors.Is(err, ErrNoCluster) {
		return nil
	} else if err != nil {
		return err
	}
	var now stopped // what was held the last time that it was said, if it was not taken back since
	last, err := os.ReadFile(at)
	if err == nil {
		_ = json.Unmarshal(last, &now)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var s State
	holds := false
	if p.standing() == nil {
		if err := Tell(ctx, p.folder, "/state", nil, &s); err != nil {
			return err
		}
		holds = !s.Hold
	}
	// Written down first: whatever cuts this short, it is known who switched automatic takeover off.
	text, err := json.Marshal(stopped{Held: now.Held || holds})
	if err != nil {
		return err
	}
	if err := puts(at, text); err != nil {
		return err
	}
	if !holds {
		return nil
	}
	if err := Tell(ctx, p.folder, "/hold", switched{true}, nil); err != nil {
		err = fmt.Errorf("Automatic takeover could not be switched off, and another server would begin to trade: %w", err)
		// WATA is not to be stopped, then. Whether it was switched off after all is not known.
		limited, end := context.WithTimeout(context.WithoutCancel(ctx), askWithin)
		defer end()
		_ = Tell(limited, p.folder, "/hold", switched{false}, nil)
		if last != nil {
			return errors.Join(err, puts(at, last))
		}
		return errors.Join(err, os.Remove(at))
	}
	fmt.Fprintln(out, "Automatic takeover is switched off while WATA is stopped here.")
	return nil
}

// resumes is said once WATA runs again here.
func (p places) resumes(ctx context.Context, out io.Writer) error {
	at := filepath.Join(p.folder, StoppedFile)
	text, err := os.ReadFile(at)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var last stopped
	if err := json.Unmarshal(text, &last); err != nil {
		return err
	}
	if last.Held {
		err := Tell(ctx, p.folder, "/hold", switched{false}, nil)
		var s State
		switch {
		case err == nil:
			fmt.Fprintln(out, "Automatic takeover is switched on again.")
		case Tell(ctx, p.folder, "/state", nil, &s) != nil || s.Leader == "" || s.Leader == s.Server:
			return fmt.Errorf("Automatic takeover is still switched off (watacluster release, on the server that leads): %w", err)
		case s.Hold: // it was made to lead meanwhile, and alone may switch it on
			fmt.Fprintf(out, "%s leads by now, where automatic takeover is still switched off: watacluster release, on %s, switches it on again.\n", s.Leader, s.Leader)
		}
	}
	return os.Remove(at)
}

// tradesAlone says why the server that leaves may not trade by itself afterwards, nil when it may: it was the only one left. What it
// knew of its cluster is in a folder. By force, the vote being lost for good, nobody could be removed, and the operator says that
// the others are off and stay off: they are asked all the same, and so is the vote. It then led last, or holds the copy of the one
// that did.
func (p places) tradesAlone(ctx context.Context, folder string, s Settings, force bool) error {
	other := slices.IndexFunc(s.Members, func(m cluster.Member) bool { return m.Name != s.Name && !m.VoteOnly })
	switch {
	case s.VoteOnly:
		return errors.New("This server only votes: it has nothing to trade with.")
	case other >= 0 && !force:
		return fmt.Errorf("%s is still in the cluster and may lead it: two servers would trade. Remove it first, from the server that leads. If the vote is "+
			"lost for good, nobody can be removed: once the others are off and stay off, add --force, on the one that led last if you still have it.", s.Members[other].Name)
	case s.Forced != "":
		return errors.New("This server is taking the lead: wait until it has it.")
	case other < 0:
		return nil
	case s.Leader != s.Name && !replica.IsCopy(p.data()):
		return fmt.Errorf("%s led last, and this server has no copy of its data: it cannot go on alone.", cmp.Or(s.Leader, "Another server"))
	case p.canBeRead(ctx, s):
		return errors.New("The bucket answers: remove the others first, from the server that leads.")
	}
	key, err := link.KeyIn(folder)
	if err != nil {
		return err
	}
	for _, m := range s.Members {
		if m.Name == s.Name {
			continue
		}
		limited, end := context.WithTimeout(ctx, askWithin)
		c, err := link.Dial(limited, key, m.Address, m.Key, link.Calls)
		end()
		if err == nil {
			_ = c.Close()
			return fmt.Errorf("%s answers: it is not off, and two servers could trade. Switch it off first.", m.Name)
		}
	}
	return nil
}

// canBeRead says whether the bucket still gives the document of a cluster, whose agent does not run.
func (p places) canBeRead(ctx context.Context, s Settings) bool {
	store := p.store
	if store == nil {
		if s.VoteBy != ByBucket {
			return false
		}
		bucket, err := vote.NewBucket(*s.Place, nil)
		if err != nil {
			return false
		}
		store = bucket
	}
	limited, end := context.WithTimeout(ctx, askWithin)
	defer end()
	paper, err := store.Read(limited)
	if err == nil {
		_, err = paper.Open(s.Cluster, s.Secret)
	}
	return err == nil
}
