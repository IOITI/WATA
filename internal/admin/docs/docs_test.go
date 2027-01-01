package docs

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const drawn = `<svg xmlns="http://www.w3.org/2000/svg" width="760" height="300"></svg>`

// aGuide is a small one, made up.
func aGuide(changed map[string]string) *Guide {
	files := fstest.MapFS{}
	for name, text := range map[string]string{
		"README.md": "# The guide\n\nWhat it is\nabout.\n\nIt has words of its own.\n\n## Start\n\n- [Install](start/install.md): Put it on a server.\n\n" +
			"## Trading\n\n- [Exits](trading/exits.md): Why a position is sold.\n- [Size](trading/size.md): How much is bought.\n",
		"start/install.md": "# Install\n\nPut it on a server.\n\n<!-- pages: /system -->\n\nIt runs on one server.\n\n## 1. Get the files\n\n" +
			"Run `watastart`, see [the exits](../trading/exits.md#stop-loss) or [all of it](../README.md).\n\n" +
			"```bash\nwatastart # [no link](nowhere.md)\n## no heading\n```\n\n## Next releases\n\nThe same again.\n",
		"trading/exits.md": "# Exits\n\nWhy a position\nis sold.\n\n<!-- pages: /exits, /config/exits -->\n\nThere are three reasons.\n\n" +
			"## Stop-loss\n\nIt sells when the result falls. See [below](#stop-loss-1), [`Size`](size.md) and [Saxo](https://www.home.saxo).\n\n" +
			"### By hand\n\n| Button | What it does |\n| --- | --- |\n| **Close** | Sells `now` |\n\n![A line that falls](../pictures/falls.svg \"It falls\")\n\n" +
			"## Stop-loss\n\n> [!WARNING]\n> Nothing sells while it is stopped: écran.\n",
		"trading/size.md":         "# Size\n\nHow much is bought.\n\nA share of the account.\n",
		"pictures/falls.svg":      drawn,
		"pictures/falls-dark.svg": strings.Replace(drawn, "760", "761", 1),
	} {
		files[name] = &fstest.MapFile{Data: []byte(text)}
	}
	for name, text := range changed {
		if files[name] = (&fstest.MapFile{Data: []byte(text)}); text == "" {
			delete(files, name)
		}
	}
	return of(files)
}

