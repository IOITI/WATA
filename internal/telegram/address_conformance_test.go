//go:build conformance

package telegram

import "testing"

func TestAProgramBuiltForTheTestsNeverReachesTelegram(t *testing.T) {
	for given, leads := range map[string]string{"": "http://127.0.0.1:9", "https://elsewhere.example": "http://127.0.0.1:9", "http://127.0.0.1:4000": "http://127.0.0.1:4000"} {
		t.Setenv(StandIn, given)
		if bot := BotOf("1:made-up", 7); bot.API != leads {
			t.Errorf("%q leads to %q", given, bot.API)
		}
	}
}
