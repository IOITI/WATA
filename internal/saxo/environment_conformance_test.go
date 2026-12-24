//go:build conformance

package saxo

import (
	"strings"
	"testing"
)

func TestAProgramBuiltForTheTestsNeverReachesSaxo(t *testing.T) {
	for given, there := range map[string]string{"": "http://127.0.0.1:9/", "http://127.0.0.1:4000": "http://127.0.0.1:4000/"} {
		t.Setenv(StandIn, given)
		for _, name := range []string{"live", "simulation"} {
			e, is := EnvironmentNamed(name)
			for _, address := range []string{e.API, e.Stream, e.Authorize, e.Token} {
				if !is || !strings.HasPrefix(address, there) {
					t.Errorf("with %q for a stand-in, %s asks %s", given, name, address)
				}
			}
		}
	}
}
