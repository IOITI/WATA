package vault

import (
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// What surrounds the other parts is taken off, never what surrounds a password: Python kept its last line break, with
// which Capital.com refuses the login.
func TestALineBreakAfterAPasswordIsRefused(t *testing.T) {
	given := func(password string) *pyjson.Object {
		return pyjson.Obj("api_key", "key12345\n", "identifier", "someone\n", "password", password)
	}
	if value, err := Check(CapitalLogin, given(" a pass ")); err != nil || value.Get("password") != " a pass " || value.Get("api_key") != "key12345" {
		t.Errorf("kept as %v, %v", value, err)
	}
	if value, err := Check(CapitalLogin, given("a pass\n")); err == nil || !strings.Contains(err.Error(), "key's password is not as expected (") {
		t.Errorf("a password and a line break: %v, %v", value, err)
	}
}
