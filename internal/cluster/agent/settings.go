// Package agent is what each server of a cluster runs beside WATA's containers: it votes, says to the programs whether they
// may act (internal/lease), and answers the other servers and the operator. The rules it follows are internal/cluster's.
package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/vote"
)

// Settings are what a server knows of its cluster from one start to the next. They hold secrets: the file is root's alone.
type Settings struct {
	Cluster  string           `json:"cluster"`
	Name     string           `json:"name"`
	Address  string           `json:"address"` // where the others reach it
	Listen   string           `json:"listen"`
	VoteOnly bool             `json:"vote_only,omitempty"`
	VoteBy   VoteBy           `json:"vote_by"`
	Place    *vote.Place      `json:"place,omitempty"`
	Secret   []byte           `json:"secret,omitempty"` // signs the document; a server that only votes has none
	Members  []cluster.Member `json:"members"`          // as last known, and so are Behind and Leader
	Behind   []cluster.Member `json:"behind,omitempty"` // left behind, then removed
	Leader   string           `json:"leader,omitempty"`
	Serial   int64            `json:"serial"` // with Term, the newest document known: none of before it is believed
	Term     int64            `json:"term,omitempty"`
	Forced   Forced           `json:"forced,omitempty"` // what is left to do of an operator's order to lead whatever the others say
	Over     string           `json:"over,omitempty"`   // why this server has no part any more in what is decided, for as long as it is in this cluster
	Begins   bool             `json:"begins,omitempty"` // the cluster is set up here: its first document is to be written
}

// Forced is how far this server is in taking the lead by order.
type Forced string

const (
	Rebuilds Forced = "rebuilds" // the vote goes on with itself alone
	Takes    Forced = "takes"    // the lead is taken as soon as the document is read
	Marks    Forced = "marks"    // the others are written down as lost: what they voted since is not known here
)

func (s Settings) edition() cluster.Edition { return cluster.Edition{Term: s.Term, Serial: s.Serial} }

// knows is what an agent that begins knows of the servers. The vote may not answer it for long.
func (s Settings) knows() *knows {
	return &knows{Edition: s.edition(), members: s.Members, behind: s.Behind, leader: s.Leader}
}

const settingsFile = "cluster.json"

// Port is the one that the servers talk over, unless told otherwise.
const Port = 7443

// ErrNoCluster is a server that is alone.
var ErrNoCluster = errors.New("This server is in no cluster.")

// Load reads the settings of a folder.
func Load(folder string) (s Settings, err error) {
	text, err := os.ReadFile(filepath.Join(folder, settingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return s, ErrNoCluster
	} else if err != nil {
		return s, err
	}
	if err := json.Unmarshal(text, &s); err != nil {
		return s, fmt.Errorf("The cluster's settings cannot be read: %w", err)
	}
	return s, s.check()
}

func (s Settings) check() error {
	switch {
	case s.Cluster == "" || s.Name == "" || s.Address == "" || s.Listen == "":
		return errors.New("The cluster's settings lack its id, or this server's name or address.")
	case s.VoteBy != ByBucket && s.VoteBy != ByServers:
		return errors.New("A cluster votes by a bucket or by its servers.")
	case !s.VoteOnly && len(s.Secret) < 32:
		return errors.New("The cluster's settings lack its secret.")
	case s.VoteOnly && s.VoteBy != ByServers:
		return errors.New("A server that only votes is of use where the servers vote.")
	case s.VoteBy == ByBucket && s.Place == nil:
		return errors.New("The cluster's settings lack its bucket.")
	}
	return checkAddress(s.Address)
}

func checkAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	number, wrong := strconv.Atoi(port)
	if err != nil || host == "" || wrong != nil || number < 1 || number > 65535 {
		return fmt.Errorf("%q is no address of a server: its host and its port, as 203.0.113.7:%d.", address, Port)
	}
	return nil
}

// Save writes them, whole or not at all.
func (s Settings) Save(folder string) error {
	text, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	return puts(filepath.Join(folder, settingsFile), append(text, '\n'))
}

// puts writes a file of this server's own, whole or not at all, for root alone.
func puts(at string, text []byte) error {
	file, err := os.OpenFile(at+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(text)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(at+".part", at)
}
