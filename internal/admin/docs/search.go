package docs

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// The guide is searched by its parts, each found by the words of its text, of its heading and of its page's title. A word is
// found without its accents nor its plural, and by its beginning, so that a search answers as it is typed. A part that has
// some of the words alone is found too, after those that have more of them.

const (
	mostAsked   = 12 // the words of a search that count
	mostOfAPage = 3  // the parts found of one page
	excerptLong = 200
	excerptLead = 60 // how far before the words searched an excerpt begins, at most
)

// What a word weighs by where it stands. The title of a page tells of the page more than of each of its parts.
const (
	inTitle      = 8.0
	inHeading    = 6.0
	inSummary    = 4.0
	inPagesTitle = 2.0
	inText       = 1.0
	again        = 0.15 // for each time more, up to
	againAtMost  = 0.6
	begun        = 0.7 // of a word whose beginning alone is searched
)

// unsaid are the words that say nothing of what is searched, left out unless the search has no other.
var unsaid = wordSet("a an and are as at be been but by can could did do does for from had has have how i if in into is it its me my now of on " +
	"or our should so than that the their them then there these they this to was we were what when where which who why will with would you your")

func wordSet(text string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(text) {
		set[word] = true
	}
	return set
}

// Found is a part of a page that answers a search.
type Found struct {
	Page    *Page
	Part    *Part
	Excerpt string
}

// Address is where it stands in the console.
func (f Found) Address() string { return f.Page.Address(f.Part.Anchor) }

// index is the guide as a search looks in it.
type index struct{ entries []*entry }

type entry struct {
	page    *Page
	part    *Part
	text    string // without its marks
	words   []word // the text's
	weights map[string]float64
}

// word is one of a text: as it is searched, and where it stands.
type word struct {
	said     string
	from, to int
}

func indexed(pages []*Page) *index {
	made := &index{}
	for _, page := range pages {
		for _, part := range page.Parts {
			one := &entry{page: page, part: part, text: plain(part.Text), weights: map[string]float64{}}
			heavier := func(text string, weight float64) {
				for _, w := range wordsOf(text) {
					one.weights[w.said] = max(one.weights[w.said], weight)
				}
			}
			if part.Level == 1 {
				one.text = strings.TrimSpace(page.Summary + " " + one.text)
				heavier(page.Title, inTitle)
				heavier(page.Summary, inSummary)
			} else {
				heavier(part.Title, inHeading)
				heavier(page.Title, inPagesTitle)
			}
			one.words = wordsOf(one.text)
			times := map[string]int{}
			for _, w := range one.words {
				times[w.said]++
			}
			for said, n := range times {
				one.weights[said] = max(one.weights[said], inText) + min(againAtMost, again*float64(n-1))
			}
			made.entries = append(made.entries, one)
		}
	}
	return made
}

// Search gives the parts of the guide that answer a question or some words, the best first.
func (g *Guide) Search(query string, most int) []Found {
	asked := askedOf(query)
	if len(asked) == 0 {
		return nil
	}
	entries := g.index().entries
	weights, rarity := make([][]float64, len(asked)), make([]float64, len(asked))
	whole := 0.0
	for i, one := range asked {
		weights[i] = make([]float64, len(entries))
		holding := 0
		for j, entry := range entries {
			if weights[i][j] = entry.weight(one); weights[i][j] > 0 {
				holding++
			}
		}
		rarity[i] = math.Log(1 + float64(len(entries))/float64(1+holding))
		whole += rarity[i]
	}
	type scored struct {
		*entry
		score float64
	}
	var found []scored
	for j, entry := range entries {
		score, had := 0.0, 0.0
		for i := range asked {
			if weights[i][j] > 0 {
				score += float64(rarity[i] * weights[i][j])
				had += rarity[i]
			}
		}
		if score > 0 {
			found = append(found, scored{entry, score * (had / whole) * (had / whole)})
		}
	}
	slices.SortStableFunc(found, func(a, b scored) int { return cmp.Compare(b.score, a.score) })
	var best []Found
	of := map[*Page]int{}
	for _, one := range found {
		if len(best) == most {
			break
		}
		if of[one.page]++; of[one.page] <= mostOfAPage {
			best = append(best, Found{Page: one.page, Part: one.part, Excerpt: one.excerpt(asked)})
		}
	}
	return best
}

