package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/pause"
)

// Who votes, where the servers do: all of them from three on, and before that the leader alone. Were two needed, the end of
// either would leave the other without a vote. The one that leads settles it, one change at a time.

// settles sees to it for as long as this server runs.
func (a *Agent) settles(ctx context.Context) {
	said := ""
	for {
		if a.leading.Load() && a.mends.Load() && a.over.Load() == nil {
			err := a.settlesOnce(ctx)
			words := ""
			if err != nil {
				words = err.Error()
			}
			if words != said && words != "" && ctx.Err() == nil {
				a.Log.Warn("The servers that vote could not all be settled, which is tried again: " + words)
			}
			said = words
		}
		next := time.NewTimer(a.looked())
		select {
		case <-ctx.Done():
		case <-a.begun: // it leads: the vote may still be another's alone
		case <-next.C:
		}
		if next.Stop(); ctx.Err() != nil {
			return
		}
	}
}

func (a *Agent) settlesOnce(ctx context.Context) error {
	a.settling.Lock()
	defer a.settling.Unlock()
	ctx, end := context.WithTimeout(ctx, voteWithin)
	defer end()
	for {
		voters, err := a.quorum.Voters()
		if err != nil {
			return err
		}
		a.voters.Store(int64(len(slices.DeleteFunc(slices.Clone(voters), func(one vote.Voter) bool { return one.Listens }))))
		next, is := nextTurn(voters, a.known.Load().members, a.settings.Name, a.reachedNow)
		if !is {
			return nil
		}
		if err := next.take(ctx, a.quorum); err != nil {
			return err
		}
		// It is done where the votes are ordered. This server is told a moment later.
		for told := false; !told; {
			if err := pause.For(ctx, 20*time.Millisecond); err != nil {
				return err
			}
			now, err := a.quorum.Voters()
			told = err != nil || !slices.Equal(now, voters)
		}
	}
}

// turn is one change of who votes. It takes place once most of those who vote afterwards agreed: made while they do not answer,
// it would leave nobody who can decide.
type turn struct {
	do  string
	who vote.Voter
}

const (
	adds    = "add" // it is told what is voted, or votes too
	demotes = "demote"
	removes = "remove"
)

func (t turn) take(ctx context.Context, q *vote.Quorum) error {
	switch t.do {
	case adds:
		return q.Add(ctx, t.who)
	case demotes:
		return q.Demote(ctx, t.who.Name)
	default:
		return q.Remove(ctx, t.who.Name)
	}
}

// nextTurn is the next change to be made, false when there is none, or none that can be made now. answers says of another server
// whether it does.
func nextTurn(voters []vote.Voter, members []cluster.Member, leader string, answers func(name string) bool) (t turn, is bool) {
	members = slices.DeleteFunc(slices.Clone(members), func(m cluster.Member) bool { return m.Lost })
	slices.SortStableFunc(members, func(a, b cluster.Member) int { // the leader's own vote comes first
		switch {
		case a.Name == leader && b.Name != leader:
			return -1
		case b.Name == leader && a.Name != leader:
			return 1
		}
		return 0
	})
	heard := func(name string) bool { return name == leader || answers(name) }
	reached := 0
	for _, m := range members {
		if heard(m.Name) {
			reached++
		}
	}
	votes := whoVote(voters)
	all := len(members) >= 3 && (reached >= 3 || len(votes) >= 3) // one of three that ends takes no vote away
	for _, m := range members {
		i := slices.IndexFunc(voters, func(one vote.Voter) bool { return one.Name == m.Name })
		if i < 0 || voters[i].Address != m.Address {
			return turn{adds, vote.Voter{Name: m.Name, Address: m.Address, Listens: !slices.Contains(votes, m.Name)}}, true
		}
	}
	for _, m := range members {
		if (all || m.Name == leader) && !slices.Contains(votes, m.Name) && heard(m.Name) && decide(append(slices.Clone(votes), m.Name), heard) {
			return turn{adds, vote.Voter{Name: m.Name, Address: m.Address}}, true
		}
	}
	for _, one := range voters {
		is := slices.ContainsFunc(members, func(m cluster.Member) bool { return m.Name == one.Name })
		if !is && (one.Listens || decide(allBut(votes, one.Name), heard)) {
			return turn{removes, one}, true
		}
	}
	for _, one := range voters {
		if !all && !one.Listens && one.Name != leader && slices.Contains(votes, leader) && decide(allBut(votes, one.Name), heard) {
			return turn{demotes, one}, true
		}
	}
	return t, false
}

func whoVote(voters []vote.Voter) (names []string) {
	for _, one := range voters {
		if !one.Listens {
			names = append(names, one.Name)
		}
	}
	return names
}

func allBut(names []string, name string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(one string) bool { return one == name })
}

// decide says whether most of those who vote are heard.
func decide(votes []string, heard func(string) bool) bool {
	n := 0
	for _, one := range votes {
		if heard(one) {
			n++
		}
	}
	return n*2 > len(votes)
}

// removes takes a server out of the cluster, and its vote before that: once it is cut off, it agrees to nothing more.
func (a *Agent) removes(ctx context.Context, name string) error {
	if known := a.known.Load(); a.quorum != nil && a.leading.Load() {
		if err := mayLeave(known.members, known.leader, name); err != nil {
			return err
		}
		a.settling.Lock()
		defer a.settling.Unlock()
		if err := a.takesTheVoteOf(ctx, name); err != nil {
			return err
		}
	}
	return a.change(ctx, func(d *cluster.Document) error {
		if err := mayLeave(d.Members, d.Leader, name); err != nil {
			return err
		}
		d.Leaves(name)
		return nil
	})
}

func mayLeave(members []cluster.Member, leader, name string) error {
	switch {
	case !slices.ContainsFunc(members, func(m cluster.Member) bool { return m.Name == name }):
		return fmt.Errorf("No server of the cluster is called %q.", name)
	case leader == name:
		return errors.New("The server that leads cannot be removed: have another lead first.")
	}
	return nil
}

func (a *Agent) takesTheVoteOf(ctx context.Context, name string) error {
	voters, err := a.quorum.Voters()
	if err != nil {
		return err
	}
	votes := whoVote(voters)
	if !slices.Contains(votes, name) {
		return nil
	}
	left := allBut(votes, name)
	heard := func(name string) bool { return name == a.settings.Name || a.reachedNow(name) }
	switch {
	case len(left) == 0:
		return fmt.Errorf("%s has the only vote, which comes to this server within some seconds: remove it then.", name)
	case !decide(votes, heard):
		return fmt.Errorf("Most of the servers that vote do not answer (%s): nobody can be removed without them. If they are off and stay off, "+
			"have this server lead by force (watacluster lead --force): it then votes alone, and they can be removed.", strings.Join(slices.DeleteFunc(votes, heard), ", "))
	case !decide(left, heard):
		silent := slices.DeleteFunc(left, heard)
		return fmt.Errorf("Without the vote of %s, those that are left could decide nothing: %s does not answer. Remove that one first, or have it answer.", name, strings.Join(silent, " and "))
	}
	return a.quorum.Remove(ctx, name)
}
