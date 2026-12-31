package docs

import (
	"net/http"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

// Pages give the guide to the console's own pages.
type Pages struct{ Guide *Guide }

// Routes are its addresses.
func (p Pages) Routes(doors operator.Doors) {
	doors.SignedIn.Get("/api/docs", p.contents)
	doors.SignedIn.Get("/api/docs/search", p.search)
	doors.SignedIn.Get("/api/docs/pages/{section}/{page}", p.page)
	doors.SignedIn.Get("/api/docs/pictures/{name}", p.picture)
}

func (p Pages) contents(*http.Request, *struct{}) (any, error) {
	sections := []any{}
	for _, section := range p.Guide.Sections {
		pages := []any{}
		for _, page := range section.Pages {
			pages = append(pages, named(page).Set("explains", explained(page)))
		}
		sections = append(sections, pyjson.Obj("id", section.ID, "title", section.Title, "pages", pages))
	}
	return pyjson.Obj("title", p.Guide.Title, "summary", p.Guide.Summary, "sections", sections), nil
}

func (p Pages) search(_ *http.Request, in *struct {
	Query string `query:"q" max_length:"200"`
	Limit int64  `query:"limit" default:"12" ge:"1" le:"50"`
},
) (any, error) {
	found := []any{}
	for _, one := range p.Guide.Search(in.Query, int(in.Limit)) {
		found = append(found, named(one.Page).
			Set("heading", pyjson.TextOrNull(headingOf(one.Part))).
			Set("anchor", pyjson.TextOrNull(one.Part.Anchor)).
			Set("excerpt", one.Excerpt))
	}
	return pyjson.Obj("query", in.Query, "found", found), nil
}

func (p Pages) page(_ *http.Request, in *struct {
	Section string `path:"section"`
	Page    string `path:"page"`
},
) (any, error) {
	page, err := p.Guide.Page(in.Section, in.Page)
	if err != nil {
		return nil, err
	}
	pictures := &pyjson.Object{}
	for _, one := range p.Guide.Pictures(page) {
		shown := pyjson.Obj("width", one.Width, "height", one.Height, "dark", nil)
		if one.Dark != nil {
			shown.Set("dark", one.Dark.Address)
		}
		pictures.Set(one.Address, shown)
	}
	before, after := p.Guide.Around(page)
	return named(page).Set("explains", explained(page)).Set("text", page.Text).Set("pictures", pictures).
		Set("previous", namedOrNull(before)).Set("next", namedOrNull(after)), nil
}

func (p Pages) picture(r *http.Request, in *struct {
	Name string `path:"name"`
},
) (any, error) {
	shown := p.Guide.Picture(in.Name)
	if shown == nil {
		return nil, refuse.NotFoundf("The documentation has no such picture")
	}
	// Asked by its version, which its address in a page holds: kept by the browser, for it never changes.
	cache := "no-store"
	if r.URL.Query().Get("v") != "" {
		cache = "private, max-age=31536000, immutable"
	}
	return &web.Content{Type: shown.Type, Body: shown.Content, Headers: map[string]string{
		"Content-Disposition": "inline", "X-Content-Type-Options": "nosniff", "Cache-Control": cache,
	}}, nil
}

// named is a page as the others say it.
func named(page *Page) *pyjson.Object {
	return pyjson.Obj("section", page.Section, "page", page.Name, "title", page.Title, "summary", page.Summary)
}

func namedOrNull(page *Page) any {
	if page == nil {
		return nil
	}
	return named(page)
}

func explained(page *Page) []string {
	if page.Explains == nil {
		return []string{}
	}
	return page.Explains
}

// headingOf is a part's, none for what stands before any heading.
func headingOf(part *Part) string {
	if part.Anchor == "" {
		return ""
	}
	return part.Title
}
