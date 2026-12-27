package agent

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/vote"
)

func membersOf(names ...string) (all []cluster.Member) {
	for _, one := range names {
		all = append(all, cluster.Member{Name: one, Address: one + ":7443"})
	}
	return all
}

// votersOf are some that vote, those of rest only listening.
func votersOf(votes, rest []string) (all []vote.Voter) {
	for _, one := range votes {
		all = append(all, vote.Voter{Name: one, Address: one + ":7443"})
	}
	for _, one := range rest {
		all = append(all, vote.Voter{Name: one, Address: one + ":7443", Listens: true})
	}
	return all
}

// taken is what Raft makes of a change.
func taken(voters []vote.Voter, t turn) []vote.Voter {
	voters = slices.Clone(voters)
	i := slices.IndexFunc(voters, func(one vote.Voter) bool { return one.Name == t.who.Name })
	switch {
	case t.do == removes:
		return slices.Delete(voters, i, i+1)
	case t.do == demotes:
		voters[i].Listens = true
	case i < 0:
		return append(voters, t.who)
	default:
		voters[i].Address = t.who.Address
		voters[i].Listens = voters[i].Listens && t.who.Listens // one that votes goes on, as it is told only where another is
	}
	return voters
}

func TestWhoVotesIsSettledInTurns(t *testing.T) {
	t.Parallel()
	lost := membersOf("a", "b", "c")
	lost[1].Lost, lost[2].Lost = true, true
	moved := membersOf("a", "b")
	moved[1].Address = "elsewhere:7443"
	for _, one := range []struct {
		what         string
		votes, rest  []string
		members      []cluster.Member
		leader       string
		silent       []string
		turns        int
		votes2, told []string
	}{
		{"alone", []string{"a"}, nil, membersOf("a"), "a", nil, 0, []string{"a"}, nil},
		{"a second one comes, and listens", []string{"a"}, nil, membersOf("a", "b"), "a", nil, 1, []string{"a"}, []string{"b"}},
		{"even one that does not answer yet", []string{"a"}, nil, membersOf("a", "b"), "a", []string{"b"}, 1, []string{"a"}, []string{"b"}},
		{"one that has another address by now", []string{"a"}, []string{"b"}, moved, "a", nil, 1, []string{"a"}, []string{"b"}},
		{"three that answer", []string{"a"}, []string{"b"}, membersOf("a", "b", "c"), "a", nil, 3, []string{"a", "b", "c"}, nil},
		{"three of which one does not answer", []string{"a"}, []string{"b"}, membersOf("a", "b", "c"), "a", []string{"b"}, 1, []string{"a"}, []string{"b", "c"}},
		{"three that vote, one of them silent", []string{"a", "b", "c"}, nil, membersOf("a", "b", "c"), "a", []string{"c"}, 0, []string{"a", "b", "c"}, nil},
		{"the lead went to the one that listens", []string{"a"}, []string{"b"}, membersOf("a", "b"), "b", nil, 2, []string{"b"}, []string{"a"}},
		{"and the one before is silent, whose vote is the only one", []string{"a"}, []string{"b"}, membersOf("a", "b"), "b", []string{"a"}, 0, []string{"a"}, []string{"b"}},
		{"the third is gone from the cluster", []string{"a", "b", "c"}, nil, membersOf("a", "b"), "a", []string{"c"}, 2, []string{"a"}, []string{"b"}},
		{"so is it, and the second one is silent", []string{"a", "b", "c"}, nil, membersOf("a", "b"), "a", []string{"b", "c"}, 0, []string{"a", "b", "c"}, nil},
		{"the others were left behind", []string{"a"}, []string{"b"}, lost, "a", []string{"b", "c"}, 1, []string{"a"}, nil},
	} {
		voters := votersOf(one.votes, one.rest)
		answers := func(name string) bool { return !slices.Contains(one.silent, name) }
		turns := 0
		for {
			next, is := nextTurn(voters, one.members, one.leader, answers)
			if !is || turns > 10 {
				break
			}
			voters, turns = taken(voters, next), turns+1
		}
		var told []string
		for _, v := range voters {
			if v.Listens {
				told = append(told, v.Name)
			}
		}
		votes := whoVote(voters)
		slices.Sort(votes)
		slices.Sort(told)
		if turns != one.turns || !slices.Equal(votes, one.votes2) || !slices.Equal(told, one.told) {
			t.Errorf("%s: %d turns, %v vote and %v listen", one.what, turns, votes, told)
		}
	}
}

// Whatever comes and goes, no turn leaves a vote that cannot decide where one could; and once all answer, the vote is as it should be.
func TestNoTurnEverEndsTheVote(t *testing.T) {
	t.Parallel()
	names := []string{"a", "b", "c", "d", "e"}
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 1))
		up := map[string]bool{"a": true}
		in := []string{"a"}
		leader := "a"
		voters := votersOf([]string{"a"}, nil)
		answers := func(name string) bool { return up[name] }
		settle := func() {
			for turns := 0; ; turns++ {
				next, is := nextTurn(voters, membersOf(in...), leader, answers)
				if !is {
					return
				}
				if turns > 20 {
					t.Fatalf("seed %d: it never ends: %v of %v, %v", seed, voters, in, next)
				}
				after := taken(voters, next)
				if !decide(whoVote(voters), answers) {
					return // nothing can be changed, and nothing is
				}
				if !decide(whoVote(after), answers) {
					t.Fatalf("seed %d: %s %s ends the vote: %v, up %v", seed, next.do, next.who.Name, voters, up)
				}
				voters = after
			}
		}
		for range 30 {
			switch one := names[r.IntN(len(names))]; r.IntN(4) {
			case 0: // it ends, or comes back
				up[one] = !up[one] || one == leader
			case 1:
				if !slices.Contains(in, one) {
					in, up[one] = append(in, one), true
				}
			case 2:
				if one != leader {
					in = allBut(in, one)
				}
			case 3:
				if slices.Contains(in, one) && up[one] {
					leader = one
				}
			}
			settle()
		}
		for _, one := range in {
			up[one] = true
		}
		for _, one := range whoVote(voters) {
			up[one] = true
		}
		settle()
		want := []string{leader}
		if len(in) >= 3 {
			want = slices.Sorted(slices.Values(in))
		}
		if got := slices.Sorted(slices.Values(whoVote(voters))); !slices.Equal(got, want) || len(voters) != len(in) {
			t.Fatalf("seed %d: %v vote of %v, %s leads", seed, voters, in, leader)
		}
	}
}
