package luxalgo

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/rulechecks"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/web"
)

const (
	page = "/ta/luxalgo"
	off  = "LuxAlgo's tools are switched off (admin.luxalgo_enabled)"
)

// The Library's families, as LuxAlgo names them.
var families = []string{"trend", "momentum", "volatility", "volume-orderflow", "market-structure", "smc-ict", "wyckoff",
	"elliott-harmonics", "patterns", "levels", "statistics", "machine-learning", "time-seasonality", "sentiment-breadth",
	"risk-exits", "meta-composition", "validation"}

// SummariesOf is what the rule checks say, as Knowledge reads it.
func SummariesOf(checks *rulechecks.Checks) Summaries { return summaries{checks} }

type summaries struct{ checks *rulechecks.Checks }

func (s summaries) Slugs() []string                    { return s.checks.Store.LuxAlgoSlugs() }
func (s summaries) Summary(slug string) *pyjson.Object { return s.checks.LuxAlgoSummary(slug) }

// Pages are the routes of the LuxAlgo Library. LuxAlgo, SignIn and Checker are nil while its tools are switched off.
type Pages struct {
	LuxAlgo   *Client
	SignIn    *SignIn
	Checker   *Checker
	Knowledge Knowledge
	Scripts   *pine.Scripts
	Origins   *indicators.Origins
	Details   *indicators.Details
	Checks    *rulechecks.Checks
	Desk      *operator.Desk
	Log       *slog.Logger
}

// Routes puts them on a server.
func (p *Pages) Routes(doors operator.Doors) {
	in, editing := doors.SignedIn, doors.Editing
	in.Get("/api/luxalgo/status", p.status)
	in.Get("/api/luxalgo/families", p.families)
	in.Get("/api/luxalgo/indicators", p.indicators)
	in.Get("/api/luxalgo/search", p.search)
	in.Get("/api/luxalgo/known", p.known)
	in.Get("/api/luxalgo/indicators/{slug}", p.indicator)
	in.Get("/api/luxalgo/indicators/{slug}/source", p.source)
	in.Get("/api/luxalgo/concepts/{slug}", p.concept)
	in.Post("/api/luxalgo/indicators/{slug}/import", p.take, http.StatusCreated)
	in.Get("/api/luxalgo/indicators/{slug}/rule-check", p.ruleCheck)
	in.Post("/api/luxalgo/indicators/{slug}/rule-check", p.testAsRule, http.StatusAccepted)
	in.Get("/api/luxalgo/compat", p.compat)
	in.Post("/api/luxalgo/compat", p.askCompat)
	editing.Post("/api/luxalgo/sign-in", p.begin)
	editing.Post("/api/luxalgo/sign-in/pasted", p.pasted)
	editing.Delete("/api/luxalgo/sign-in", p.signOut)
	// LuxAlgo sends the browser back there from its own site: the state admits it.
	doors.Open.Get(CallbackPath, p.callback)
}

func (p *Pages) client() (*Client, error) {
	if p.LuxAlgo == nil {
		return nil, refuse.NotPossiblef(off)
	}
	return p.LuxAlgo, nil
}

// answered says a refusal of LuxAlgo's as the pages take it: a 404 when their address names nothing LuxAlgo has.
func answered(err error) error {
	var said *Refusal
	if errors.As(err, &said) {
		if said.Unknown {
			return refuse.NotFoundf("%s", said.Words)
		}
		return refuse.NotPossiblef("%s", said.Words)
	}
	return err
}

// Reader reads LuxAlgo's answers for the pages of the scripts.
type Reader struct{ *Client }

// Read is an answer as data.
func (r Reader) Read(ctx context.Context, tool string, arguments *pyjson.Object) (any, error) {
	value, err := r.Value(ctx, tool, arguments, false)
	return value, answered(err)
}

// read asks LuxAlgo, the arguments that have no value left out.
func (p *Pages) read(ctx context.Context, tool string, arguments *pyjson.Object) (any, error) {
	client, err := p.client()
	if err != nil {
		return nil, err
	}
	given := pyjson.Obj()
	for name, value := range arguments.All() {
		if value != nil {
			given.Set(name, value)
		}
	}
	return Reader{client}.Read(ctx, tool, given)
}

func checkedSlug(slug string) error {
	if !Slug(slug) {
		return refuse.Invalidf("A slug is lowercase letters, digits and dashes")
	}
	return nil
}

