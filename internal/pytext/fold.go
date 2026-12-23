package pytext

import (
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// Fold is text.casefold(): two texts that differ by their capitals alone fold the same.
func Fold(text string) string { return strings.Map(cherokee, cases.Fold().String(text)) }

// cherokee gives the letters of that script as capitals, which is how they fold: theirs were there first. The library
// makes the capitals small, and only them.
func cherokee(r rune) rune {
	switch {
	case r >= 0xab70 && r <= 0xabbf:
		return r - 0xab70 + 0x13a0
	case r >= 0x13f8 && r <= 0x13fd:
		return r - 8
	}
	return r
}

// Lower is text.lower(). strings.ToLower reads a letter at a time, and knows neither the sigma that ends a word nor a
// capital that two letters stand for.
func Lower(text string) string { return cases.Lower(language.Und).String(text) }
