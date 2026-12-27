package cluster

import "time"

// What an agent says of the cluster, to the operator's commands and to the console.

// VoteBy is where a cluster votes.
type VoteBy string

// The two places.
const (
	ByBucket  VoteBy = "bucket"  // a file of a storage bucket
	ByServers VoteBy = "servers" // the servers themselves, once they are three
)

// State is the cluster as one server sees it.
type State struct {
	Alone    bool               `json:"alone,omitempty"` // it is in no cluster, and nothing below is said but its release
	At       time.Time          `json:"at"`
	Server   string             `json:"server"`
	Release  string             `json:"release"`
	VoteOnly bool               `json:"vote_only,omitempty"`
	Leads    bool               `json:"leads"` // its programs may act
	Online   bool               `json:"online"`
	Leader   string             `json:"leader,omitempty"`
	Term     int64              `json:"term,omitempty"`
	Ready    string             `json:"ready,omitempty"`
	Hold     bool               `json:"hold,omitempty"`
	Refusal  string             `json:"refusal,omitempty"` // why this server would not take the lead by itself now
	Vote     Vote               `json:"vote"`
	Members  []Member           `json:"members"`
	Reached  map[string]Reached `json:"reached,omitempty"`
	History  []Change           `json:"history,omitempty"`
	Coming   *Coming            `json:"coming,omitempty"`
	Database Base               `json:"database"`
	Saxo     bool               `json:"saxo"` // it is reached
	Files    map[string]Files   `json:"files,omitempty"`
	Machine  *Machine           `json:"machine,omitempty"`
	// Beginning is how far it is in coming to its place, when the console asked for it.
	Beginning *Beginning `json:"beginning,omitempty"`
	// LeftBehind is for a server that has no part in the cluster any more, as Refusal says: it has to join again.
	LeftBehind bool `json:"left_behind,omitempty"`
	// ByOrder is for one that votes alone since it was told to lead by force, and could not in time: it leads by such an order only.
	ByOrder bool `json:"by_order,omitempty"`
}

// SilentAfter is how long another server may say nothing before it is taken for silent: the agents ask each other every 5 s.
const SilentAfter = 20 * time.Second

// Acts says whether the programs of a server may act, and whether that is known: what another one said is good for a while only.
func (s *State) Acts(name string, now time.Time) (acts, known bool) {
	if name == s.Server {
		return s.Leads, true
	}
	r := s.Reached[name]
	if r.Own == nil || now.Sub(r.At) > SilentAfter {
		return false, false
	}
	return r.Own.Leads, true
}

// Base is a server's database.
type Base struct {
	Primary bool             `json:"primary"` // written to, and no copy
	Silent  bool             `json:"silent,omitempty"`
	Behind  map[string]int64 `json:"behind,omitempty"` // to the leader, the copies: how many bytes each lacks
	Doing   string           `json:"doing,omitempty"`
}

// Vote is how the vote went last.
type Vote struct {
	By           VoteBy    `json:"by"`
	At           time.Time `json:"at,omitzero"` // the last one that was answered
	Milliseconds int64     `json:"milliseconds"`
	Error        string    `json:"error,omitempty"`
	Voters       int       `json:"voters,omitempty"` // the servers that have a vote, where they vote
}

// Reached is another server, as last asked.
type Reached struct {
	At           time.Time `json:"at,omitzero"` // the last time it answered
	Milliseconds int64     `json:"milliseconds"`
	Release      string    `json:"release,omitempty"`
	Saxo         bool      `json:"saxo,omitempty"` // it reaches Saxo
	Error        string    `json:"error,omitempty"`
	Ahead        int64     `json:"ahead_milliseconds"` // its clock, of this server's
	Own          *Own      `json:"own,omitempty"`      // what it said of itself
}

// Own is what a server says of itself to the others.
type Own struct {
	At      time.Time        `json:"at"`
	Leads   bool             `json:"leads,omitempty"` // its programs may act
	Online  bool             `json:"online"`
	Saxo    bool             `json:"saxo"`
	Refusal string           `json:"refusal,omitempty"` // why it would not take over were the leader to end now
	Vote    Vote             `json:"vote"`
	Files   map[string]Files `json:"files,omitempty"`
	Doing   string           `json:"doing,omitempty"`
	Silent  bool             `json:"silent,omitempty"`
	Machine *Machine         `json:"machine,omitempty"`
}

// Files are a set of them, on a server that copies the leader's.
type Files struct {
	At    time.Time `json:"at,omitzero"` // when the last copy that had them all began
	Error string    `json:"error,omitempty"`
}

// FilesLast is how old the copy of a set of files may be and still count as the leader's: a server that has an older one is not
// given the lead by order, and the Cluster page says so.
var FilesLast = map[string]time.Duration{"settings": 30 * time.Second, "history": 10 * time.Minute}

// Machine is a server as its system sees it.
type Machine struct {
	DiskFree   int         `json:"disk_free_percent"`
	MemoryFree int         `json:"memory_free_percent,omitempty"`
	Containers []Container `json:"containers"`
}

// Container is one of the server's, running or not.
type Container struct {
	Name    string `json:"name"`
	State   string `json:"state"`   // Docker's word: running, exited, restarting…
	Release string `json:"release"` // of its image
	Since   string `json:"since"`   // in Docker's words: "Up 3 hours"
}

// Coming is a server that asks to come in.
type Coming struct {
	Name     string    `json:"name"`
	Address  string    `json:"address"`
	Key      string    `json:"key"`
	VoteOnly bool      `json:"vote_only,omitempty"`
	Seen     string    `json:"seen_from"` // where it really asked from
	At       time.Time `json:"at"`
}

// Beginning is how far a server is in coming to its place in a cluster, when it was asked from the console.
type Beginning struct {
	Lines []string  `json:"lines"` // what was said, the last ones
	Error string    `json:"error,omitempty"`
	Done  bool      `json:"done"`
	At    time.Time `json:"at"`
}

// Creating is what a cluster is set up with. The bucket's fields are for one that votes there.
type Creating struct {
	Name      string `json:"name"`
	Address   string `json:"address"`
	VoteBy    VoteBy `json:"vote_by"`
	Endpoint  string `json:"endpoint,omitempty"`
	Region    string `json:"region,omitempty"`
	Bucket    string `json:"bucket,omitempty"`
	Folder    string `json:"folder,omitempty"`
	KeyID     string `json:"key_id,omitempty"`
	SecretKey string `json:"secret_key,omitempty"`
}
