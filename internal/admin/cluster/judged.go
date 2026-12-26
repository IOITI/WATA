package cluster

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/cluster"
)

// Judged is what the state comes to, in words: they are the same on the page, in the health and on Telegram.
type Judged struct {
	Title   string   `json:"title"`   // who leads, and who is ready
	Then    string   `json:"then"`    // what would happen were the leader to stop now
	Trouble string   `json:"trouble"` // what the operator has to see to, "" for nothing
	Grave   bool     `json:"grave"`   // what trades is close to stopping
	Servers []Server `json:"servers"`
}

// Server is one of those that could lead, but the one that does: whether it could take over now, check by check.
type Server struct {
	Name   string  `json:"name"`
	Able   bool    `json:"able"`
	Checks []Check `json:"checks"`
}

// Check is one thing that a takeover needs.
type Check struct {
	Name   string `json:"name"`
	State  string `json:"state"` // pass, fail, or open while it is not known
	Detail string `json:"detail"`
}

const (
	pass = "pass"
	fail = "fail"
	open = "open"

	silentAfter = 20 * time.Second // agents ask each other every 5 s
	voteSilent  = 20 * time.Second
	clocksApart = 2 * time.Second // what a signal's age, or Saxo's login, would no longer bear
	leastDisk   = 10              // percent
	decides     = "about 20 s"
)

// Judge says what a state of the cluster comes to.
func Judge(s cluster.State, now time.Time) Judged {
	j := Judged{Servers: []Server{}}
	var others, votes []cluster.Member
	for _, m := range s.Members {
		switch {
		case m.Name == s.Leader:
		case m.VoteOnly:
			votes = append(votes, m)
		default:
			others = append(others, m)
			j.Servers = append(j.Servers, judge(s, m, now))
		}
	}
	able := slices.IndexFunc(j.Servers, func(one Server) bool { return one.Able })
	switch {
	case s.Leader == "":
		j.Title, j.Trouble, j.Grave = "No server is known to lead.", "No server is known to lead", true
	case leaderSilent(s, now):
		j.Title, j.Trouble, j.Grave = s.Leader+" does not answer.", s.Leader+", which led, does not answer", true
		if able >= 0 {
			j.Then = fmt.Sprintf("%s takes the lead by itself, about 20 s after it last heard of %s.", j.Servers[able].Name, s.Leader)
		} else {
			j.Then = "No server takes over by itself. Nothing trades, unless " + s.Leader + " still runs out of reach."
			j.Trouble += ". No server takes over" + whyNot(s, j.Servers)
		}
	case len(others) == 0:
		j.Title = s.Leader + " leads, alone."
		j.Then = fmt.Sprintf("If %s stopped now, nothing would trade: no other server holds a copy.", s.Leader)
	case able >= 0:
		name := j.Servers[able].Name
		j.Title = fmt.Sprintf("%s leads. %s is ready to take over.", s.Leader, name)
		j.Then = fmt.Sprintf("If %s stopped now, %s would lead after %s, and no confirmed write would be lost.", s.Leader, name, decides)
	default:
		j.Title = fmt.Sprintf("%s leads. No server would take over by itself.", s.Leader)
		j.Then = fmt.Sprintf("If %s stopped now, nothing would trade until you had another server lead.", s.Leader)
		j.Trouble = "No server would take over" + whyNot(s, j.Servers)
	}
	silent := s.Vote.Error != "" && now.Sub(s.Vote.At) > voteSilent && !s.VoteOnly
	if silent && s.Leader != "" {
		j.Trouble, j.Grave = "The vote has not answered for a while: "+trimmed(s.Vote.Error)+". Nobody can take over until it does", len(others) > 0 && able < 0
	}
	for _, m := range votes {
		if r := s.Reached[m.Name]; j.Trouble == "" && m.Name != s.Server && now.Sub(r.At) > silentAfter {
			j.Trouble = fmt.Sprintf("%s, which votes, does not answer", m.Name)
		}
	}
	return j
}

// trimmed is a sentence to go on after.
func trimmed(sentence string) string { return strings.TrimRight(sentence, ". ") }

// leaderSilent is for a server that waits: whether the leader stopped answering it.
func leaderSilent(s cluster.State, now time.Time) bool {
	r := s.Reached[s.Leader]
	return s.Server != s.Leader && !r.At.IsZero() && now.Sub(r.At) > silentAfter
}

// whyNot goes on after what it explains: the first check that fails, of the server that comes closest.
func whyNot(s cluster.State, servers []Server) string {
	if s.Hold {
		return ": automatic takeover is switched off"
	}
	best, fewest := "", 100
	for _, one := range servers {
		failed := slices.DeleteFunc(slices.Clone(one.Checks), func(c Check) bool { return c.State == pass })
		if len(failed) > 0 && len(failed) < fewest {
			why := trimmed(failed[0].Detail)
			if strings.HasPrefix(why, "It") {
				why = "i" + why[1:]
			}
			best, fewest = ". "+one.Name+": "+why, len(failed)
		}
	}
	return best
}

