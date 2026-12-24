package indicators

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/admin/rulechecks"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/web"
)

// Refused is an error of package pine as the console answers it: each of its refusals has its status.
func Refused(err error) error {
	switch {
	case errors.Is(err, pine.ErrNotFound):
		return &refuse.Error{Kind: refuse.NotFound, Said: err.Error(), Cause: err}
	case errors.Is(err, pine.ErrInvalid):
		return &refuse.Error{Kind: refuse.Invalid, Said: err.Error(), Cause: err}
	case errors.Is(err, pine.ErrConflict):
		return &refuse.Error{Kind: refuse.NotPossible, Said: err.Error(), Cause: err}
	}
	return err
}

// Shelf are the scripts as the pages read them: each with where it came from, its star, family, picture and How it works.
type Shelf struct {
	Scripts *pine.Scripts
	Origins *Origins
	Details *Details
}

// Show is a script as the pages read it, with its source when it has one here.
func (s Shelf) Show(script pine.Script) (*pyjson.Object, error) {
	shown := script.Object()
	if script.Source != "" {
		shown.Set("source", script.Source)
	}
	return s.Details.With(s.Origins.With(s.Scripts, shown))
}

// Script shows the script of that id.
func (s Shelf) Script(id string) (*pyjson.Object, error) {
	script, err := s.Scripts.Script(id)
	if err != nil {
		return nil, Refused(err)
	}
	return s.Show(script)
}

// Pages are the Indicators pages and a script's: the scripts, what is said of them beside their code, their rule checks
// and the layouts of the charts.
type Pages struct {
	Shelf
	Rules  *pine.Rules
	Checks *rulechecks.Checks // nil: no rule check
	// LuxAlgo reads LuxAlgo's answers; nil while its tools are switched off.
	LuxAlgo LuxAlgo
}

type byID struct {
	ID string `path:"script_id"`
}

type byVersion struct {
	ID     string `path:"script_id"`
	Number int64  `path:"number"`
}

// Routes are the pages' routes.
func (p *Pages) Routes(doors operator.Doors) {
	in := doors.SignedIn
	in.Get("/api/ta/scripts", p.list)
	in.Post("/api/ta/scripts", p.create, http.StatusCreated)
	in.Post("/api/ta/scripts/favourites", p.favourites)
	in.Get("/api/ta/scripts/{script_id}", p.get)
	in.Put("/api/ta/scripts/{script_id}", p.update)
	in.Delete("/api/ta/scripts/{script_id}", p.delete, http.StatusNoContent)
	in.Post("/api/ta/scripts/{script_id}/duplicate", p.duplicate, http.StatusCreated)
	in.Put("/api/ta/scripts/{script_id}/family", p.family)
	in.Get("/api/ta/scripts/{script_id}/how-it-works", p.how)
	in.Put("/api/ta/scripts/{script_id}/how-it-works", p.saveHow)
	in.Get("/api/ta/scripts/{script_id}/how-it-works/history", p.howHistory)
	in.Get("/api/ta/scripts/{script_id}/picture", p.picture)
	in.Put("/api/ta/scripts/{script_id}/picture", p.setPicture)
	in.Delete("/api/ta/scripts/{script_id}/picture", p.dropPicture, http.StatusNoContent)
	in.Post("/api/ta/scripts/{script_id}/from-luxalgo", p.fromLuxAlgo)
	in.Get("/api/ta/scripts/{script_id}/versions/{number}", p.version)
	in.Get("/api/ta/rule-checks", p.ruleChecks)
	in.Get("/api/ta/scripts/{script_id}/versions/{number}/rule-check", p.ruleCheck)
	in.Post("/api/ta/scripts/{script_id}/versions/{number}/rule-check", p.testAsRule, http.StatusAccepted)
	in.Get("/api/ta/scripts/{script_id}/source.pine", p.download)
	in.Get("/api/ta/libraries/{name}", p.library)
	in.Get("/api/ta/workspaces/{key}", p.workspace)
	in.Put("/api/ta/workspaces/{key}", p.saveWorkspace, http.StatusNoContent)
}

// noContent is the answer of a route that says nothing.
var noContent = &web.Content{Status: http.StatusNoContent}

