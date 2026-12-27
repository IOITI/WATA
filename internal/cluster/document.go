// Package cluster holds the rules by which several servers settle which one of them leads.
//
// One small document says it. It is kept where the servers vote (internal/cluster/vote), and is replaced only by a server that
// had read the one standing there. What each server may do of it, and when, is here: computed from what it is told, with no
// network, no clock and no process of its own, so that a test can live through years of failures.
package cluster

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"
)

// Document says who leads.
type Document struct {
	Cluster string   `json:"cluster"`         // which cluster it is of
	Serial  int64    `json:"serial"`          // one more at each write
	Term    int64    `json:"term"`            // one more each time another server leads
	Leader  string   `json:"leader"`          // the server that leads
	Ready   string   `json:"ready,omitempty"` // the one whose copy holds every confirmed write, which may take over by itself
	Hold    bool     `json:"hold,omitempty"`  // nobody takes over by itself
	Members []Member `json:"members"`
	Behind  []Member `json:"behind,omitempty"`  // left behind, then removed: they may believe that they lead, and are told that they do not
	History []Change `json:"history,omitempty"` // the last changes of the lead, oldest first
	Writer  string   `json:"writer"`
	Write   string   `json:"write"` // the write's own id: how a server whose answer was lost knows its own
}

// Member is a server of the cluster.
type Member struct {
	Name     string `json:"name"`
	Address  string `json:"address"`             // host and port of its agent
	Key      string `json:"key"`                 // the digest of its public key, which the others hold it to
	VoteOnly bool   `json:"vote_only,omitempty"` // it holds nothing of WATA, and never leads
	Lost     bool   `json:"lost,omitempty"`      // left behind as another was made to lead without a majority: it has to join again
}

// Change is a server that took the lead.
type Change struct {
	At   time.Time `json:"at"`
	Term int64     `json:"term"`
	From string    `json:"from,omitempty"`
	To   string    `json:"to"`
	How  How       `json:"how"`
}

// How a server came to lead.
type How string

const (
	Created How = "created" // the cluster was set up on it
	Took    How = "took"    // it took over by itself
	Given   How = "given"   // the one before gave it the lead
	Forced  How = "forced"  // the operator made it lead
)

// changesKept is how many changes a document remembers, and behindKept how many servers that were left behind.
const (
	changesKept = 20
	behindKept  = 8
)

// Edition is which document one is, among all that there have been.
type Edition struct{ Term, Serial int64 }

// After says whether it follows another. Its term counts first: where one server was made to vote alone, those it left behind may
// have gone on counting their own serials.
func (e Edition) After(other Edition) bool {
	return e.Term > other.Term || e.Term == other.Term && e.Serial > other.Serial
}

// Edition is the document's own.
func (d Document) Edition() Edition { return Edition{d.Term, d.Serial} }

var (
	nameForm = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
	keyForm  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Member gives a server by its name, nil for one that is none of the cluster's.
func (d Document) Member(name string) *Member {
	if i := slices.IndexFunc(d.Members, func(m Member) bool { return m.Name == name }); i >= 0 {
		return &d.Members[i]
	}
	return nil
}

// holdsData says whether a server is one that may lead.
func (d Document) holdsData(name string) bool {
	m := d.Member(name)
	return m != nil && !m.VoteOnly && !m.Lost
}

// copied is the document apart from the one it comes from.
func (d Document) copied() Document {
	d.Members, d.Behind, d.History = slices.Clone(d.Members), slices.Clone(d.Behind), slices.Clone(d.History)
	return d
}

// Takes puts a server in the cluster: in its own place, when it is one that was let in already.
func (d *Document) Takes(m Member) {
	same := func(one Member) bool { return one.Key == m.Key }
	d.Behind = slices.DeleteFunc(slices.Clone(d.Behind), func(one Member) bool { return same(one) || one.Address == m.Address })
	if i := slices.IndexFunc(d.Members, same); i >= 0 {
		d.Members[i] = m
		return
	}
	d.Members = append(d.Members, m)
}

// Leaves takes a server out of the cluster. One that was left behind is remembered: switched on again, it would still believe
// that it leads, by the vote that it knows.
func (d *Document) Leaves(name string) {
	if m := d.Member(name); m != nil && m.Lost && !m.VoteOnly {
		d.Behind = append(slices.Clone(d.Behind), *m)
		d.Behind = d.Behind[max(0, len(d.Behind)-behindKept):]
	}
	d.Members = slices.DeleteFunc(d.Members, func(m Member) bool { return m.Name == name })
}

// Check refuses a document that cannot be one.
func (d Document) Check() error {
	switch {
	case d.Cluster == "" || d.Serial < 1 || d.Term < 1 || d.Write == "":
		return errors.New("The cluster's document lacks its cluster, its serial, its term or its write.")
	case !d.holdsData(d.Leader):
		return fmt.Errorf("The cluster's document names %q as the leader, which is no server that may lead.", d.Leader)
	case d.Ready != "" && (d.Ready == d.Leader || !d.holdsData(d.Ready)):
		return fmt.Errorf("The cluster's document names %q as ready to take over, which is no server that may.", d.Ready)
	}
	names, keys := map[string]bool{}, map[string]bool{}
	for _, m := range d.Members {
		switch {
		case !nameForm.MatchString(m.Name):
			return fmt.Errorf("%q is no name of a server: small letters, digits and dashes, 32 at most.", m.Name)
		case !keyForm.MatchString(m.Key) || m.Address == "":
			return fmt.Errorf("The server %s has no address or no key.", m.Name)
		case names[m.Name] || keys[m.Key]:
			return fmt.Errorf("The server %s is in the cluster twice.", m.Name)
		}
		names[m.Name], keys[m.Key] = true, true
	}
	return nil
}

// Paper is a document as it is kept: signed, with its serial beside it for a server that votes without the cluster's secret.
type Paper struct {
	Serial    int64  `json:"serial"`
	Text      string `json:"document"`
	Signature string `json:"signature"`
}

// ErrNotSigned is a paper that no server of this cluster wrote.
var ErrNotSigned = errors.New("The cluster's document is not signed by a server of this cluster.")

func signature(text string, secret []byte) string {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte("wata-cluster/1\n" + text))
	return hex.EncodeToString(h.Sum(nil))
}

// Sign makes the paper of a document.
func (d Document) Sign(secret []byte) (Paper, error) {
	if err := d.Check(); err != nil {
		return Paper{}, err
	}
	text, err := json.Marshal(d)
	if err != nil {
		return Paper{}, err
	}
	return Paper{Serial: d.Serial, Text: string(text), Signature: signature(string(text), secret)}, nil
}

// Open reads a paper of this cluster. One that is another's, was changed, or cannot be one is an error: never a lead to take.
func (p Paper) Open(cluster string, secret []byte) (d Document, err error) {
	if !hmac.Equal([]byte(p.Signature), []byte(signature(p.Text, secret))) {
		return Document{}, ErrNotSigned
	}
	if err := json.Unmarshal([]byte(p.Text), &d); err != nil {
		return Document{}, fmt.Errorf("The cluster's document cannot be read: %w", err)
	}
	if d.Cluster != cluster || d.Serial != p.Serial {
		return Document{}, errors.New("The cluster's document is another cluster's, or was put under another serial.")
	}
	return d, d.Check()
}
