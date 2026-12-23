// Package proposed is what the operator applies from one of the AI agent's cards: an action the agent proposed, done by
// the page's own route as the operator's click there would do it. The route asks that the proposal still waits, is of its
// kind and fresh, keeps its own checks, says the proposal in the audit trail and marks it applied once done.
package proposed

import (
	"log/slog"
	"regexp"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// The kinds of action a route applies.
const (
	Pause    = "pause_entries"
	Resume   = "resume_entries"
	Close    = "close_position"
	Restart  = "restart"
	RuleLive = "rule_live"
	RuleOut  = "rule_out_of_live"
)

// Action is one the agent proposed.
type Action struct {
	Conversation, ID string
	Title            string
	Parts            *pyjson.Object // what it acts on: a position_id, services, a rule_id
}

// Agent keeps the proposals.
type Agent interface {
	// PendingAction gives one that still waits, is of a kind and fresh; the refusal says why not.
	PendingAction(conversation, id, kind string) (*Action, error)
	// SettleAction marks it applied, by whom, with what the route answered.
	SettleAction(action *Action, by string, answer any) error
}

// Actions are the proposals as the routes ask for them.
type Actions struct {
	Agent Agent // nil while the AI agent is off
	Log   *slog.Logger
}

// named is <conversation>/<proposal>, as the card names it.
var named = regexp.MustCompile(`^(\p{Nd}{8}-\p{Nd}{6}-[0-9a-f]{6})/(p[0-9a-f]{8})\n?$`)

// Pending is the proposal an action applies, or nil when the action is the page's own.
func (a *Actions) Pending(name *string, kind string) (*Action, error) {
	if name == nil {
		return nil, nil
	}
	found := named.FindStringSubmatch(*name)
	if found == nil {
		return nil, refuse.Invalidf("A proposal is named <conversation>/<proposal>")
	}
	if a.Agent == nil {
		return nil, refuse.NotPossiblef("The AI agent is off: act from the page itself")
	}
	return a.Agent.PendingAction(found[1], found[2], kind)
}

// Settled marks a proposal applied. The action is done whatever becomes of this note.
func (a *Actions) Settled(applied *Action, by string, answer any) {
	if applied == nil {
		return
	}
	if err := a.Agent.SettleAction(applied, by, answer); err != nil {
		a.Log.Warn("The AI agent's proposal " + applied.ID + " was applied, but could not be marked so: " + err.Error())
	}
}

// Said is what the audit trail adds of a proposal applied, nothing without one.
func (a *Action) Said() string {
	if a == nil {
		return ""
	}
	return "Proposed by the AI agent: " + pytext.Repr(a.Title)
}