func (p *Pages) list(*http.Request, *struct{}) (any, error) {
	items := []any{}
	for _, script := range p.Scripts.All() {
		shown, err := p.Show(script)
		if err != nil {
			return nil, err
		}
		items = append(items, shown)
	}
	return pyjson.Obj("items", items), nil
}

// saved answers a version saved: what its source says of it as a rule is made in the background.
func (p *Pages) saved(script pine.Script) (any, error) {
	if p.Checks != nil && script.Kind != pine.Library {
		p.Checks.NoticedVersion(script.ID, script.Version)
	}
	return p.Show(script)
}

type newScript struct {
	Body struct {
		Name        string `json:"name" max_length:"160"`
		Source      string `json:"source"`
		Description string `json:"description" default:"" max_length:"1000"`
	} `body:"json"`
}

func (p *Pages) create(_ *http.Request, in *newScript) (any, error) {
	script, err := p.Scripts.Create(pine.Draft{Name: in.Body.Name, Source: in.Body.Source, Description: in.Body.Description})
	if err != nil {
		return nil, Refused(err)
	}
	return p.saved(script)
}

func (p *Pages) get(_ *http.Request, in *byID) (any, error) { return p.Script(in.ID) }

type change struct {
	byID
	Body struct {
		BaseVersion int64   `json:"base_version" ge:"1"`
		Source      *string `json:"source"`
		Name        *string `json:"name" max_length:"160"`
		Description *string `json:"description" max_length:"1000"`
	} `body:"json"`
}

func (p *Pages) update(_ *http.Request, in *change) (any, error) {
	script, err := p.Scripts.Save(in.ID, int(in.Body.BaseVersion),
		pine.Change{Source: in.Body.Source, Name: in.Body.Name, Description: in.Body.Description})
	if err != nil {
		return nil, Refused(err)
	}
	return p.saved(script)
}

func (p *Pages) delete(_ *http.Request, in *byID) (any, error) {
	err := p.Scripts.Delete(in.ID, func(script pine.Script) ([]string, error) {
		names, err := p.Rules.UsersOf(script.ID)
		using := make([]string, len(names))
		for i, name := range names {
			using[i] = "the signal rule " + pytext.Repr(name)
		}
		return using, err
	})
	if err != nil {
		return nil, Refused(err)
	}
	return noContent, nil
}

type copied struct {
	byID
	Body struct {
		Name string `json:"name" max_length:"160"`
	} `body:"json"`
}

func (p *Pages) duplicate(_ *http.Request, in *copied) (any, error) {
	script, err := p.Scripts.Duplicate(in.ID, in.Body.Name)
	if err != nil {
		return nil, Refused(err)
	}
	// Its family, How it works and pictures go with it; its star does not.
	if err := p.Details.Carry(in.ID, script.ID, Operator); err != nil {
		return nil, Refused(err)
	}
	return p.saved(script)
}

type starred struct {
	Body struct {
		IDs       []string `json:"ids" min_length:"1" max_length:"500"`
		Favourite bool     `json:"favourite"`
	} `body:"json"`
}

func (p *Pages) favourites(_ *http.Request, in *starred) (any, error) {
	return p.Details.SetFavourites(in.Body.IDs, in.Body.Favourite)
}

type named struct {
	byID
	Body struct {
		Family *string `json:"family" max_length:"200"`
	} `body:"json"`
}

func (p *Pages) family(_ *http.Request, in *named) (any, error) {
	var family any
	if in.Body.Family != nil {
		family = *in.Body.Family
	}
	if _, err := p.Details.SetFamily(in.ID, family, Operator); err != nil {
		return nil, err
	}
	return p.Script(in.ID)
}

func (p *Pages) how(_ *http.Request, in *byID) (any, error) {
	found, err := p.Details.How(in.ID)
	if err != nil || found != nil {
		return found, err
	}
	of, err := p.Details.Of(in.ID)
	if err != nil {
		return nil, err
	}
	how := of.In("how")
	var revision any = 0
	if how != nil {
		revision = how.Get("revision")
	}
	return pyjson.Obj("text", "", "revision", revision, "by", how.Get("by"), "at", how.Get("at"), "from", nil), nil
}

type written struct {
	byID
	Body struct {
		Text     string `json:"text" max_length:"60000"`
		Revision int64  `json:"revision" ge:"0"`
	} `body:"json"`
}

