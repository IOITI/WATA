//go:build conformance

package capital

import "testing"

func TestAProgramBuiltForTheTestsNeverReachesCapital(t *testing.T) {
	for _, one := range []struct{ standsIn, api, stream string }{
		{"http://127.0.0.1:4000", "http://127.0.0.1:4000", "ws://127.0.0.1:4000/connect"},
		{"", "http://127.0.0.1:9", "ws://127.0.0.1:9/connect"},
	} {
		t.Setenv(StandIn, one.standsIn)
		for _, environment := range Environments {
			if address := Address(environment); address != one.api {
				t.Errorf("with %q for a stand-in, a %s account is at %s", one.standsIn, environment, address)
			}
		}
		for _, host := range []any{nil, "wss://api-streaming-capital.backend-capital.com/", "wss://elsewhere.example", "https://elsewhere.example"} {
			if address := streamOf(host); address != one.stream {
				t.Errorf("with %q for a stand-in, the stream of %v is at %s", one.standsIn, host, address)
			}
		}
		if address := streamOf("ws://127.0.0.1:4001/"); address != "ws://127.0.0.1:4001/connect" {
			t.Errorf("the stand-in's own stream is at %s", address)
		}
	}
}
