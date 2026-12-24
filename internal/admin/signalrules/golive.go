package signalrules

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/admin/proposed"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/rulehistory"
	"github.com/IOITI/wata/internal/capital"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rules"
	"github.com/IOITI/wata/internal/web"
)

type ruleMode struct {
	Revision string `json:"revision" max_length:"64"`
	Mode     string `json:"mode" oneof:"off shadow live"`
	// Force has the rule go live though it is not ready: recorded with what was missing.
	Force bool `json:"force" default:"false"`
	// Proposal is the AI agent's that this switch applies, from its card.
	Proposal *string `json:"proposal" max_length:"40"`
	// LicenceChecked says the operator checked the licence of a script taken from LuxAlgo: force does not stand for it.
	LicenceChecked bool `json:"licence_checked" default:"false"`
}

type modeAsked struct {
	byRule
	Body ruleMode `body:"json"`
}

// canGoLive holds what only the configuration says: the index is traded, the feed records the asset's bars, and the index
// takes the engine's signals as the web server runs (or TradingView's alerts would trade it beside the rule).
func (p *Pages) canGoLive(r *http.Request, rule *pine.Rule) error {
	if err := p.Desk.MayAct(r); err != nil {
		return err
	}
	if !slices.Contains(p.Indices(), rule.Indice) {
		return refuse.NotPossiblef("%s is not one of the allowed indices of the trading rules", rule.Indice)
	}
	feed, err := capital.ReadSettings(p.Config)
	if err != nil {
		return refuse.NotPossiblef("The Capital.com feed's settings are not valid: %s", err)
	}
	if !feed.Enabled {
		return refuse.NotPossiblef("The Capital.com feed is off: a live rule would have no bars")
	}
	if !slices.Contains(feed.Epics(), rule.Asset.Key) {
		return refuse.NotPossiblef("The Capital.com feed does not record %s: a live rule would have no bars", rule.Asset.Key)
	}
	webhook, err := p.Webhook(r.Context())
	if refuse.Is(err, refuse.Unavailable) {
		return refuse.NotPossiblef("The web server does not say which signals %s takes: %s", rule.Indice, err)
	} else if err != nil {
		return err
	}
	if webhook == nil || rules.SourcesFrom(webhook.Get("sources")).Of(rule.Indice) != rules.Engine {
		return refuse.NotPossiblef("%s takes TradingView's signals: set it to the engine in trade.config.signal_sources "+
			"(Configuration page) and restart the web server and the TA engine first, or TradingView's alerts "+
			"and this rule would trade it together", rule.Indice)
	}
	return nil
}

// edgeOf is a rule's Edge Watch as readiness reads it.
func (p *Pages) edgeOf(ctx context.Context, rule string) Edge {
	if p.Edge == nil {
		return Edge{Off: true}
	}
	edge, err := p.Edge(ctx, rule)
	if err != nil {
		p.Log.Warn("Edge Watch could not judge rule " + rule + ": " + err.Error())
		return Edge{Off: true}
	}
	return edge
}

// unmet is what keeps a rule from being ready to go live, read where the Signal rules page reads it.
func (p *Pages) unmet(ctx context.Context, rule *pine.Rule) ([]string, error) {
	states, err := p.Records.RuleStates(ctx)
	if err != nil {
		return nil, err
	}
	edge := p.edgeOf(ctx, rule.ID)
	var check *pyjson.Object
	if p.Checks != nil {
		if check, err = p.Checks.ForReadiness(ctx, rule); err != nil {
			return nil, indicators.Refused(err)
		}
	}
	return Unmet(rule.Kept, states.In(rule.ID), edge, p.now(), p.Zone, check)
}

// Unmet is the same for another of the console's parts: the AI agent's dossiers.
func (p *Pages) Unmet(ctx context.Context, rule *pine.Rule) ([]string, error) {
	return p.unmet(ctx, rule)
}

// licenceToCheck is the licence the operator says they checked before a rule goes live, "" when its script asks for none.
func (p *Pages) licenceToCheck(rule *pine.Rule) string {
	if p.Origins == nil {
		return ""
	}
	pin := rule.Script
	origin := p.Origins.Of(pin.ID, pin.Version, func() (string, error) { return p.Scripts.Source(pin.ID, pin.Version) })
	if licence, needed := indicators.NeedsLicenceCheck(origin); needed {
		return licence
	}
	return ""
}

// setMode switches a rule off, to shadow or live. Going live is an operator action; leaving live is always allowed (it
// stops signals), and recorded as one.
func (p *Pages) setMode(r *http.Request, in *modeAsked) (any, error) {
	ctx, body := r.Context(), in.Body
	current, err := p.rule(in.ID)
	if err != nil {
		return nil, err
	}
	kind := proposed.RuleOut
	if body.Mode == "live" {
		kind = proposed.RuleLive
	}
	found, err := p.Proposed.Pending(body.Proposal, kind)
	if err != nil {
		return nil, err
	}
	if found != nil && found.Parts.In("rule").Get("id") != in.ID {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "The proposal switches another rule")
	}
	var unmet []string
	licence := ""
	if body.Mode == "live" && current.Mode != pine.Live {
		if err := p.canGoLive(r, &current); err != nil {
			return nil, err
		}
		if licence = p.licenceToCheck(&current); licence != "" && !body.LicenceChecked {
			return nil, refuse.NotPossiblef("Its script comes from LuxAlgo's Library under %s: say you checked the terms of that "+
				"licence to take it live", licence)
		}
		if unmet, err = p.unmet(ctx, &current); err != nil {
			return nil, err
		}
		if len(unmet) > 0 && !body.Force {
			return nil, refuse.NotPossiblef("Not ready to go live: %s. Go live anyway to switch it all the same: that is recorded",
				strings.Join(unmet, "; "))
		}
	}
	saved, err := p.Rules.SetMode(in.ID, pine.Mode(body.Mode), body.Revision)
	if err != nil {
		return nil, indicators.Refused(err)
	}
	rule, before := saved.Rule, saved.Before
	answer := p.answer(rule.Kept, saved.Revision)
	if rule.Mode != before.Mode && (rule.Mode == pine.Live || before.Mode == pine.Live) {
		action := rulehistory.LeftLive + string(rule.Mode) + ")"
		if rule.Mode == pine.Live {
			action = rulehistory.WentLive
			if len(unmet) > 0 {
				action += rulehistory.Without + strings.Join(unmet, "; ") + ")"
			}
			if licence != "" {
				action += rulehistory.Licence + licence + rulehistory.Checked
			}
		}
		detail := ruleLine(rule.Kept, answer.In("rule").Get("script_name"))
		if said := found.Said(); said != "" {
			detail += " " + said
		}
		p.Desk.Record(r, action, detail)
	}
	p.Proposed.Settled(found, p.Desk.Address(r), pyjson.Obj("rule_id", rule.ID, "mode", string(rule.Mode)))
	return answer, nil
}