func (p *Pages) saveHow(_ *http.Request, in *written) (any, error) {
	return p.Details.SaveHow(in.ID, in.Body.Text, in.Body.Revision, Operator)
}

func (p *Pages) howHistory(_ *http.Request, in *byID) (any, error) {
	items, err := p.Details.History(in.ID)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("items", items), nil
}

func (p *Pages) picture(r *http.Request, in *byID) (any, error) {
	path, kind, err := p.Details.Picture(in.ID)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, refuse.NotFoundf("It has no picture of its own")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// Asked by its version (its time, which the pages put in its address): kept by the browser, for it never changes.
	cache := "no-store"
	if r.URL.Query().Get("v") != "" {
		cache = "private, max-age=31536000, immutable"
	}
	return &web.Content{Type: kind, Body: content, Headers: map[string]string{
		"Content-Disposition": "inline", "X-Content-Type-Options": "nosniff", "Cache-Control": cache,
	}}, nil
}

type uploaded struct {
	byID
	File *multipart.FileHeader `form:"file"`
}

func (p *Pages) setPicture(r *http.Request, in *uploaded) (any, error) {
	tooLarge := web.Refuse(http.StatusRequestEntityTooLarge, "A picture is "+strconv.Itoa(MaxPicture/(1024*1024))+" MB at most")
	if r.ContentLength > MaxPicture+64*1024 {
		return nil, tooLarge
	}
	file, err := in.File.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, MaxPicture+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxPicture {
		return nil, tooLarge
	}
	if _, err := p.Details.SetPicture(in.ID, data, Operator); err != nil {
		return nil, err
	}
	return p.Script(in.ID)
}

func (p *Pages) dropPicture(_ *http.Request, in *byID) (any, error) {
	if _, err := p.Details.DropPicture(in.ID); err != nil {
		return nil, err
	}
	return noContent, nil
}

type taken struct {
	byID
	Body struct {
		Replace bool `json:"replace" default:"false"`
	} `body:"json"`
}

func (p *Pages) fromLuxAlgo(r *http.Request, in *taken) (any, error) {
	if p.LuxAlgo == nil {
		return nil, refuse.NotPossiblef("LuxAlgo's tools are switched off (admin.luxalgo_enabled)")
	}
	origin := p.Origins.Get(in.ID)
	slug := origin.Get("slug")
	if !pyjson.Truthy(origin) || origin.Get("provider") != luxAlgo || !pyjson.Truthy(slug) {
		return nil, refuse.NotPossiblef("It was not taken from LuxAlgo's Library")
	}
	filled, err := p.Details.FromLuxAlgo(r.Context(), p.LuxAlgo, in.ID, origin.Text("slug"), Operator, in.Body.Replace)
	if err != nil {
		return nil, err
	}
	script, err := p.Script(in.ID)
	if err != nil {
		return nil, err
	}
	return pyjson.Obj("filled", filled, "script", script), nil
}

func (p *Pages) version(_ *http.Request, in *byVersion) (any, error) {
	version, source, err := p.Scripts.Version(in.ID, int(in.Number))
	if err != nil {
		return nil, Refused(err)
	}
	found := version.Object().Set("source", source)
	// What a rule pins: the go-live confirmation says when it is LuxAlgo's.
	origin := p.Origins.Of(in.ID, int(in.Number), func() (string, error) { return source, nil })
	if pyjson.Truthy(origin) {
		found.Set("origin", origin)
	}
	return found, nil
}

func (p *Pages) checks() (*rulechecks.Checks, error) {
	if p.Checks == nil {
		return nil, web.Refuse(http.StatusServiceUnavailable, "The rule check is not available")
	}
	return p.Checks, nil
}

func (p *Pages) ruleChecks(r *http.Request, _ *struct{}) (any, error) {
	checks, err := p.checks()
	if err != nil {
		return nil, err
	}
	found, err := checks.Summaries(r.Context())
	return found, Refused(err)
}

func (p *Pages) ruleCheck(r *http.Request, in *byVersion) (any, error) {
	checks, err := p.checks()
	if err != nil {
		return nil, err
	}
	if _, _, err := p.Scripts.Version(in.ID, int(in.Number)); err != nil {
		return nil, Refused(err)
	}
	report, err := checks.OfVersion(r.Context(), in.ID, int(in.Number))
	if err != nil {
		return nil, Refused(err)
	}
	var said any
	if report != nil {
		said = report
	}
	return pyjson.Obj("report", said, "state", checks.State()), nil
}

