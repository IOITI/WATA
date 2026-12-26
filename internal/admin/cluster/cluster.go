// Package cluster is the console's Cluster page: the servers that WATA runs on, which of them leads, whether another one could
// take over, and what the operator may ask of them. What is known of them is the agent's (watacluster), which this reaches by
// a socket and which checks again whatever is asked.
package cluster

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/cluster"
)

// The sockets of the folder that this container has in common with the agent of its server, and with nothing else.
const (
	agentSocket  = "agent/agent.sock"
	LeaderSocket = "agent/leader.sock" // whatever is said to it is said to the console of the server that leads
	OwnSocket    = "own/admin.sock"    // where the console answers what comes from the other servers
)

const (
	askWithin = 15 * time.Second // an order waits for the vote
	lookAfter = 3 * time.Second
	mostSaid  = 4 << 20
)

// Agent is the one of this server.
type Agent struct{ Folder string }

func (a Agent) client() *http.Client {
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", filepath.Join(a.Folder, agentSocket))
	}}}
}

// Ask asks something of it. What it refuses is refused in its own words.
func (a Agent) Ask(ctx context.Context, path string, asked, into any) error {
	text, err := json.Marshal(asked)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://wata"+path, bytes.NewReader(text))
	if err != nil {
		return err
	}
	answer, err := a.client().Do(r)
	if err != nil {
		return refuse.Unavailablef("watacluster: the agent of this server does not answer: %w", errors.Unwrap(err))
	}
	defer answer.Body.Close()
	said, err := io.ReadAll(io.LimitReader(answer.Body, mostSaid))
	if err != nil {
		return refuse.Unavailablef("watacluster: %w", err)
	}
	if answer.StatusCode != http.StatusOK {
		var no struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(said, &no) != nil || no.Error == "" {
			return refuse.Unavailablef("watacluster: it refused (%d)", answer.StatusCode)
		}
		return refuse.NotPossiblef("%s", no.Error)
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(said, into)
}

// State is the cluster as this server sees it now.
func (a Agent) State(ctx context.Context) (s cluster.State, err error) {
	ctx, end := context.WithTimeout(ctx, lookAfter)
	defer end()
	err = a.Ask(ctx, "/state", struct{}{}, &s)
	return s, err
}
