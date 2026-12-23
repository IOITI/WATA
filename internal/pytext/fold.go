package pytext

import "golang.org/x/text/cases"

// Fold is text.casefold(): two texts that differ by their capitals alone fold the same.
func Fold(text string) string { return cases.Fold().String(text) }
