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
// found in any of its forms ("refuses" for "refused", "buy" for "bought"), and by its beginning, so that a search answers as
// it is typed. A part that has some of the words alone is found too, after those that have more of them.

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
	begun        = 0.7  // of a word whose beginning alone is searched
	together     = 0.5  // more, for two words that follow one another as they do in the search: "stop-loss", "end of the day"
	nothingElse  = 1.5  // times more, for a heading that says what is searched and nothing else: "What a turbo is"
	ofAList      = 0.33 // times less, for a page that lists the settings, the tools or the questions: what explains them comes first
)

// unsaid are the words that say nothing of what is searched, left out unless the search has no other; and what an apostrophe
// leaves of some.
var unsaid = wordSet("a an and are as at be been but by can could did do does for from had happen happens has have how i if in into is it its me mean means much my now of on " +
	"or our s should so t than that the their them then there these they this through to was we were what when where which who why will with would you your")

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
	heading []string           // what the words of its heading are, those that say nothing left out
	text    string             // without its marks
	words   []word             // the text's
	weights map[string]float64 // by what a word is
	written map[string]string  // what each is, by how it is written
	pairs   map[pair]float64   // of the words that follow one another
}

// pair is two words that follow one another, those that say nothing left out.
type pair [2]string

func pairsOf(words []word) []pair {
	var pairs []pair
	before := ""
	for _, one := range words {
		if unsaid[one.written] {
			continue
		}
		if before != "" {
			pairs = append(pairs, pair{before, one.is})
		}
		before = one.is
	}
	return pairs
}

// word is one of a text, or of a search: how it is written, in small letters without its accents, what it is whatever its
// form, and where it stands.
type word struct {
	written, is string
	from, to    int
}

// answers says whether a word is the one searched, or begins as it does. A letter alone is the beginning of too many.
func (w word) answers(asked word) bool { return w.is == asked.is || begins(w.written, asked) }

func begins(written string, asked word) bool {
	return len(asked.written) > 1 && strings.HasPrefix(written, asked.written)
}

