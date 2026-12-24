package luxalgo

import (
	"context"
	"errors"

	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the AI agent reads and does of LuxAlgo, and what a run's page asks of it.

// Reads are what the AI agent is handed: LuxAlgo's tools, an indicator's source and what WATA knows of them.
type Reads struct{ Pages *Pages }

// Tools are those WATA calls, as LuxAlgo lists them.
func (r Reads) Tools(ctx context.Context) (*pyjson.Object, error) { return r.Pages.LuxAlgo.Tools(ctx) }

// Call is LuxAlgo's answer to one of them, as text.
func (r Reads) Call(ctx context.Context, tool string, arguments *pyjson.Object) (string, error) {
	return r.Pages.LuxAlgo.Call(ctx, tool, arguments, false)
}

// Source is an indicator's whole source, checked for running on WATA.
func (r Reads) Source(ctx context.Context, slug string) (*pyjson.Object, error) {
	found, err := r.Pages.LuxAlgo.Source(ctx, slug)
	if err != nil {
		return nil, err
	}
	if r.Pages.Checker != nil {
		if err := r.Pages.Checker.Noticed(slug, found.Text("source")); err != nil {
			return nil, err
		}
	}
	return found, nil
}

// Keep records that a script came from this indicator, and gives it LuxAlgo's write-up.
func (r Reads) Keep(ctx context.Context, script string, found *pyjson.Object, by string) (*pyjson.Object, error) {
	origin := r.Pages.Knowledge.Origins.LuxAlgoOrigin(found, by)
	if err := r.Pages.Knowledge.Origins.Record(script, origin); err != nil {
		return nil, err
	}
	r.Pages.withDetails(ctx, script, found.Text("slug"), by, r.Pages.Log)
	return origin, nil
}

// Indicator is what LuxAlgo says of an indicator, nil when it has none by this slug.
func (r Reads) Indicator(ctx context.Context, slug string) (*pyjson.Object, error) {
	value, err := r.Pages.LuxAlgo.Value(ctx, "library_get_indicator", pyjson.Obj("slug", slug), false)
	var said *Refusal
	if errors.As(err, &said) && said.Unknown {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if found, is := value.(*pyjson.Object); is {
		return found, nil
	}
	return pyjson.Obj("slug", slug), nil
}

// Known is what WATA knows of these indicators, of every one it touched when none is named.
func (r Reads) Known(slugs []string) (*pyjson.Object, error) {
	return r.Pages.Knowledge.Known(slugs, true)
}

// Challenged has LuxAlgo check a run's figures against funded challenges, for the run's page.
func (p *Pages) Challenged(ctx context.Context, arguments *pyjson.Object) (any, error) {
	client, err := p.client()
	if err != nil {
		return nil, err
	}
	value, err := client.Value(ctx, "propfirms_validate_strategy", arguments, true)
	var said *Refusal
	if errors.As(err, &said) {
		return nil, refuse.NotPossiblef("%s", said.Words)
	}
	return value, err
}

var _ indicators.LuxAlgo = Reader{}