// familyOf is the family asked, nil for none.
func familyOf(family *string) (any, error) {
	if family == nil || *family == "" {
		return nil, nil
	}
	if !slices.Contains(families, *family) {
		return nil, refuse.Invalidf("A family is one of %s", strings.Join(families, ", "))
	}
	return *family, nil
}

func (p *Pages) status(r *http.Request, _ *struct{}) (any, error) {
	if p.LuxAlgo == nil {
		return pyjson.Obj("enabled", false, "signed_in", false, "account", nil, "expires_at", nil, "refused", nil), nil
	}
	said := pyjson.Obj("enabled", true, "account", nil, "expires_at", nil, "refused", nil)
	if p.SignIn == nil {
		return said.Set("signed_in", false), nil
	}
	signed, err := p.SignIn.Status(r.Context())
	if err != nil {
		return nil, err
	}
	for name, value := range signed.All() {
		said.Set(name, value)
	}
	return said, nil
}

func (p *Pages) families(r *http.Request, _ *struct{}) (any, error) {
	return p.read(r.Context(), "library_list_families", pyjson.Obj())
}

type listed struct {
	Family   *string `query:"family"`
	Text     *string `query:"text" max_length:"200"`
	Concept  *string `query:"concept" max_length:"120"`
	Sort     string  `query:"sort" default:"date" pattern:"^(name|date|family)$"`
	Page     int64   `query:"page" default:"0" ge:"0" le:"1000"`
	PageSize int64   `query:"page_size" default:"24" ge:"1" le:"50"`
}

// text is what was given, nil when nothing was.
func text(given *string) any {
	if given == nil || *given == "" {
		return nil
	}
	return *given
}

func (p *Pages) indicators(r *http.Request, in *listed) (any, error) {
	family, err := familyOf(in.Family)
	if err != nil {
		return nil, err
	}
	concept := text(in.Concept)
	if concept != nil {
		if err := checkedSlug(*in.Concept); err != nil {
			return nil, err
		}
	}
	direction := "desc"
	if in.Sort == "name" {
		direction = "asc"
	}
	return p.read(r.Context(), "library_list_indicators", pyjson.Obj("family", family, "text", text(in.Text),
		"concept", concept, "sort", in.Sort, "direction", direction, "page", in.Page, "page_size", in.PageSize))
}

type searched struct {
	Query  string  `query:"query" min_length:"1" max_length:"200"`
	Type   string  `query:"type" default:"all" pattern:"^(all|concepts|indicators)$"`
	Family *string `query:"family"`
	Limit  int64   `query:"limit" default:"20" ge:"1" le:"50"`
}

func (p *Pages) search(r *http.Request, in *searched) (any, error) {
	family, err := familyOf(in.Family)
	if err != nil {
		return nil, err
	}
	return p.read(r.Context(), "library_search", pyjson.Obj("query", in.Query, "type", in.Type, "family", family, "limit", in.Limit))
}

func (p *Pages) known(*http.Request, *struct{}) (any, error) {
	if _, err := p.client(); err != nil {
		return nil, err
	}
	known, err := p.Knowledge.Known(nil, false)
	if err != nil {
		return nil, err
	}
	items := []any{}
	for _, one := range known.All() {
		items = append(items, one)
	}
	return pyjson.Obj("items", items), nil
}

type bySlug struct {
	Slug string `path:"slug"`
}

func (p *Pages) indicator(r *http.Request, in *bySlug) (any, error) {
	if err := checkedSlug(in.Slug); err != nil {
		return nil, err
	}
	found, err := p.read(r.Context(), "library_get_indicator", pyjson.Obj("slug", in.Slug))
	if err != nil {
		return nil, err
	}
	known, err := p.Knowledge.Known([]string{in.Slug}, true)
	if err != nil {
		return nil, err
	}
	if object, is := found.(*pyjson.Object); is {
		return object.Clone().Set("known", known.Get(in.Slug)), nil
	}
	return found, nil
}

// noticed has a source read whole checked for running on WATA, once for each source.
func (p *Pages) noticed(slug string, found *pyjson.Object) error {
	source, _ := found.Get("source").(string)
	if p.Checker == nil || found.Get("complete") == false || source == "" {
		return nil
	}
	return p.Checker.Noticed(slug, source)
}

func (p *Pages) source(r *http.Request, in *bySlug) (any, error) {
	if err := checkedSlug(in.Slug); err != nil {
		return nil, err
	}
	found, err := p.read(r.Context(), "library_get_source_code", pyjson.Obj("slug", in.Slug))
	if err != nil {
		return nil, err
	}
	object, _ := found.(*pyjson.Object)
	source, _ := object.Get("source").(string)
	if source == "" {
		return found, nil
	}
	licence, owner := indicators.LicenceOf(source)
	object = object.Clone().Set("source", strings.ReplaceAll(source, "\r\n", "\n")).
		Set("licence", licence).Set("owner", pyjson.OrNull(owner))
	return object, p.noticed(in.Slug, object)
}

