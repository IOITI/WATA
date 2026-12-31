package docs

import (
	"strings"

	"github.com/IOITI/wata/internal/admin/refuse"
)

// The guide for who reads it through a tool: Markdown too, with what makes a link to a part of it, and a picture as the words
// that say what it shows.

// Told is a page, or what stands under one of its headings.
func (g *Guide) Told(page *Page, anchor string) (string, error) {
	parts := page.Under(anchor)
	if parts == nil {
		var names []string
		for _, one := range page.Parts[1:] {
			names = append(names, one.Anchor)
		}
		return "", refuse.NotFoundf("%s has no part %q; it has %s", page.ID(), anchor, strings.Join(names, ", "))
	}
	told := []string{"# " + page.Title}
	if anchor == "" {
		about := "Its address in the console: " + page.Address("") + "."
		if len(page.Explains) > 0 {
			about += " It is about " + strings.Join(page.Explains, ", ") + "."
		}
		told = append(told, page.Summary, about)
	}
	for _, one := range parts {
		if one.Anchor != "" {
			told = append(told, strings.Repeat("#", one.Level)+" "+one.Title+" {#"+one.Anchor+"}")
		}
		if one.Text != "" {
			told = append(told, linked(one.Text, func(link linkTo) string {
				if link.picture {
					return "(A picture: " + link.words + ")"
				}
				return link.whole
			}))
		}
	}
	return strings.Join(told, "\n\n"), nil
}

// Listed is the contents: each page with what it is about.
func (g *Guide) Listed() string {
	told := []string{"# " + g.Title, "", g.Summary}
	for _, section := range g.Sections {
		told = append(told, "", "## "+section.Title, "")
		for _, page := range section.Pages {
			told = append(told, "- "+page.ID()+": "+page.Title+". "+page.Summary)
		}
	}
	return strings.Join(told, "\n")
}