// judge says whether a server could take over, by what this one knows of it.
func judge(s cluster.State, m cluster.Member, now time.Time) Server {
	one := Server{Name: m.Name}
	add := func(name string, good bool, right, wrong string, values ...any) {
		c := Check{Name: name, State: pass, Detail: right}
		if !good {
			c.State, c.Detail = fail, fmt.Sprintf(wrong, values...)
		}
		one.Checks = append(one.Checks, c)
	}
	own, release, ahead := (*cluster.Own)(nil), s.Release, int64(0)
	if m.Name == s.Server {
		own = &cluster.Own{At: now, Online: s.Online, Saxo: s.Saxo, Vote: s.Vote, Files: s.Files, Doing: s.Database.Doing, Silent: s.Database.Silent, Machine: s.Machine}
		if leaderSilent(s, now) {
			own.Refusal = s.Refusal
		}
	} else {
		r := s.Reached[m.Name]
		switch {
		case m.Lost:
			add("reached", false, "", "It was left behind when another was made to lead: it has to join again.")
		case r.At.IsZero():
			add("reached", false, "", "It has not answered yet.")
		case now.Sub(r.At) > silentAfter:
			add("reached", false, "", "It has not answered since %s UTC.", r.At.UTC().Format("15:04:05"))
		default:
			add("reached", true, fmt.Sprintf("It answers in %d ms.", r.Milliseconds), "")
			own, release, ahead = r.Own, r.Release, r.Ahead
		}
	}
	behind, known := s.Database.Behind[m.Name]
	switch {
	case s.Ready == m.Name:
		add("database", true, "Its copy holds every confirmed write.", "")
	case own != nil && own.Doing != "":
		add("database", false, "", "It is %s.", own.Doing)
	case own != nil && own.Silent:
		add("database", false, "", "Its database does not answer.")
	case known && behind > 0:
		add("database", false, "", "Its copy lacks %s.", size(behind))
	case s.Ready != "":
		add("database", false, "", "%s is the one whose copy is waited for.", s.Ready)
	default:
		add("database", false, "", "Its copy is not known to hold every confirmed write.")
	}
	if own == nil {
		for _, name := range []string{"files", "release", "clocks", "vote", "internet", "disk"} {
			one.Checks = append(one.Checks, Check{Name: name, State: open, Detail: "Not known while it does not answer."})
		}
	} else {
		late := lateFiles(own.Files, now)
		add("files", late == "", "Its files are the leader's.", "%s", late)
		leaders := s.Release
		if s.Leader != s.Server {
			leaders = s.Reached[s.Leader].Release
		}
		add("release", release == leaders || leaders == "", "It runs the leader's release, "+release+".", "It runs %s, and the leader %s.", release, leaders)
		apart := max(ahead, -ahead)
		add("clocks", apart < clocksApart.Milliseconds(), "The clocks agree.", "Its clock is %.1f s from this server's.", float64(apart)/1000)
		add("vote", own.Vote.Error == "" && !own.Vote.At.IsZero(), fmt.Sprintf("It reaches the vote, in %d ms.", own.Vote.Milliseconds), "It does not reach the vote. %s", own.Vote.Error)
		add("internet", own.Online && own.Saxo, "It reaches the internet and Saxo.", "%s", map[bool]string{true: "It does not reach Saxo.", false: "It does not reach the internet."}[own.Online])
		if own.Machine == nil {
			one.Checks = append(one.Checks, Check{Name: "disk", State: open, Detail: "It has not said yet."})
		} else {
			add("disk", own.Machine.DiskFree >= leastDisk, fmt.Sprintf("%d %% of its disk is free.", own.Machine.DiskFree), "%d %% of its disk is free: %d %% are needed.", own.Machine.DiskFree, leastDisk)
		}
	}
	switch {
	case s.Hold:
		add("takeover", false, "", "Automatic takeover is switched off.")
	case s.Vote.Voters > 0 && s.Vote.Voters < 3:
		add("takeover", false, "", "The servers vote, and are not three yet: another one can only be made to lead by hand.")
	case own != nil && own.Refusal != "":
		add("takeover", false, "", "%s", own.Refusal)
	default:
		add("takeover", own != nil, "It would take over by itself.", "It cannot be asked.")
	}
	one.Able = s.Ready == m.Name && !slices.ContainsFunc(one.Checks, func(c Check) bool { return c.State != pass && decisive[c.Name] })
	return one
}

// decisive are the checks without which a server does not take over. The others are to be seen to: a server whose disk is
// nearly full, or with files of a minute ago, takes over all the same.
var decisive = map[string]bool{"reached": true, "database": true, "vote": true, "internet": true, "takeover": true}

// lateFiles says which files are not the leader's, "" when all are.
func lateFiles(files map[string]cluster.Files, now time.Time) string {
	for _, one := range []struct {
		name, words string
		within      time.Duration
	}{
		{"settings", "Its settings and keys", 30 * time.Second}, {"history", "Its backtests and price history", 10 * time.Minute},
	} {
		switch f := files[one.name]; {
		case f.At.IsZero():
			return one.words + " have not all been copied yet."
		case now.Sub(f.At) > one.within:
			why := ""
			if f.Error != "" {
				why = " " + f.Error
			}
			return fmt.Sprintf("%s are those of %s UTC.%s", one.words, f.At.UTC().Format("15:04:05"), why)
		}
	}
	return ""
}

func size(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(bytes)/(1<<20))
	}
	return fmt.Sprintf("%d kB", bytes>>10+1)
}
