//go:build conformance

package fetch

import "testing"

func TestAProgramBuiltForTheTestsNeverReachesDukascopy(t *testing.T) {
	for given, there := range map[string]string{"": "http://127.0.0.1:9/datafeed", "http://127.0.0.1:4000": "http://127.0.0.1:4000/datafeed"} {
		t.Setenv(StandIn, given)
		if address() != there {
			t.Errorf("with %q for a stand-in, it asks %s", given, address())
		}
	}
}
