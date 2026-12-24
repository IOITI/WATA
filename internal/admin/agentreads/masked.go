// Package agentreads is what the AI agent reads of the admin itself, built over the admin's parts outside the agent's
// packages, which reach no service: the health, a service's log lines, trading now, what changed, the TA engine's last
// minutes and what waits to be deployed. What must not reach Anthropic is left out here: an operator's address, a
// credential's last characters, a sign-in.
package agentreads

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const addressSaid = "<address>"

// A credential's last characters, as the audit names it ("…, ending …a1b2"). Python's \s takes more than RE2's does.
var ending = regexp.MustCompile(`,? ending …[^\x09-\x0d\x1c-\x20\x85\xa0\p{Z};,]+`)

// A client's address in a log line: IPv4, and IPv6 written whole or with "::" (never a time of the day, 14:30:00). What
// follows an address is looked at by matching one character more, which keeps the order a search tries them in.
const (
	hex   = `[0-9a-fA-F]{1,4}`
	v4    = `\p{Nd}{1,3}(?:\.\p{Nd}{1,3}){3}`
	after = `(?:[^\p{L}\p{N}_.]|\z)`
	alone = `(?:[^\p{L}\p{N}_.:]|\z)`
)

var address = regexp.MustCompile(`\A(?:(` + v4 + `)` + after +
	`|((?:` + hex + `(?::` + hex + `){0,5})?::(?:` + hex + `:){0,5}` + v4 + `)` + after +
	`|(` + hex + `(?::` + hex + `){7})` + alone +
	`|((?:` + hex + `(?::` + hex + `){0,6})?::(?:` + hex + `(?::` + hex + `){0,6})?)` + alone + `)`)

// masked writes <address> where an address stands, one that no word, dot nor colon runs into.
func masked(text string) string {
	var out strings.Builder
	written, inWord := 0, false
	for at := 0; at < len(text); {
		r, size := utf8.DecodeRuneInString(text[at:])
		if !inWord && (r == ':' || unicode.IsDigit(r) || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			if found := address.FindStringSubmatchIndex(text[at:]); found != nil {
				for group := 2; group < len(found); group += 2 {
					if found[group] < 0 {
						continue
					}
					out.WriteString(text[written:at])
					out.WriteString(addressSaid)
					end := at + found[group+1]
					last, _ := utf8.DecodeLastRuneInString(text[:end])
					written, at, inWord = end, end, runsOn(last)
					break
				}
				continue
			}
		}
		at, inWord = at+size, runsOn(r)
	}
	out.WriteString(text[written:])
	return out.String()
}

// runsOn is whether an address may not begin right after the character.
func runsOn(r rune) bool {
	return r == '_' || r == '.' || r == ':' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

// MaskedLine is a line of a log as the agent reads it: no client's address, no credential's last characters.
func MaskedLine(text string) string { return masked(ending.ReplaceAllString(text, " ending …")) }

// MaskedLog is a service's log as the Logs page reads it, each entry's message masked.
func MaskedLog(found *pyjson.Object) *pyjson.Object {
	entries := []any{}
	for _, entry := range found.Objects("entries") {
		message := ""
		if given := entry.Get("message"); pyjson.Truthy(given) {
			message = pytext.Str(given)
		}
		entries = append(entries, entry.Clone().Set("message", MaskedLine(message)))
	}
	return found.Clone().Set("entries", entries)
}