func (p *Pages) concept(r *http.Request, in *bySlug) (any, error) {
	if err := checkedSlug(in.Slug); err != nil {
		return nil, err
	}
	return p.read(r.Context(), "library_get_concept", pyjson.Obj("slug", in.Slug))
}

// wholeSource asks an indicator's whole source, and has it checked.
func (p *Pages) wholeSource(ctx context.Context, slug string) (*pyjson.Object, error) {
	client, err := p.client()
	if err != nil {
		return nil, err
	}
	if err := checkedSlug(slug); err != nil {
		return nil, err
	}
	found, err := client.Source(ctx, slug)
	if err != nil {
		return nil, answered(err)
	}
	return found, p.noticed(slug, found)
}

type taking struct {
	bySlug
	Body struct {
		Name *string `json:"name" max_length:"80"`
	} `body:"json"`
}

// take makes the indicator's whole source one of the operator's scripts, its header kept and its origin recorded.
func (p *Pages) take(r *http.Request, in *taking) (any, error) {
	found, err := p.wholeSource(r.Context(), in.Slug)
	if err != nil {
		return nil, err
	}
	name := pytext.Str(found.Get("name"))
	owner := ""
	if said := found.Text("owner"); said != "" {
		owner = ", © " + said
	}
	origin := p.Origins.LuxAlgoOrigin(found, "operator")
	description := pytext.Head("LuxAlgo's "+name+", from its Library ("+origin.Text("url")+"): "+found.Text("licence")+owner+".", 500)
	if in.Body.Name != nil {
		name = cmp.Or(*in.Body.Name, name)
	}
	script, err := p.Scripts.Create(pine.Draft{Name: name, Source: found.Text("source"), Description: description})
	if err != nil {
		return nil, indicators.Refused(err)
	}
	if err := p.Origins.Record(script.ID, origin); err != nil {
		return nil, err
	}
	if p.Checks != nil && string(script.Kind) != "library" {
		p.Checks.NoticedVersion(script.ID, script.Version)
	}
	return pyjson.Obj("id", script.ID, "name", script.Name, "version", script.Version, "kind", string(script.Kind),
		"origin", origin, "filled", p.withDetails(r.Context(), script.ID, in.Slug, indicators.Operator, p.Log)), nil
}

// withDetails gives a script taken from LuxAlgo its write-up as its How it works, its family and its picture. The script
// is kept whatever LuxAlgo answers then: its page asks again.
func (p *Pages) withDetails(ctx context.Context, id, slug, by string, log *slog.Logger) []any {
	if p.Details == nil || p.LuxAlgo == nil {
		return []any{}
	}
	filled, err := p.Details.FromLuxAlgo(ctx, Reader{p.LuxAlgo}, id, slug, by, false)
	if err != nil {
		log.Warn("LuxAlgo's write-up of " + slug + " was not kept with its script: " + err.Error())
		return []any{}
	}
	if filled == nil {
		return []any{}
	}
	return filled
}

func (p *Pages) ruleCheck(r *http.Request, in *bySlug) (any, error) {
	found, err := p.wholeSource(r.Context(), in.Slug)
	if err != nil {
		return nil, err
	}
	report, err := p.Checks.OfLuxAlgo(r.Context(), in.Slug, found.Text("source"))
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("report", report, "state", p.Checks.State()), nil
}

type testedAsRule struct {
	bySlug
	Body indicators.RuleTest `body:"json"`
}

// testAsRule asks for a run test of an indicator's whole source on recorded bars: it waits for the studies.
func (p *Pages) testAsRule(r *http.Request, in *testedAsRule) (any, error) {
	found, err := p.wholeSource(r.Context(), in.Slug)
	if err != nil {
		return nil, err
	}
	return p.Checks.Ask(pyjson.Obj("luxalgo", in.Slug), in.Body.Settings(), found.Text("source"))
}

