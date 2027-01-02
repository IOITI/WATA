// Package docs gives WATA's guide (docs/guide) to who reads it in the console: its pages, the AI agent and Claude. The text is
// the release's own, held by the program: nothing here changes it.
//
// A page is Markdown that GitHub shows as it is. Its links and its pictures are given here as the console's: a link to
// ../trading/exits.md#x is one to /docs/trading/exits#x.
package docs

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/IOITI/wata/docs/guide"
	"github.com/IOITI/wata/internal/admin/refuse"
)

// contents is the file that lists the pages, in their order.
const contents = "README.md"

// Guide is all of it.
type Guide struct {
	Title, Summary string
	Sections       []*Section
	// Wrong is what does not hold in its files: a link that leads nowhere, a page that the contents leave out. The tests
	// want none, so that a release has none.
	Wrong []string

	pages    []*Page // in the order of the contents
	pictures map[string]*Picture
	index    func() *index
}

// Section is some of its pages, all in one folder.
type Section struct {
	ID, Title string
	Pages     []*Page
}

// Page is one of its pages.
type Page struct {
	Section, Name  string // its folder and its file: "trading", "exits"
	Title, Summary string
	Explains       []string // the console's pages it is about: "/exits"
	Text           string   // what stands under the title and the summary
	Parts          []*Part  // the same, cut at each heading; the first is what stands before any
}

// Part is a heading and what stands under it, up to the next one.
type Part struct {
	Level         int    // 2 or 3, and 1 for what stands before any heading
	Title, Anchor string // the page's own title, and no anchor, for that one
	Text          string
}

// ID names a page: "trading/exits".
func (p *Page) ID() string { return p.Section + "/" + p.Name }

// Lists says whether it is a list, which names what other pages explain: the reference's, each line a setting of WATA or a
// tool of Claude's, and the frequent questions, each a few words and the page that says more.
func (p *Page) Lists() bool {
	switch p.Section {
	case "reference":
		return strings.HasPrefix(p.Name, "settings-") || p.Name == "claude-tools"
	case "start":
		return p.Name == "faq"
	}
	return false
}

// Address is a page's in the console, or one of its parts'.
func (p *Page) Address(anchor string) string {
	address := "/docs/" + p.ID()
	if anchor != "" {
		address += "#" + anchor
	}
	return address
}

// read is the release's guide, read once.
var read = sync.OnceValue(func() *Guide { return of(guide.Files) })

// Read gives the guide.
func Read() *Guide { return read() }

// Pages are all of them, in their order.
func (g *Guide) Pages() []*Page { return g.pages }

// Page is one of them, by its folder and its name.
func (g *Guide) Page(section, name string) (*Page, error) {
	at := slices.IndexFunc(g.pages, func(p *Page) bool { return p.Section == section && p.Name == name })
	if at < 0 {
		return nil, refuse.NotFoundf("The documentation has no page %s/%s", section, name)
	}
	return g.pages[at], nil
}

// Around are the pages before and after one, nil where there is none.
func (g *Guide) Around(page *Page) (before, after *Page) {
	at := slices.Index(g.pages, page)
	if at > 0 {
		before = g.pages[at-1]
	}
	if at >= 0 && at+1 < len(g.pages) {
		after = g.pages[at+1]
	}
	return before, after
}

// Under is a part and those under it: a heading, its text, then the smaller headings up to the next of its size.
func (p *Page) Under(anchor string) []*Part {
	from := slices.IndexFunc(p.Parts, func(part *Part) bool { return part.Anchor == anchor })
	if from < 0 {
		return nil
	}
	to := from + 1
	for to < len(p.Parts) && p.Parts[to].Level > p.Parts[from].Level {
		to++
	}
	return p.Parts[from:to]
}

// listed is a line of the contents: a page, and what it is about.
var listed = regexp.MustCompile(`^- \[([^\]]+)\]\(([a-z0-9-]+)/([a-z0-9-]+)\.md\): (.+)$`)

// of reads a guide from its files. What is wrong in them is said in Wrong, and never stops the console.
func of(files fs.FS) *Guide {
	g := &Guide{pictures: map[string]*Picture{}}
	g.index = sync.OnceValue(func() *index { return indexed(g.pages) })
	written, err := fs.ReadFile(files, contents)
	if err != nil {
		g.wrong("%s: %v", contents, err)
		return g
	}
	head := headOf(string(written))
	g.Title, g.Summary = head.title, head.summary
	for _, line := range strings.Split(head.text, "\n") {
		if title, is := strings.CutPrefix(line, "## "); is {
			g.Sections = append(g.Sections, &Section{Title: title})
			continue
		}
		found := listed.FindStringSubmatch(line)
		if found == nil {
			if strings.HasPrefix(line, "- ") {
				g.wrong("%s: a line of another shape: %s", contents, line)
			}
			continue
		}
		if len(g.Sections) == 0 {
			g.wrong("%s: %s stands before any section", contents, found[1])
			continue
		}
		g.take(files, g.Sections[len(g.Sections)-1], found[1], found[2], found[3], found[4])
	}
	g.takePictures(files)
	for _, page := range g.pages {
		g.settle(page)
	}
	g.leftOut(files)
	return g
}

func (g *Guide) wrong(said string, values ...any) {
	g.Wrong = append(g.Wrong, fmt.Sprintf(said, values...))
}

// take reads a page that the contents list.
func (g *Guide) take(files fs.FS, section *Section, title, folder, name, summary string) {
	file := folder + "/" + name + ".md"
	written, err := fs.ReadFile(files, file)
	if err != nil {
		g.wrong("%s lists %s, which is not there", contents, file)
		return
	}
	switch {
	case section.ID == "":
		section.ID = folder
	case section.ID != folder:
		g.wrong("%s: %s stands among the pages of %s", contents, file, section.ID)
	}
	if slices.ContainsFunc(g.pages, func(p *Page) bool { return p.Section == folder && p.Name == name }) {
		g.wrong("%s lists %s twice", contents, file)
		return
	}
	head := headOf(string(written))
	if head.title != title || head.summary != summary {
		g.wrong("%s says of %s %q: %q, and the page %q: %q", contents, file, title, summary, head.title, head.summary)
	}
	page := &Page{Section: folder, Name: name, Title: head.title, Summary: head.summary, Explains: head.explains, Text: head.text}
	page.Parts = partsOf(page.Title, page.Text)
	section.Pages, g.pages = append(section.Pages, page), append(g.pages, page)
}

// settle makes the links and the pictures of a page the console's, once every page is known.
func (g *Guide) settle(page *Page) {
	page.Text = linked(page.Text, func(one linkTo) string { return g.led(page, one) })
	page.Parts = partsOf(page.Title, page.Text)
}

// leftOut says which pages the contents do not list.
func (g *Guide) leftOut(files fs.FS) {
	there, err := fs.Glob(files, "*/*.md")
	if err != nil {
		g.wrong("%v", err)
	}
	for _, file := range there {
		folder, name := path.Split(strings.TrimSuffix(file, ".md"))
		if _, err := g.Page(strings.TrimSuffix(folder, "/"), name); err != nil {
			g.wrong("%s does not list %s", contents, file)
		}
	}
}
