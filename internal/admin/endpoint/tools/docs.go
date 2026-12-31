package tools

// WATA's documentation (docs/guide), as the console shows it: docs_search finds the parts that answer a question, docs_read
// gives a page or a part of one. It is the release's own, and nothing here changes it.

import (
	"context"
	"strings"

	"github.com/IOITI/wata/internal/admin/docs"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// mostFound is how many parts of the documentation one search gives, at most.
const mostFound = 20

func (r *Research) docsTools() []endpoint.Tool {
	return []endpoint.Tool{
		{Name: "docs_search", Run: r.docsSearch},
		{Name: "docs_read", Run: r.docsRead},
	}
}

func (r *Research) docsSearch(_ context.Context, a *pyjson.Object) (any, error) {
	limit := whole(a, "limit")
	if limit < 1 || limit > mostFound {
		return nil, refuse.NotPossiblef("A search gives 1 to %d parts", mostFound)
	}
	found := []any{}
	for _, one := range r.Guide.Search(a.Text("query"), int(limit)) {
		found = append(found, pyjson.Obj("page", one.Page.ID(), "title", one.Page.Title, "section", one.Part.Anchor,
			"heading", headingOf(one.Part), "excerpt", one.Excerpt, "address", one.Address()))
	}
	if len(found) == 0 {
		return pyjson.Obj("found", found, "contents", r.Guide.Listed()), nil
	}
	return pyjson.Obj("found", found), nil
}

func headingOf(part *docs.Part) any {
	if part.Anchor == "" {
		return nil
	}
	return part.Title
}

func (r *Research) docsRead(_ context.Context, a *pyjson.Object) (any, error) {
	name := strings.Trim(a.Text("page"), "/ ")
	if name == "" {
		return r.Guide.Listed(), nil
	}
	section, page, _ := strings.Cut(strings.TrimPrefix(name, "docs/"), "/")
	found, err := r.Guide.Page(section, page)
	if err != nil {
		return nil, err
	}
	return r.Guide.Told(found, strings.TrimPrefix(a.Text("section"), "#"))
}
