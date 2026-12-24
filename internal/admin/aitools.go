package admin

import (
	"context"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// Where the AI agent's tools and what it proposes are put in. Until they are, a request fails at its start and says so,
// and nothing is proposed.

const noToolsYet = "The AI agent's tools are not in this console yet"

type noTools struct{}

func (noTools) Definitions() []*pyjson.Object { return nil }
func (noTools) IsRead(string) bool            { return false }
func (noTools) HasLuxAlgo() bool              { return false }

func (noTools) Session(context.Context, string, bool, bool) (loop.Session, error) {
	return nil, refuse.NotPossiblef(noToolsYet)
}

type noProposals struct{}

func (noProposals) PendingAction(string, string, string) (*proposed.Action, error) {
	return nil, refuse.NotPossiblef(noToolsYet)
}

func (noProposals) SettleAction(*proposed.Action, string, any) error {
	return refuse.NotPossiblef(noToolsYet)
}

func (noProposals) Apply(string, string, string) (*pyjson.Object, error) {
	return nil, refuse.NotPossiblef(noToolsYet)
}

func (noProposals) Dismiss(string, string, string) (*pyjson.Object, error) {
	return nil, refuse.NotPossiblef(noToolsYet)
}

func (noProposals) IntoEditor(string, string, string) (*pyjson.Object, error) {
	return nil, refuse.NotPossiblef(noToolsYet)
}

func (noProposals) PendingSettings(string, string) (*pyjson.Object, error) {
	return nil, refuse.NotPossiblef(noToolsYet)
}

func (noProposals) SettingsSaved(string, string, string, *pyjson.Object) (*pyjson.Object, error) {
	return nil, refuse.NotPossiblef(noToolsYet)
}

func (c *console) agentTools() conversationsTools { return noTools{} }

func (c *console) agentProposals() conversationsProposals { return noProposals{} }

// The settings of a change that a backtest can test, and the configuration with a proposal's settings in it: the
// proposals'.
func testableSettings([]*pyjson.Object) *pyjson.Object { return pyjson.Obj() }

func settingsConfig(*pyjson.Object, *pyjson.Object) (*pyjson.Object, error) {
	return nil, refuse.NotPossiblef(noToolsYet)
}
