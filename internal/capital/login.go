package capital

import (
	"os"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Variables are where a login is read in the environment: the key, the account's email, the password chosen for the key.
var Variables = []string{"CAPITAL_API_KEY", "CAPITAL_IDENTIFIER", "CAPITAL_PASSWORD"}

// Login opens a session: the key, the account's email, and the password chosen for the key. There is one or there is nil,
// never an incomplete one; and what prints a Login, or something that holds one, prints neither the key nor the password.
type Login struct{ key, identifier, password string }

// NewLogin is the login of three values; nil when one of them is missing or blank.
func NewLogin(key, identifier, password string) *Login {
	login := &Login{pytext.Strip(key), pytext.Strip(identifier), pytext.Strip(password)}
	if login.key == "" || login.identifier == "" || login.password == "" {
		return nil
	}
	return login
}

// LoginOf is the login that the credential capital.login holds (internal/vault); nil when it has none.
func LoginOf(credential *pyjson.Object) *Login {
	part := func(name string) string {
		text, _ := credential.Get(name).(string)
		return text
	}
	return NewLogin(part("api_key"), part("identifier"), part("password"))
}

// LoginOfEnvironment is the login that the three variables hold; nil without it, with those that are missing.
func LoginOfEnvironment() (login *Login, missing []string) {
	values := make([]string, len(Variables))
	for i, name := range Variables {
		if values[i] = os.Getenv(name); pytext.Strip(values[i]) == "" {
			missing = append(missing, name)
		}
	}
	return NewLogin(values[0], values[1], values[2]), missing
}

// asked is what a session is asked with.
func (l *Login) asked() *pyjson.Object {
	return pyjson.Obj("identifier", l.identifier, "password", l.password, "encryptedPassword", false)
}

// Scrub takes the key and the password out of a text, wherever they are.
func (l *Login) Scrub(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, l.key, "***"), l.password, "***")
}

func (l *Login) String() string {
	return "Login(identifier=" + pytext.Repr(l.identifier) + ", api_key=***, password=***)"
}

// GoString is String, for %#v.
func (l *Login) GoString() string { return l.String() }