// weight is what a word searched weighs in a part: 0 where it is not.
func (e *entry) weight(asked string) float64 {
	weight := e.weights[asked]
	for said, its := range e.weights {
		if begins(said, asked) {
			weight = max(weight, begun*its)
		}
	}
	return weight
}

// begins says whether a word begins with the one searched. A letter alone is the beginning of too many.
func begins(said, asked string) bool { return len(asked) > 1 && strings.HasPrefix(said, asked) }

// excerpt is the stretch of a part's text that has the most of the words searched, or its beginning.
func (e *entry) excerpt(asked []string) string {
	if len(e.text) <= excerptLong {
		return e.text
	}
	answered := func(w word) int { // which of the words searched it is, -1 for none
		return slices.IndexFunc(asked, func(one string) bool { return w.said == one || begins(w.said, one) })
	}
	at, most := 0, 0
	for i, first := range e.words {
		if answered(first) < 0 {
			continue
		}
		had := map[int]bool{}
		for _, one := range e.words[i:] {
			if one.to > first.from+excerptLong-excerptLead {
				break
			}
			if which := answered(one); which >= 0 {
				had[which] = true
			}
		}
		if len(had) > most {
			at, most = first.from, len(had)
		}
	}
	// It begins with the sentence, when that is near, else a few words before. Near the part's end, where little would
	// follow, with the first sentence from which all of it to the end can be shown.
	from, end := -1, len(e.text)-excerptLong
	for _, one := range e.words {
		if one.from >= at-excerptLead && one.from <= at && (from < 0 || begunAt(e.text, one.from)) {
			from = one.from
		}
	}
	for _, one := range e.words {
		if one.from >= end && one.from < from && begunAt(e.text, one.from) {
			from = one.from
			break
		}
	}
	if from < 0 || from == e.words[0].from {
		from = 0
	}
	to := from
	for _, one := range e.words {
		if one.to <= from+excerptLong {
			to = max(to, one.to)
		}
	}
	for to < len(e.text) && strings.IndexByte(".,;:!?)%", e.text[to]) >= 0 {
		to++
	}
	said := e.text[from:to]
	if !begunAt(e.text, from) {
		said = "…" + said
	}
	if to < len(e.text) && !strings.HasSuffix(said, ".") {
		said = strings.TrimRight(said, ",;:") + "…"
	}
	return said
}

// begunAt says whether a sentence begins there.
func begunAt(text string, at int) bool {
	return at == 0 || slices.ContainsFunc([]string{". ", "? ", "! "}, func(end string) bool { return strings.HasSuffix(text[:at], end) })
}

// askedOf are the words of a search.
func askedOf(query string) []string {
	var all, telling []string
	for _, one := range wordsOf(query) {
		if slices.Contains(all, one.said) {
			continue
		}
		all = append(all, one.said)
		if !unsaid[strings.ToLower(query[one.from:one.to])] {
			telling = append(telling, one.said)
		}
	}
	if len(telling) == 0 {
		telling = all
	}
	return telling[:min(len(telling), mostAsked)]
}

// wordsOf cuts a text in words.
func wordsOf(text string) []word {
	var words []word
	from := -1
	end := func(at int) {
		if from >= 0 {
			words = append(words, word{said: said(text[from:at]), from: from, to: at})
			from = -1
		}
	}
	for at, r := range text {
		switch {
		case !unicode.In(r, unicode.L, unicode.M, unicode.Nd):
			end(at)
		case from < 0:
			from = at
		}
	}
	end(len(text))
	return words
}

// said is a word as it is searched: in small letters, without its accents nor the end of a plural.
func said(word string) string {
	word = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(word))
	ends := func(ends ...string) bool {
		return slices.ContainsFunc(ends, func(end string) bool { return strings.HasSuffix(word, end) })
	}
	switch {
	case len(word) > 4 && ends("ies"):
		return word[:len(word)-3] + "y"
	case len(word) > 4 && ends("sses", "ches", "shes", "xes"):
		return word[:len(word)-2]
	case len(word) > 3 && ends("s") && !ends("ss", "us", "is"):
		return word[:len(word)-1]
	}
	return word
}
