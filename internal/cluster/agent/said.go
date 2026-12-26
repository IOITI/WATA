package agent

import "github.com/IOITI/wata/internal/cluster"

// What an agent says of itself is known by the console too: it is with the rules (cluster.State).
type (
	State     = cluster.State
	Base      = cluster.Base
	Vote      = cluster.Vote
	Reached   = cluster.Reached
	Own       = cluster.Own
	Files     = cluster.Files
	Machine   = cluster.Machine
	Container = cluster.Container
	Coming    = cluster.Coming
	Beginning = cluster.Beginning
	VoteBy    = cluster.VoteBy
)

// Where a cluster votes.
const (
	ByBucket  = cluster.ByBucket
	ByServers = cluster.ByServers
)
