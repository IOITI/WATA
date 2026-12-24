package tools

import (
	"context"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
)

// OpsReads are what the agent reads of the admin itself, built by the console (internal/admin/agentreads): the health as
// System shows it, a service's log lines (nil unless the settings let the agent read them), trading now as the
// dashboard's overview reads it, what changed in a window, the TA engine's last minutes and what waits to be deployed
// (nil while the admin has neither). None of them is the service itself.
type OpsReads struct {
	Health  func(ctx context.Context) (*pyjson.Object, error)
	Logs    func(service string, lines int, level, contains string) (*pyjson.Object, error)
	Trading func(ctx context.Context) (*pyjson.Object, error)
	Changes func(ctx context.Context, since, until time.Time) (*pyjson.Object, error)
	Engine  func(ctx context.Context) (*pyjson.Object, error)
	Release func(ctx context.Context) (*pyjson.Object, error)
}

// offered are the reads given, by the name of their tool.
func (o *OpsReads) offered() map[string]bool {
	return map[string]bool{
		opsHealth: o.Health != nil, opsLogs: o.Logs != nil, opsTrading: o.Trading != nil, opsChanges: o.Changes != nil,
		opsEngine: o.Engine != nil, opsRelease: o.Release != nil,
	}
}
