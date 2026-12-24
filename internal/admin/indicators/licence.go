package indicators

import (
	"regexp"
	"strings"

	"github.com/IOITI/wata/internal/pytext"
)

// UnreadLicence is said of a source whose header names no licence.
const UnreadLicence = "see LuxAlgo's NOTICE"

// Each licence sentence's start, the rest of its line taken whole; the words that may stand before the address ending it.
var licenceSentences = []struct {
	start  *regexp.Regexp
	before []string
}{
	{regexp.MustCompile(`(?i)licen[cs]ed under (?:a |an |the )?(.+)`), nil},
	{regexp.MustCompile(`(?i)subject to the terms of the (.+)`), []string{"at"}},
}

// The short name that may end a licence sentence, and a licence that forbids commercial use, as Creative Commons' NC does.
var (
	shortName     = regexp.MustCompile(`\(([A-Z][A-Za-z0-9 .\-]{1,40})\)$`)
	nonCommercial = regexp.MustCompile(`(?i)\bNC\b|NonCommercial|Non-Commercial`)
)

// LicenceOf is what a source's opening comments say of its licence, and of its owner, nil when they name none.
func LicenceOf(source string) (licence string, owner *string) {
	lines := pytext.SplitLines(source)
	for _, line := range lines[:min(len(lines), headerLines)] {
		text := pytext.Strip(line)
		if !strings.HasPrefix(text, "//") {
			continue
		}
		text = pytext.Strip(strings.TrimLeft(text, "/"))
		for _, sentence := range licenceSentences {
			found := sentence.start.FindStringSubmatch(text)
			if found == nil || licence != "" {
				continue
			}
			said := strings.TrimRight(pytext.Strip(withoutAddress(found[1], sentence.before)), ".")
			if short := shortName.FindStringSubmatch(strings.TrimRightFunc(said, pytext.IsSpace)); short != nil {
				licence = short[1]
			} else {
				licence = pytext.Head(said, 120)
			}
		}
		if _, after, marked := strings.Cut(text, "©"); marked && owner == nil {
			if after = strings.TrimLeftFunc(after, pytext.IsSpace); after != "" {
				owner = new(pytext.Head(strings.TrimRightFunc(after, pytext.IsSpace), 80))
			}
		}
	}
	if licence == "" {
		licence = UnreadLicence
	}
	return licence, owner
}

// lastWord gives where the last word of text[:end] starts, and where the spaces before it start.
func lastWord(text string, end int) (word, spaces int) {
	word = len(strings.TrimRightFunc(text[:end], func(r rune) bool { return !pytext.IsSpace(r) }))
	return word, len(strings.TrimRightFunc(text[:word], pytext.IsSpace))
}

// withoutAddress is a licence sentence without the address that ends it (its last word, after a space) nor the words
// before it. It reads the line once: a pattern with a lazy group before the end of the line took minutes on a header
// line made to.
func withoutAddress(rest string, before []string) string {
	rest = strings.TrimRightFunc(rest, pytext.IsSpace)
	word, spaces := lastWord(rest, len(rest))
	if word == spaces || !isAddress(rest[word:]) {
		return rest
	}
	for i := len(before) - 1; i >= 0; i-- {
		end := spaces
		word, spaces = lastWord(rest, end)
		if word == spaces || word == end || !strings.EqualFold(rest[word:end], before[i]) {
			return rest
		}
	}
	switch {
	case spaces > 0:
		return rest[:spaces]
	case pytext.Len(rest[:word]) >= 2:
		return pytext.Head(rest, 1)
	}
	return rest
}

func isAddress(word string) bool {
	lower := strings.ToLower(word)
	for _, scheme := range []string{"http://", "https://"} {
		if strings.HasPrefix(lower, scheme) && len(word) > len(scheme) {
			return true
		}
	}
	return false
}
