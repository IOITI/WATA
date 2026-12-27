package agent

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/vote"
	"github.com/IOITI/wata/internal/pause"
)

const (
	codeLasts   = 15 * time.Minute // to be used
	comingLasts = 30 * time.Minute // to be let in, once used
	mostTries   = 5
	mostJoining = 4 << 10 // bytes that a server says to come in: whoever sends them may be anybody
	codeStart   = "wata-"
)

// invitation is what the code holds: where to come, which key answers there, and the word that is good once.
type invitation struct {
	Address string `json:"a"`
	Key     string `json:"k"`
	Word    string `json:"w"`
}

func (i invitation) code() string {
	text, _ := json.Marshal(i)
	return codeStart + base64.RawURLEncoding.EncodeToString(text)
}

func readCode(code string) (i invitation, err error) {
	text, is := strings.CutPrefix(strings.TrimSpace(code), codeStart)
	decoded, err := base64.RawURLEncoding.DecodeString(text)
	if !is || err != nil || json.Unmarshal(decoded, &i) != nil || i.Address == "" || len(i.Key) != 64 || i.Word == "" {
		return i, errors.New("This is no code of an invitation: copy it whole.")
	}
	return i, nil
}

// door is the one invitation there may be at a time. It is kept in memory alone.
type door struct {
	mu     sync.Mutex
	word   string
	until  time.Time
	tries  int
	coming *Coming
	in     *Settings // what it is given once it is let in
}

func (d *door) open(now time.Time) bool { return d.word != "" && now.Before(d.until) }

func (d *door) isOpen() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.open(time.Now())
}

// expects says whether a server is still to come, from nobody knows where.
func (d *door) expects() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.in == nil && d.open(time.Now())
}

func (d *door) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.word, d.coming, d.in = "", nil, nil
}

func (d *door) invite(now time.Time) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.word, d.until, d.tries, d.coming, d.in = rand.Text(), now.Add(codeLasts), 0, nil, nil
	return d.word
}

func (d *door) waiting() *Coming {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.coming == nil || d.in != nil || !d.open(time.Now()) {
		return nil
	}
	one := *d.coming
	return &one
}