// RuleTest is what a run test of a rule check is asked with: its bars and asset, as a rule's (the defaults: Capital.com's
// US100, minutes).
type RuleTest struct {
	Asset       *string        `json:"asset" pattern:"^(?:capital|dukascopy|saxo)/[A-Za-z0-9_.-]{1,40}$"`
	Side        *string        `json:"side" pattern:"^(?:bid|ask)$"`
	Bars        *string        `json:"bars" pattern:"^(?:[1-9][0-9]{0,4}[Ss]?|[Rr][1-9][0-9]{0,5})$"`
	Inputs      *pyjson.Object `json:"inputs" optional:""`
	HistoryDays *int64         `json:"history_days" ge:"0" le:"30"`
}

// Settings are the settings of the run test asked.
func (t RuleTest) Settings() *pyjson.Object {
	text := func(given *string) string {
		if given == nil {
			return ""
		}
		return *given
	}
	bars := text(t.Bars)
	if bars == "" {
		bars = "1"
	}
	return rulechecks.SettingsOf(bars, text(t.Asset), text(t.Side), t.Inputs, t.HistoryDays, "")
}

type askedAsRule struct {
	byVersion
	Body RuleTest `body:"json"`
}

// testAsRule asks for a run test of a version. A library, which has nothing to run, is refused: Python reads the kind of
// the version, which has none, and asks for its test.
func (p *Pages) testAsRule(_ *http.Request, in *askedAsRule) (any, error) {
	checks, err := p.checks()
	if err != nil {
		return nil, err
	}
	if _, _, err := p.Scripts.Version(in.ID, int(in.Number)); err != nil {
		return nil, Refused(err)
	}
	if script, err := p.Scripts.Script(in.ID); err != nil {
		return nil, Refused(err)
	} else if script.Kind == pine.Library {
		return nil, web.Refuse(http.StatusUnprocessableEntity, "A library is tested through the scripts that import it")
	}
	about := pyjson.Obj("script", pyjson.Obj("id", in.ID, "version", in.Number))
	return checks.Ask(about, in.Body.Settings(), "")
}

func (p *Pages) download(_ *http.Request, in *byID) (any, error) {
	script, err := p.Scripts.Script(in.ID)
	if err != nil {
		return nil, Refused(err)
	}
	name := strings.Trim(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, script.Name), "-")
	if name == "" {
		name = in.ID
	}
	// A header is Latin-1: a name with a letter outside it is said in UTF-8 beside the script's id, where Python's answer
	// fails.
	header, ok := latin1(`attachment; filename="` + name + `.pine"`)
	if !ok {
		header = `attachment; filename="` + in.ID + `.pine"; filename*=UTF-8''` + pytext.Quote(name) + `.pine`
	}
	return &web.Content{Type: "text/plain; charset=utf-8", Body: []byte(script.Source),
		Headers: map[string]string{"Content-Disposition": header}}, nil
}

func latin1(text string) (string, bool) {
	written := make([]byte, 0, len(text))
	for _, r := range text {
		if r > 0xff {
			return "", false
		}
		written = append(written, byte(r))
	}
	return string(written), true
}

type byName struct {
	Name string `path:"name"`
}

func (p *Pages) library(_ *http.Request, in *byName) (any, error) {
	script, err := p.Scripts.Library(in.Name)
	if err != nil {
		return nil, Refused(err)
	}
	return script.Object().Set("source", script.Source), nil
}

type byKey struct {
	Key string `path:"key"`
}

func (p *Pages) workspace(_ *http.Request, in *byKey) (any, error) {
	layout, kept, err := p.Scripts.Workspace(in.Key)
	if err != nil {
		return nil, Refused(err)
	}
	var value any
	if kept {
		value = layout
	}
	return pyjson.Obj("value", value), nil
}

type layout struct {
	byKey
	Body struct {
		Value string `json:"value"`
	} `body:"json"`
}

func (p *Pages) saveWorkspace(_ *http.Request, in *layout) (any, error) {
	if err := p.Scripts.SaveWorkspace(in.Key, in.Body.Value); err != nil {
		return nil, Refused(err)
	}
	return noContent, nil
}
