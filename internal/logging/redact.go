package logging

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

const mask = "***"

// A value is only taken for a secret when it looks like one: masking a short value, or a plain word (a test
// configuration's RabbitMQ password is "password"), would mask ordinary words and numbers everywhere.
const (
	shortestSecret    = 8
	shortestPlainWord = 16
)

// What Python takes for a space, the no-break one included: Go's \s knows ASCII's alone.
const (
	spaces      = `\s\v\x1c-\x1f\x85\p{Z}`
	aSpace      = `[` + spaces + `]`
	notInAValue = spaces + `"'<>`
)

// shapes are those of the secrets that addresses, headers and messages carry, whatever their value.
var shapes = []struct {
	pattern *regexp.Regexp
	with    string
}{
	// The stream's address: ?authorization=BEARER%20<token> (before the generic Bearer below).
	{regexp.MustCompile(`(?i)\b(authorization=bearer(?:%20|\+|` + aSpace + `))[^&` + notInAValue + `]+`), "${1}" + mask},
	// The webhook's address, or any other that carries a token in its query.
	{regexp.MustCompile(`(?i)\b((?:access_|refresh_)?token=)[^&` + notInAValue + `]+`), "${1}" + mask},
	// An Authorization header, or a Bearer token said in a message.
	{regexp.MustCompile(`(?i)\b(bearer` + aSpace + `+)[A-Za-z0-9._~+/=-]+`), "${1}" + mask},
	// Telegram's address carries the bot's token: https://api.telegram.org/bot<id>:<secret>/sendMessage
	{regexp.MustCompile(`(/bot)\p{Nd}+:[A-Za-z0-9_-]+`), "${1}" + mask},
	// Saxo's account keys, which its addresses carry in their query, and a body or a message names.
	{regexp.MustCompile(`\b((?:AccountKey|ClientKey)["']?` + aSpace + `*[:=]` + aSpace + `*["']?)[^&` + notInAValue + `]+`), "${1}" + mask},
	// The trader's start line until v0.59.1: "Account: <key>, Client: <key>". Saxo's keys are base64, padded: a word
	// after "Account:" or "Client:" is left as it is.
	{regexp.MustCompile(`\b((?:Account|Client):` + aSpace + `*)[A-Za-z0-9_|+/-]{16,}={1,2}`), "${1}" + mask},
	// A password in an address: amqp://user:password@host, postgresql://user:password@host.
	{regexp.MustCompile(`\b([a-zA-Z][a-zA-Z0-9+.-]*://[^:/@` + spaces + `]+:)[^@/` + spaces + `]+@`), "${1}" + mask + "@"},
	// The Claude API's key (the admin's AI agent): as a header, or as it is written anywhere else.
	{regexp.MustCompile(`(?i)\b(x-api-key["']?` + aSpace + `*[:=]` + aSpace + `*["']?)[^&` + notInAValue + `]+`), "${1}" + mask},
	{regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{8,}`), "sk-ant-" + mask},
}

// Secrets are the values a program holds that no line it writes may show. Its zero value holds none and is ready to
// use, by several goroutines at once.
type Secrets struct {
	mutex   sync.Mutex
	values  map[string]string // by what each is: a renewed token replaces the one before it
	ordered atomic.Pointer[[]string]
}

// Register keeps value out of every line from now on. name says what it is: registering a name again replaces the
// value it stood for, and a value that does not look like a secret ("" for one) takes it away.
func (s *Secrets) Register(name, value string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.values == nil {
		s.values = map[string]string{}
	}
	if looksSecret(value) {
		s.values[name] = value
	} else {
		delete(s.values, name)
	}
	ordered := make([]string, 0, len(s.values))
	for _, one := range s.values {
		if !slices.Contains(ordered, one) {
			ordered = append(ordered, one)
		}
	}
	// The longest first, so that a secret holding another is masked whole.
	slices.SortFunc(ordered, func(a, b string) int {
		if by := utf8.RuneCountInString(b) - utf8.RuneCountInString(a); by != 0 {
			return by
		}
		return strings.Compare(a, b)
	})
	s.ordered.Store(&ordered)
}

// looksSecret says whether a value is long enough, and no plain word unless a long one: a token, a key, a password of
// some strength.
func looksSecret(value string) bool {
	length := utf8.RuneCountInString(value)
	return length >= shortestPlainWord ||
		length >= shortestSecret && strings.ContainsFunc(value, func(r rune) bool { return !unicode.IsLetter(r) })
}

// Redact is text without any secret: the values registered, then the shapes of secrets.
func (s *Secrets) Redact(text string) string {
	if ordered := s.ordered.Load(); ordered != nil {
		for _, value := range *ordered {
			text = strings.ReplaceAll(text, value, mask)
		}
	}
	for i := range shapes {
		text = shapes[i].pattern.ReplaceAllString(text, shapes[i].with)
	}
	return text
}