type joining struct {
	Word     string `json:"word"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	VoteOnly bool   `json:"vote_only,omitempty"`
}

type joined struct {
	Settings *Settings `json:"settings,omitempty"` // none while the operator has not let it in
}

// knock takes a server that asks, and tells whether it was let in. The word is good for the first key that brings it.
func (d *door) knock(asked joining, from *link.Conn) (*Settings, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	if !d.open(now) || subtle.ConstantTimeCompare([]byte(asked.Word), []byte(d.word)) != 1 {
		if d.tries++; d.tries >= mostTries && d.coming == nil {
			d.word = ""
		}
		return nil, errors.New("This code is not good any more. Ask for another.")
	}
	if d.coming == nil {
		host, _, _ := net.SplitHostPort(from.RemoteAddr().String())
		if asked.Address == "" {
			asked.Address = net.JoinHostPort(host, strconv.Itoa(Port))
		}
		if err := checkAddress(asked.Address); err != nil {
			return nil, err
		}
		d.coming = &Coming{Name: asked.Name, Address: asked.Address, Key: from.Key, VoteOnly: asked.VoteOnly, Seen: host, At: now.UTC()}
		d.until = now.Add(comingLasts)
	}
	if d.coming.Key != from.Key {
		return nil, errors.New("Another server came with this code. If it is not yours, turn it away and ask for another code.")
	}
	return d.in, nil
}

func (a *Agent) joinRoute(w http.ResponseWriter, r *http.Request) {
	var asked joining
	if !readOf(w, r, &asked, mostJoining) {
		return
	}
	settings, err := a.door.knock(asked, link.From(r.Context()))
	if err != nil {
		refuse(w, http.StatusForbidden, err)
		return
	}
	reply(w, joined{Settings: settings})
}

// Invite makes a code that lets one server ask to come in.
func (a *Agent) Invite() (string, error) {
	if !a.leading.Load() {
		return "", errors.New("Invite from the server that leads.")
	}
	return invitation{Address: a.settings.Address, Key: a.key.Print(), Word: a.door.invite(time.Now())}.code(), nil
}

// LetIn takes in the server that waits, if it is the one whose key the operator read on its screen.
func (a *Agent) LetIn(ctx context.Context, key string) error {
	coming := a.door.waiting()
	if coming == nil {
		return errors.New("No server waits to come in.")
	}
	if key != coming.Key {
		return errors.New("The server that waits has another key than the one given.")
	}
	if coming.VoteOnly && a.settings.VoteBy != ByServers {
		return errors.New("A server that only votes is of use where the servers vote, not with a bucket.")
	}
	member := cluster.Member{Name: coming.Name, Address: coming.Address, Key: coming.Key, VoteOnly: coming.VoteOnly}
	if err := a.change(ctx, func(d *cluster.Document) error {
		d.Takes(member) // once, though it is let in again before the vote answered
		return nil
	}); err != nil {
		return err
	}
	known := a.known.Load()
	given := Settings{Cluster: a.settings.Cluster, Name: member.Name, Address: member.Address, VoteOnly: member.VoteOnly, VoteBy: a.settings.VoteBy,
		Members: known.members, Behind: known.behind, Term: known.Term, Serial: known.Serial}
	if !member.VoteOnly {
		given.Secret, given.Place, given.Leader = a.settings.Secret, a.settings.Place, known.leader
	}
	a.door.mu.Lock()
	defer a.door.mu.Unlock()
	if a.door.coming == nil || a.door.coming.Key != key {
		return errors.New("The server that waited is gone.")
	}
	a.door.in = &given
	return nil
}

// Joins asks a cluster to take this server in, waits until the operator does, and keeps what it is given. told says what is
// waited for.
func Joins(ctx context.Context, folder, code, name, address, listen string, voteOnly bool, told func(string)) error {
	if _, err := Load(folder); !errors.Is(err, ErrNoCluster) {
		return errors.Join(errors.New("This server is in a cluster already, or was: it has to leave it first."), err)
	}
	invited, err := readCode(code)
	if err != nil {
		return err
	}
	if address != "" {
		if err := checkAddress(address); err != nil {
			return err
		}
	}
	key, err := link.KeyIn(folder)
	if err != nil {
		return err
	}
	client := link.Client(key, invited.Address, invited.Key, link.Join)
	defer client.CloseIdleConnections()
	asked := joining{Word: invited.Word, Name: name, Address: address, VoteOnly: voteOnly}
	said := false
	for {
		var answer joined
		err := call(ctx, client, "/join", asked, &answer)
		if refused := (*refusal)(nil); errors.As(err, &refused) || (err != nil && !said) {
			return err // refused, or not reached at all
		}
		if err == nil && answer.Settings != nil {
			answer.Settings.Listen = listen
			if err := answer.Settings.check(); err != nil {
				return err
			}
			if err := keepsHeld(folder, nil); err != nil { // nothing here is this cluster's yet
				return err
			}
			return answer.Settings.Save(folder)
		}
		if err == nil && !said {
			said = true
			told(fmt.Sprintf("The cluster knows that %s asks to come in. On the server that leads, compare this server's key, then let it in:\n\n  %s\n", name, Readable(key.Print())))
		}
		if err := pause.For(ctx, 2*time.Second); err != nil {
			return err
		}
	}
}

// Readable is a key as a person compares it.
func Readable(key string) string {
	var parts []string
	for len(key) > 4 {
		parts, key = append(parts, key[:4]), key[4:]
	}
	return strings.Join(append(parts, key), " ")
}

// Creates sets a cluster up on this server, which is to be its first leader.
func Creates(ctx context.Context, folder string, s Settings) error {
	if _, err := Load(folder); !errors.Is(err, ErrNoCluster) {
		return errors.Join(errors.New("This server is in a cluster already."), err)
	}
	key, err := link.KeyIn(folder)
	if err != nil {
		return err
	}
	s.Cluster, s.Secret, s.Begins = rand.Text(), make([]byte, 32), true
	if _, err := rand.Read(s.Secret); err != nil {
		return err
	}
	s.Members = []cluster.Member{{Name: s.Name, Address: s.Address, Key: key.Print()}}
	if err := s.check(); err != nil {
		return err
	}
	if err := first(s, "x", time.Now()).Check(); err != nil {
		return err
	}
	if s.VoteBy == ByBucket {
		bucket, err := vote.NewBucket(*s.Place, nil)
		if err != nil {
			return err
		}
		if err := bucket.Prove(ctx); err != nil {
			return err
		}
		if _, err := bucket.Read(ctx); !errors.Is(err, vote.ErrNone) {
			return errors.Join(errors.New("The bucket already holds the document of a cluster: use another folder of it, or remove the file first."), err)
		}
	}
	if err := holdsAll(folder, s.Name); err != nil {
		return err
	}
	return s.Save(folder)
}

// first is the document that a cluster begins with.
func first(s Settings, write string, now time.Time) cluster.Document {
	return cluster.Document{Cluster: s.Cluster, Serial: 1, Term: 1, Leader: s.Name, Members: s.Members, Writer: s.Name, Write: write,
		History: []cluster.Change{{At: now.UTC(), Term: 1, To: s.Name, How: cluster.Created}}}
}
