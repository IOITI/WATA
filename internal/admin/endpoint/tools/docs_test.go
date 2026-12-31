package tools

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/admin/docs"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

// mostOfAPage leaves room in an answer for what comes with a page, and for what is added to it before anyone sees that it
// is too long.
const mostOfAPage = endpoint.ContextChars * 7 / 8

// A page is read whole in one call, by Claude as by the AI agent.
func TestAPageOfTheDocumentationIsReadInOneCall(t *testing.T) {
	r := &Research{Guide: docs.Read()}
	read := func(page string) string {
		said, err := r.docsRead(t.Context(), pyjson.Obj("page", page, "section", ""))
		if err != nil {
			t.Fatal(page, err)
		}
		text, _ := said.(string)
		if long := utf8.RuneCountInString(text); long > mostOfAPage {
			t.Errorf("%q is %d characters long, for %d at most: make two pages of it", page, long, mostOfAPage)
		}
		return text
	}
	listed := read("")
	for _, page := range r.Guide.Pages() {
		if !strings.Contains(listed, "- "+page.ID()+": "+page.Title+". "+page.Summary+"\n") && !strings.HasSuffix(listed, page.Summary) {
			t.Errorf("%s is not in the contents:\n%s", page.ID(), listed)
		}
		text := read(page.ID())
		if !strings.HasPrefix(text, "# "+page.Title+"\n\n"+page.Summary+"\n\nIts address in the console: "+page.Address("")+".") {
			t.Errorf("%s begins with %.300q", page.ID(), text)
		}
		for _, part := range page.Parts[1:] {
			if !strings.Contains(text, "# "+part.Title+" {#"+part.Anchor+"}\n") {
				t.Errorf("%s has not its part %s", page.ID(), part.Anchor)
			}
		}
	}
}

func TestTheDocumentationIsSearchedAndReadByItsParts(t *testing.T) {
	r := &Research{Guide: docs.Read()}
	search := func(query string, limit int64) (*pyjson.Object, error) {
		said, err := r.docsSearch(t.Context(), pyjson.Obj("query", query, "limit", limit))
		answer, _ := said.(*pyjson.Object)
		return answer, err
	}
	// What is found is read by the names it is given with.
	for query, page := range map[string]string{
		"why did it sell below my stop loss": "trading/exits", "make a rule live": "signals/signal-rules", "install on a new server": "start/install",
	} {
		answer, err := search(query, 5)
		if err != nil {
			t.Fatal(err)
		}
		found := answer.List("found")
		if len(found) == 0 || answer.Has("contents") {
			t.Fatalf("%s: %d found", query, len(found))
		}
		best := found[0].(*pyjson.Object)
		if best.Text("page") != page || !strings.HasPrefix(best.Text("address"), "/docs/"+page) || best.Text("excerpt") == "" {
			t.Errorf("%s: %v", query, best.Text("address"))
		}
		said, err := r.docsRead(t.Context(), pyjson.Obj("page", best.Text("page"), "section", best.Text("section")))
		if text, _ := said.(string); err != nil || !strings.HasPrefix(text, "# "+best.Text("title")+"\n\n") {
			t.Errorf("%s: %q, %v", query, text, err)
		}
	}
	// Nothing found: what there is.
	answer, err := search("zebra", 5)
	if err != nil || len(answer.List("found")) != 0 || !strings.Contains(answer.Text("contents"), "- trading/exits: ") {
		t.Errorf("nothing found: %v, %v", answer, err)
	}
	for _, limit := range []int64{0, 21} {
		if _, err := search("exits", limit); !refuse.Is(err, refuse.NotPossible) {
			t.Errorf("%d asked: %v", limit, err)
		}
	}
	// However it was written down.
	for _, name := range []string{"trading/exits", "/docs/trading/exits", " trading/exits/ "} {
		if _, err := r.docsRead(t.Context(), pyjson.Obj("page", name, "section", "#nothing-is-kept-overnight")); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for page, said := range map[string]string{
		"trading/nowhere": "The documentation has no page trading/nowhere",
		"trading/exits":   `trading/exits has no part "nowhere"; it has what-a-percentage-means, which-reason-comes-first, `,
	} {
		if _, err := r.docsRead(t.Context(), pyjson.Obj("page", page, "section", "nowhere")); !refuse.Is(err, refuse.NotFound) || !strings.HasPrefix(err.Error(), said) {
			t.Errorf("%s: %v", page, err)
		}
	}
}