func the(t *testing.T, g *Guide, section, name string) *Page {
	t.Helper()
	page, err := g.Page(section, name)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestAPageIsReadAsTheConsoleShowsIt(t *testing.T) {
	g := aGuide(nil)
	if len(g.Wrong) > 0 {
		t.Fatal(g.Wrong)
	}
	if g.Title != "The guide" || g.Summary != "What it is about." || len(g.Sections) != 2 || g.Sections[1].ID != "trading" || g.Sections[1].Title != "Trading" {
		t.Errorf("the contents: %q %q %+v", g.Title, g.Summary, g.Sections)
	}
	exits := the(t, g, "trading", "exits")
	if exits.Title != "Exits" || exits.Summary != "Why a position is sold." || !slices.Equal(exits.Explains, []string{"/exits", "/config/exits"}) {
		t.Errorf("its beginning: %+v", exits)
	}
	var parts []string
	for _, one := range exits.Parts {
		parts = append(parts, strings.Repeat("#", one.Level)+one.Title+" "+one.Anchor)
	}
	if !slices.Equal(parts, []string{"#Exits ", "##Stop-loss stop-loss", "###By hand by-hand", "##Stop-loss stop-loss-1"}) {
		t.Errorf("its parts: %q", parts)
	}
	if under := exits.Under("stop-loss"); len(under) != 2 || under[1].Title != "By hand" {
		t.Errorf("under its heading: %+v", under)
	}
	if len(exits.Under("")) != len(exits.Parts) || exits.Under("nowhere") != nil {
		t.Error("the whole page, or a part that is not there")
	}
	before, after := g.Around(exits)
	if before.ID() != "start/install" || after.ID() != "trading/size" {
		t.Errorf("around it: %v %v", before, after)
	}
	if before, after := g.Around(after); before != exits || after != nil {
		t.Errorf("around the last: %v %v", before, after)
	}
	if _, err := g.Page("trading", "nowhere"); err == nil || err.Error() != "The documentation has no page trading/nowhere" {
		t.Error("a page that is not there:", err)
	}
}

func TestLinksAndPicturesAreTheConsoles(t *testing.T) {
	g := aGuide(nil)
	falls := g.Picture("falls.svg")
	if falls == nil || falls.Width != 760 || falls.Height != 300 || falls.Type != "image/svg+xml" || falls.Dark != g.Picture("falls-dark.svg") {
		t.Fatalf("the picture: %+v", falls)
	}
	if version, is := strings.CutPrefix(falls.Address, "/api/docs/pictures/falls.svg?v="); !is || len(version) != 12 || strings.HasSuffix(falls.Dark.Address, version) {
		t.Error("its address:", falls.Address, falls.Dark.Address)
	}
	text := the(t, g, "trading", "exits").Text
	for _, one := range []string{
		"[below](/docs/trading/exits#stop-loss-1)", "[`Size`](/docs/trading/size)", "[Saxo](https://www.home.saxo)",
		`![A line that falls](` + falls.Address + ` "It falls")`,
	} {
		if !strings.Contains(text, one) {
			t.Errorf("no %s in:\n%s", one, text)
		}
	}
	if shown := g.Pictures(the(t, g, "trading", "exits")); len(shown) != 1 || shown[0] != falls {
		t.Errorf("the pictures of the page: %+v", shown)
	}
	install := the(t, g, "start", "install").Text
	for _, one := range []string{"[the exits](/docs/trading/exits#stop-loss)", "[all of it](/docs)", "watastart # [no link](nowhere.md)\n## no heading\n"} {
		if !strings.Contains(install, one) {
			t.Errorf("no %s in:\n%s", one, install)
		}
	}
}

// What does not hold in the guide is said, once, and what holds is there all the same: the console starts.
func TestWhatIsWrongIsSaid(t *testing.T) {
	size := "# Size\n\nHow much is bought.\n\n"
	for _, c := range []struct {
		what, file, text, said string
	}{
		{"a link to no page", "trading/size.md", size + "[x](nowhere.md)", "trading/size links to nowhere.md, which is not there"},
		{"a link to no part", "trading/size.md", size + "[x](exits.md#nowhere)", "trading/size links to exits.md#nowhere, which is not there"},
		{"a link to no part of its own", "trading/size.md", size + "[x](#nowhere)", "trading/size links to #nowhere, which is not there"},
		{"a link to a file", "trading/size.md", size + "[x](../pictures/falls.svg)", "trading/size links to ../pictures/falls.svg, which is not there"},
		{"a link to a page not listed", "trading/size.md", size + "[x](../../../README.md)", "trading/size links to ../../../README.md, which is not there"},
		{"a picture that is not there", "trading/size.md", size + "![x](../pictures/no.webp)", "trading/size shows ../pictures/no.webp, which is not there"},
		{"another title", "trading/size.md", "# Sizes\n\nHow much is bought.\n", `README.md says of trading/size.md "Size": "How much is bought.", and the page "Sizes": "How much is bought."`},
		{"a page not listed", "trading/more.md", "# More\n\nMore.\n", "README.md does not list trading/more.md"},
		{"a page that is not there", "trading/size.md", "", "README.md lists trading/size.md, which is not there\ntrading/exits links to size.md, which is not there"},
		{"no picture", "pictures/x.webp", "none", "pictures/x.webp is no picture that the guide can show: a WebP, or an SVG that says its size"},
	} {
		g := aGuide(map[string]string{c.file: c.text})
		if strings.Join(g.Wrong, "\n") != c.said {
			t.Errorf("%s: %q", c.what, g.Wrong)
		}
		if the(t, g, "start", "install").Title != "Install" {
			t.Errorf("%s: the other pages went", c.what)
		}
	}
	contents := func(lines string) []string {
		return aGuide(map[string]string{"README.md": "# The guide\n\nIt.\n\n" + lines}).Wrong
	}
	start, exits, size := "- [Install](start/install.md): Put it on a server.\n", "- [Exits](trading/exits.md): Why a position is sold.\n", "- [Size](trading/size.md): How much is bought.\n"
	for lines, said := range map[string]string{
		"## Start\n" + start + "## Trading\n" + exits + size + exits:      "README.md lists trading/exits.md twice",
		"## Start\n" + start + exits + size:                               "README.md: trading/exits.md stands among the pages of start",
		"## Start\n" + start + "## Trading\n" + exits + size + "- More\n": "README.md: a line of another shape: - More",
		start + "## Trading\n" + exits + size:                             "README.md: Install stands before any section",
	} {
		if wrong := contents(lines); !slices.Contains(wrong, said) {
			t.Errorf("%q: %q", lines, wrong)
		}
	}
	if g := aGuide(map[string]string{"README.md": ""}); len(g.Wrong) != 1 || len(g.Pages()) != 0 {
		t.Errorf("without its contents: %q", g.Wrong)
	}
}

// The console draws the pages with ioiti-ui's Markdown, whose anchors are held to the same answers
// (admin_ui/src/features/docs/anchors.test.ts).
func TestAnAnchorIsGitHubs(t *testing.T) {
	written, err := os.ReadFile("testdata/anchors.json")
	if err != nil {
		t.Fatal(err)
	}
	var anchors map[string]string
	if err := json.Unmarshal(written, &anchors); err != nil || len(anchors) < 8 {
		t.Fatal(err, len(anchors))
	}
	for words, anchor := range anchors {
		if parts := partsOf("", "## "+words); len(parts) != 2 || parts[1].Anchor != anchor {
			t.Errorf("%s: %+v, for %s", words, parts[1], anchor)
		}
	}
}

func TestATextWithoutItsMarks(t *testing.T) {
	for marked, said := range map[string]string{
		"**Strong** and *so* on `a*b` \\* c":                "Strong and so on a*b * c",
		"- one\n- [two](x.md)\n\n1. three":                  "one two three",
		"> [!NOTE]\n> When `it` is.\n> > Twice.":            "When it is. Twice.",
		"| A | B |\n| --- | ---: |\n| [x](y.md) | `z` |":    "A · B x · z",
		"Run:\n\n```bash\nwatastart  --all # it\n```\nEnd.": "Run: watastart --all # it End.",
		"![A line](x.svg \"It falls\") and `[no](link.md)`": "A line and [no](link.md)",
		"~~~~\n```\n~~~\nin\n~~~~\nout":                     "``` ~~~ in out",
		"a `code never closed and [a link](x.md)":           "a `code never closed and a link",
	} {
		if got := plain(marked); got != said {
			t.Errorf("%q: %q, for %q", marked, got, said)
		}
	}
}

func TestTheGuideIsSearched(t *testing.T) {
	g := aGuide(nil)
	first := func(query string) string {
		found := g.Search(query, 5)
		if len(found) == 0 {
			return ""
		}
		return found[0].Address()
	}
	for query, address := range map[string]string{
		"exits":                         "/docs/trading/exits", // the page before its parts
		"EXIT":                          "/docs/trading/exits",
		"why is a position sold?":       "/docs/trading/exits",
		"how do I sell by hand":         "/docs/trading/exits#by-hand",
		"ecran":                         "/docs/trading/exits#stop-loss-1",
		"watasta":                       "/docs/start/install#1-get-the-files",
		"releases":                      "/docs/start/install#next-releases",
		"the share of the accounts":     "/docs/trading/size",
		"position sold zebra crocodile": "/docs/trading/exits",
		"zebra":                         "",
		"  ?! ":                         "",
		"":                              "",
	} {
		if got := first(query); got != address {
			t.Errorf("%q: %q, for %q", query, got, address)
		}
	}
	if found := g.Search("stop-loss", 1); len(found) != 1 {
		t.Errorf("one asked: %d", len(found))
	}
	of := 0
	for _, one := range g.Search("exits", 50) {
		if one.Page.Name == "exits" {
			of++
		}
	}
	if of != mostOfAPage {
		t.Errorf("%d parts of one page", of)
	}
}

// What one asks is seldom in the form the guide has it: "why was it refused" for "what refuses an entry".
func TestAWordIsFoundInAnyOfItsForms(t *testing.T) {
	for _, forms := range [][]string{
		{"refuse", "refuses", "refused", "refusing"}, {"stop", "stops", "stopped", "stopping"}, {"size", "sizes", "sized", "sizing"},
		{"sell", "sells", "sold", "selling", "sale"}, {"buy", "buys", "bought", "buying"}, {"trade", "trades", "traded", "trading"},
		{"use", "used", "using"}, {"entry", "entries"}, {"try", "tries", "tried", "trying"}, {"miss", "misses", "missed", "missing"},
		{"index", "indices", "indexes"}, {"set", "sets", "setting", "settings"}, {"lose", "loses", "lost", "losing"},
		{"close", "closes", "closed", "closing"}, {"add", "adds", "added", "adding"}, {"needs", "need", "needed"},
	} {
		for _, form := range forms {
			if got := whatIs(form); got != whatIs(forms[0]) {
				t.Errorf("%s is %q, and %s %q", form, got, forms[0], whatIs(forms[0]))
			}
		}
	}
	for _, others := range [][2]string{{"note", "not"}, {"date", "data"}, {"rate", "ratio"}, {"speed", "spe"}, {"string", "str"}, {"loss", "lose"}} {
		if whatIs(others[0]) == whatIs(others[1]) {
			t.Errorf("%s and %s are both %q", others[0], others[1], whatIs(others[0]))
		}
	}
}

func TestANameOfTheCodeIsOneWord(t *testing.T) {
	g := aGuide(map[string]string{"trading/size.md": "# Size\n\nHow much is bought.\n\n## Most\n\nThe max loss of a day is the day's max loss.\n\n## Keys\n\nIt is `max_day_loss`.\n"})
	for _, query := range []string{"what is max_day_loss", "max_day"} {
		if found := g.Search(query, 3); len(found) != 1 || found[0].Part.Title != "Keys" {
			t.Errorf("%s: %+v", query, found)
		}
	}
}

// A list of settings has the words of all of them: the page that explains one comes first, unless the list is what is searched.
func TestAListComesAfterWhatExplains(t *testing.T) {
	g := aGuide(map[string]string{
		"README.md": "# The guide\n\nIt.\n\n## Start\n\n- [Install](start/install.md): Put it on a server.\n\n## Trading\n\n- [Exits](trading/exits.md): Why a position is sold.\n" +
			"- [Size](trading/size.md): How much is bought.\n\n## Reference\n\n- [The exit's settings](reference/settings-exits.md): Each of them.\n",
		"reference/settings-exits.md": "# The exit's settings\n\nEach of them.\n\n## Stop-loss\n\nThe stop-loss, by hand or by the stop-loss.\n",
	})
	if len(g.Wrong) > 0 {
		t.Fatal(g.Wrong)
	}
	for query, name := range map[string]string{"stop-loss": "exits", "settings of the exits": "settings-exits"} {
		if found := g.Search(query, 1); len(found) != 1 || found[0].Page.Name != name {
			t.Errorf("%s: %+v, for %s", query, found, name)
		}
	}
}

func TestWordsTogetherAreFoundFirst(t *testing.T) {
	g := aGuide(map[string]string{"trading/size.md": "# Size\n\nHow much is bought.\n\n## A zebra apart\n\nThe crocodile comes later.\n\n## Others\n\nA zebra and a crocodile."})
	if found := g.Search("zebra crocodile", 2); len(found) != 2 || found[0].Part.Title != "A zebra apart" {
		t.Errorf("a heading weighs more than two words together: %+v", found)
	}
	g = aGuide(map[string]string{"trading/size.md": "# Size\n\nHow much is bought.\n\n## First\n\nThe crocodile, then a zebra.\n\n## Second\n\nA zebra and a crocodile."})
	if found := g.Search("zebra crocodile", 2); len(found) != 2 || found[0].Part.Title != "Second" {
		t.Errorf("two words together: %+v", found)
	}
}

// The part whose heading says what is searched and nothing else comes before one that says it among other things, though
// that one's text has the words more often.
func TestTheHeadingThatSaysNothingElseIsFoundFirst(t *testing.T) {
	g := aGuide(map[string]string{"trading/size.md": "# Size\n\nHow much is bought.\n\n## Check the zebras made up\n\nA zebra, a zebra and a zebra.\n\n## What a zebra is\n\nAn animal.\n"})
	if found := g.Search("what is a zebra", 2); len(found) != 2 || found[0].Part.Title != "What a zebra is" {
		t.Errorf("Found: %v", found)
	}
}

func TestAnExcerptShowsWhatWasSearched(t *testing.T) {
	long := strings.Repeat("Nothing of it is here. ", 30)
	size := "# Size\n\nHow much is bought.\n\n"
	for _, c := range []struct{ text, query, excerpt string }{
		{"A share of the account.", "share", "How much is bought. A share of the account."},
		{long + "The barrier ends a turbo. " + long, "barrier", "The barrier ends a turbo. " + strings.TrimSpace(strings.Repeat("Nothing of it is here. ", 7)) + " Nothing of it…"},
		{strings.Repeat("word ", 60) + "barrier", "barrier", "…" + strings.Repeat("word ", 12) + "barrier"},
		// At the end of a part, what comes before it is shown rather than a few words alone.
		{long + "Tell it an hour. At 0, they are kept.", "kept", strings.Repeat("Nothing of it is here. ", 7) + "Tell it an hour. At 0, they are kept."},
		{long, "size", "How much is bought. " + strings.TrimSpace(strings.Repeat("Nothing of it is here. ", 7)) + " Nothing of it is…"},
	} {
		found := aGuide(map[string]string{"trading/size.md": size + c.text}).Search(c.query, 1)
		if len(found) != 1 {
			t.Errorf("%q: %d found", c.query, len(found))
		} else if found[0].Excerpt != c.excerpt {
			t.Errorf("%q: %q", c.query, found[0].Excerpt)
		}
	}
}

func TestTheSizeOfAPicture(t *testing.T) {
	webp := func(kind string, body ...byte) []byte {
		data := append([]byte("RIFF\x00\x00\x00\x00WEBP"+kind+"\x00\x00\x00\x00"), body...)
		return append(data, make([]byte, 16)...)
	}
	lossless := binary.LittleEndian.AppendUint32([]byte{0x2f}, uint32(2559)|uint32(1599)<<14)
	for kind, data := range map[string][]byte{
		"lossy":    webp("VP8 ", 0, 0, 0, 0x9d, 1, 0x2a, 0x00, 0x0a, 0x40, 0x06),
		"lossless": webp("VP8L", lossless...),
		"extended": webp("VP8X", 0, 0, 0, 0, 0xff, 0x09, 0x00, 0x3f, 0x06, 0x00),
	} {
		if width, height := webpSize(data); width != 2560 || height != 1600 {
			t.Errorf("%s: %d × %d", kind, width, height)
		}
	}
	for _, none := range []string{"", "RIFF", "RIFF\x00\x00\x00\x00WAVEfmt \x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00", drawn} {
		if width, height := webpSize([]byte(none)); width != 0 || height != 0 {
			t.Errorf("%q: %d × %d", none, width, height)
		}
	}
}