func indexed(pages []*Page) *index {
	made := &index{}
	for _, page := range pages {
		for _, part := range page.Parts {
			one := &entry{
				page: page, part: part, text: plain(part.Text),
				weights: map[string]float64{}, written: map[string]string{}, pairs: map[pair]float64{},
			}
			for _, w := range wordsOf(part.Title) {
				if !unsaid[w.written] {
					one.heading = append(one.heading, w.is)
				}
			}
			heavier := func(text string, weight float64) {
				words := wordsOf(text)
				for _, w := range words {
					one.weights[w.is] = max(one.weights[w.is], weight)
					one.written[w.written] = w.is
				}
				for _, two := range pairsOf(words) {
					one.pairs[two] = max(one.pairs[two], weight)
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
				times[w.is]++
				one.written[w.written] = w.is
			}
			for is, n := range times {
				one.weights[is] = max(one.weights[is], inText) + min(againAtMost, again*float64(n-1))
			}
			for _, two := range pairsOf(one.words) {
				one.pairs[two] = max(one.pairs[two], inText)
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
		for i := 1; i < len(asked); i++ {
			score += together * (rarity[i-1] + rarity[i]) * entry.pairs[pair{asked[i-1].is, asked[i].is}]
		}
		headed := entry.headed(asked)
		if headed {
			score *= nothingElse
		}
		if entry.page.Lists() && !(headed && entry.part.Level == 1) { // its title searched, it is the page wanted
			score *= ofAList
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

// headed says whether the heading of a part has no word that is not searched.
func (e *entry) headed(asked []word) bool {
	return len(e.heading) > 0 && !slices.ContainsFunc(e.heading, func(is string) bool {
		return !slices.ContainsFunc(asked, func(one word) bool { return one.is == is })
	})
}

// weight is what a word searched weighs in a part: 0 where it is not.
func (e *entry) weight(asked word) float64 {
	weight := e.weights[asked.is]
	for written, is := range e.written {
		if begins(written, asked) {
			weight = max(weight, begun*e.weights[is])
		}
	}
	return weight
}

// excerpt is the stretch of a part's text that has the most of the words searched, or its beginning.
func (e *entry) excerpt(asked []word) string {
	if len(e.text) <= excerptLong {
		return e.text
	}
	answered := func(w word) int { return slices.IndexFunc(asked, w.answers) } // which of the words searched it is, -1 for none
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
func askedOf(query string) []word {
	var all, telling []word
	for _, one := range wordsOf(query) {
		if slices.ContainsFunc(all, func(before word) bool { return before.is == one.is }) {
			continue
		}
		all = append(all, one)
		if !unsaid[one.written] {
			telling = append(telling, one)
		}
	}
	if len(telling) == 0 {
		telling = all
	}
	return telling[:min(len(telling), mostAsked)]
}

// wordsOf cuts a text in words. A name of the code is one of them: stoploss_percent.
func wordsOf(text string) []word {
	var words []word
	from := -1
	end := func(at int) {
		if from >= 0 {
			written := small(text[from:at])
			words = append(words, word{written: written, is: whatIs(written), from: from, to: at})
			from = -1
		}
	}
	for at, r := range text {
		switch {
		case r != '_' && !unicode.In(r, unicode.L, unicode.M, unicode.Nd):
			end(at)
		case from < 0:
			from = at
		}
	}
	end(len(text))
	return words
}

// small is a word in small letters, without its accents.
func small(word string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(word))
}

// irregular are the forms that no ending tells, and the two nouns that everyone uses for their verb.
var irregular = map[string]string{
	"began": "begin", "begun": "begin", "bought": "buy", "broke": "break", "broken": "break", "built": "build", "came": "come",
	"chose": "choose", "chosen": "choose", "fallen": "fall", "fell": "fall", "forgot": "forget", "forgotten": "forget",
	"found": "find", "gave": "give", "given": "give", "goes": "go", "gone": "go", "got": "get", "held": "hold", "indice": "index",
	"indices": "index", "kept": "keep", "known": "know", "led": "lead", "left": "leave", "lost": "lose", "made": "make",
	"paid": "pay", "purchase": "buy", "purchases": "buy", "ran": "run", "risen": "rise", "rose": "rise", "said": "say",
	"sale": "sell", "sales": "sell", "saw": "see", "seen": "see", "sent": "send", "shown": "show", "sold": "sell",
	"spent": "spend", "stole": "steal", "stolen": "steal", "taken": "take", "told": "tell", "took": "take", "went": "go",
	"won": "win", "written": "write", "wrote": "write",
}

// whatIs is a word whatever its form: "refus" for refuse, refuses, refused and refusing. It is made to be compared, not read.
func whatIs(word string) string {
	if regular, is := irregular[word]; is {
		word = regular
	}
	word = singular(word)
	for _, ending := range []string{"ing", "ed"} {
		stem, cut := strings.CutSuffix(word, ending)
		if !cut || strings.HasSuffix(word, "eed") || !strings.ContainsAny(stem, vowels+"y") {
			continue
		}
		n := len(stem)
		switch {
		case ending == "ed" && strings.HasSuffix(stem, "i"): // tried
			return stem[:n-1] + "y"
		case n > 3 && stem[n-1] == stem[n-2] && !strings.ContainsAny(stem[n-1:], "lsz"+vowels): // stopped
			return stem[:n-1]
		case n > 1 && n < 4 && !strings.ContainsAny(stem[n-1:], "wxy"+vowels) && strings.ContainsAny(stem[n-2:n-1], vowels): // sized
			return stem + "e"
		}
		return stem
	}
	if len(word) > 4 {
		word = strings.TrimSuffix(word, "e")
	}
	return word
}

const vowels = "aeiou"

// singular is a word without the end of a plural.
func singular(word string) string {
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
