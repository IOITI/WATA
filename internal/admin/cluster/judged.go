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
	Why    string  `json:"why,omitempty"` // it is not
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

	voteSilent  = 20 * time.Second
	clocksApart = 2 * time.Second // what a signal's age, or Saxo's login, would no longer bear
	leastDisk   = 10              // percent
	decides     = "about 20 s"
)

// Judge says what a state of the cluster comes to.
func Judge(s cluster.State, now time.Time) Judged {
	j := Judged{Servers: []Server{}}
	for _, m := range s.Members {
		if m.Name != s.Leader && !m.VoteOnly {
			j.Servers = append(j.Servers, judge(s, m, now))
		}
	}
	able := slices.IndexFunc(j.Servers, func(one Server) bool { return one.Able })
	acts, known := s.Acts(s.Leader, now)
	switch {
	case s.LeftBehind:
		j.Title, j.Then, j.Trouble = s.Server+" was left behind.", s.Refusal, s.Server+" was left behind, and has to join again"
		return j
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
	case known && !acts:
		j.Title, j.Then = s.Leader+" led last, and does not trade now.", "It takes the lead up again, or gives it to another server: that lasts some seconds."
		j.Trouble, j.Grave = s.Leader+", which led, does not trade now", true
		vote := s.Vote
		if s.Leader != s.Server {
			vote = s.Reached[s.Leader].Own.Vote
		}
		if vote.Error != "" {
			j.Trouble += ": the vote does not answer it. " + trimmed(vote.Error)
			j.Then = "It leads again by itself once the vote answers it. Until then nothing trades, unless another server is made to lead."
		}
		if s.ByOrder && s.Leader == s.Server {
			j.Trouble += ": it was told to lead by force, which could not be done in time"
			j.Then = "It votes alone since then, and leads by such an order only: nothing trades until it is given again."
		}
		if able >= 0 {
			j.Then = fmt.Sprintf("%s takes the lead by itself, unless %s has it again first.", j.Servers[able].Name, s.Leader)
		}
		return j
	case len(j.Servers) == 0:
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
		j.Trouble, j.Grave = "The vote has not answered for a while: "+trimmed(s.Vote.Error)+". ", len(j.Servers) > 0 && able < 0
		if able < 0 {
			j.Trouble += "Nobody can take over until it does"
		} else {
			j.Trouble += j.Servers[able].Name + " reaches it, and would take over"
		}
	}
	for _, m := range s.Members {
		if j.Trouble == "" && m.Name != s.Leader && !m.Lost && !answers(s, m.Name, now) {
			j.Trouble = fmt.Sprintf("%s, which %s, does not answer", m.Name, map[bool]string{true: "votes", false: "holds a copy"}[m.VoteOnly])
		}
	}
	return j
}

// How bad a trouble is.
const (
	covered  = 1 + iota // another server would take over all the same
	bare                // none would
	stopping            // what trades is close to stopping
)

func (j Judged) grade() int64 {
	switch {
	case j.Trouble == "":
		return 0
	case j.Grave:
		return stopping
	case slices.ContainsFunc(j.Servers, func(one Server) bool { return one.Able }):
		return covered
	}
	return bare
}

// answers says whether a server does, as far as this one knows.
func answers(s cluster.State, name string, now time.Time) bool {
	return name == s.Server || now.Sub(s.Reached[name].At) <= cluster.SilentAfter
}

// trimmed is a sentence to go on after.
func trimmed(sentence string) string { return strings.TrimRight(sentence, ". ") }

// leaderSilent is for a server that waits: whether the leader stopped answering it, or never did since its agent began.
func leaderSilent(s cluster.State, now time.Time) bool {
	r := s.Reached[s.Leader]
	return !answers(s, s.Leader, now) && (!r.At.IsZero() || r.Error != "")
}

// missed says which servers do not answer without whose votes another one could not take over, were the leader gone: nobody when
// enough of those who vote would be left to decide. The leader alone knows, which counts the votes.
func missed(s cluster.State, to string, now time.Time) (silent []string) {
	votes := 1 // its own
	for _, m := range s.Members {
		switch {
		case m.Lost || m.Name == s.Leader || m.Name == to:
		case answers(s, m.Name, now):
			votes++
		default:
			silent = append(silent, m.Name)
		}
	}
	if votes*2 > s.Vote.Voters {
		return nil
	}
	return silent
}

// whyNot goes on after what it explains: what the server that comes closest lacks first.
func whyNot(s cluster.State, servers []Server) string {
	if s.Hold {
		return ": automatic takeover is switched off"
	}
	best, fewest := "", 100
	for _, one := range servers {
		failed := 0
		for _, c := range one.Checks {
			if c.stops() {
				failed++
			}
		}
		if failed > 0 && failed < fewest {
			why := trimmed(one.Why)
			if strings.HasPrefix(why, "It") {
				why = "i" + why[1:]
			}
			best, fewest = ". "+one.Name+": "+why, failed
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
		case now.Sub(r.At) > cluster.SilentAfter:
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
	case len(missed(s, m.Name, now)) > 0:
		silent := missed(s, m.Name, now)
		add("takeover", false, "", "It would not have enough votes with %s gone: %s %s not answer.", s.Leader, strings.Join(silent, " and "), map[bool]string{true: "does", false: "do"}[len(silent) == 1])
	case own != nil && own.Refusal != "":
		add("takeover", false, "", "%s", own.Refusal)
	default:
		add("takeover", own != nil, "It would take over by itself.", "It cannot be asked.")
	}
	if i := slices.IndexFunc(one.Checks, Check.stops); i >= 0 {
		one.Why = one.Checks[i].Detail
	}
	one.Able = s.Ready == m.Name && one.Why == ""
	return one
}

// decisive are the checks without which a server does not take over. The others are to be seen to: a server whose disk is
// nearly full, or with files of a minute ago, takes over all the same.
var decisive = map[string]bool{"reached": true, "database": true, "vote": true, "internet": true, "takeover": true}

func (c Check) stops() bool { return c.State != pass && decisive[c.Name] }

// lateFiles says which files are not the leader's, "" when all are.
func lateFiles(files map[string]cluster.Files, now time.Time) string {
	for _, one := range []struct{ name, words string }{{"settings", "Its settings and keys"}, {"history", "Its backtests and price history"}} {
		switch f := files[one.name]; {
		case f.At.IsZero():
			return one.words + " have not all been copied yet."
		case now.Sub(f.At) > cluster.FilesLast[one.name]:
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