// compat gives what WATA's check found of each indicator, the newest first, and the checks waiting.
func (p *Pages) compat(*http.Request, *struct{}) (any, error) {
	if _, err := p.client(); err != nil {
		return nil, err
	}
	all, err := p.Knowledge.Compat.All()
	if err != nil {
		return nil, err
	}
	var entries []*pyjson.Object
	for _, one := range all.All() {
		if entry, is := one.(*pyjson.Object); is {
			entries = append(entries, entry)
		}
	}
	slices.SortStableFunc(entries, func(a, b *pyjson.Object) int { return cmp.Compare(b.Text("checked_at"), a.Text("checked_at")) })
	items := []any{}
	for _, entry := range entries {
		if p.Knowledge.Checks != nil {
			var said any
			if summary := p.Knowledge.Checks.Summary(entry.Text("slug")); summary != nil {
				said = summary
			}
			entry = entry.Clone().Set("rule_check", said)
		}
		items = append(items, entry)
	}
	checks := pyjson.Obj("available", false)
	if p.Checker != nil {
		checks = p.Checker.State()
	}
	return pyjson.Obj("items", items, "checks", checks), nil
}

type compatAsked struct {
	Body struct {
		Slugs []string `json:"slugs" min_length:"1" max_length:"50"`
	} `body:"json"`
}

func (p *Pages) askCompat(_ *http.Request, in *compatAsked) (any, error) {
	if _, err := p.client(); err != nil {
		return nil, err
	}
	if p.Checker == nil || !p.Checker.Available() {
		return nil, refuse.NotPossiblef("The checks need the Pine studies, which this admin does not run")
	}
	for _, slug := range in.Body.Slugs {
		if err := checkedSlug(slug); err != nil {
			return nil, err
		}
	}
	return p.Checker.Ask(in.Body.Slugs)
}

func (p *Pages) signIn() (*SignIn, error) {
	if p.SignIn == nil {
		return nil, refuse.NotPossiblef(off)
	}
	return p.SignIn, nil
}

func (p *Pages) begin(r *http.Request, _ *struct{}) (any, error) {
	signIn, err := p.signIn()
	if err != nil {
		return nil, err
	}
	url, err := signIn.Begin(r.Context(), r.Header.Get("Origin"))
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("url", url), nil
}

type pastedAddress struct {
	Body struct {
		Address string `json:"address" max_length:"4096"`
	} `body:"json"`
}

// signedIn asks again for the sources found cut: they are given whole now.
func (p *Pages) signedIn() {
	if p.Checker == nil {
		return
	}
	if err := p.Checker.SignedIn(); err != nil {
		p.Log.Warn("The sources cut were not asked for again: " + err.Error())
	}
}

func (p *Pages) pasted(r *http.Request, in *pastedAddress) (any, error) {
	signIn, err := p.signIn()
	if err != nil {
		return nil, err
	}
	signed, err := signIn.HandOver(r.Context(), in.Body.Address, p.Desk.Address(r))
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "LuxAlgo account signed in", "from the address pasted")
	p.signedIn()
	return signed, nil
}

func (p *Pages) signOut(r *http.Request, _ *struct{}) (any, error) {
	signIn, err := p.signIn()
	if err != nil {
		return nil, err
	}
	signed, err := signIn.SignOut(r.Context())
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "LuxAlgo account signed out", "")
	return signed, nil
}

type returned struct {
	Code   *string `query:"code"`
	State  *string `query:"state"`
	Error  *string `query:"error"`
	Issuer *string `query:"iss"`
}

func (p *Pages) callback(r *http.Request, in *returned) (any, error) {
	back := func(query string) (any, error) { return web.Redirect(page + "?" + query), nil }
	why := func(said string, most int) (any, error) {
		return back("luxalgo=refused&why=" + pytext.Quote(pytext.Head(said, most)))
	}
	if p.SignIn == nil {
		return why("off", 100)
	}
	given := func(value *string) string {
		if value == nil {
			return ""
		}
		return *value
	}
	code, state, said := given(in.Code), given(in.State), given(in.Error)
	if said != "" || code == "" || state == "" {
		said = cmp.Or(said, "no code")
		// On one line: anyone can call this address, and a line break would write an entry of its own in the log.
		p.Log.Warn("LuxAlgo sent the browser back without a code (" + pytext.Head(strings.Join(pytext.Fields(said), " "), 100) + ")")
		return why(said, 100)
	}
	if _, err := p.SignIn.Finish(r.Context(), code, state, p.Desk.Address(r), in.Issuer); err != nil {
		if refuse.Is(err, refuse.Invalid) || refuse.Is(err, refuse.NotPossible) {
			return why(err.Error(), 200)
		}
		return nil, err
	}
	p.signedIn()
	p.Desk.Record(r, "LuxAlgo account signed in", "through the admin's callback")
	return back("luxalgo=signed-in")
}
