package livechecks

import (
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

func TestAPeriodOfALiveCheck(t *testing.T) {
	c := &Checks{ConfigPath: "../../../etc/config_example.json", Now: func() time.Time { return time.Date(2026, 11, 4, 23, 0, 0, 0, time.UTC) }}
	day := func(text string) *pytime.Date {
		found, err := pytime.ParseDate(text)
		if err != nil {
			t.Fatal(err)
		}
		return &found
	}
	made := func(at string) *pine.Rule { return &pine.Rule{Kept: pyjson.Obj("created_at", at)} }
	// A rule made after the last finished day has an empty period, not a refusal.
	from, to, err := c.period(made("2026-11-20T08:00:00Z"), nil, nil)
	if err != nil || from != to || to.String() > "2026-11-05" {
		t.Errorf("from %v to %v: %v", from, to, err)
	}
	for words, asked := range map[string][2]*pytime.Date{
		"The period ends before it starts": {day("2026-11-03"), day("2026-11-02")},
		"A period of ":                     {day("2020-01-01"), nil},
	} {
		if _, _, err := c.period(made("2026-10-01T08:00:00Z"), asked[0], asked[1]); err == nil || !strings.HasPrefix(err.Error(), words) {
			t.Errorf("%v, want %q", err, words)
		}
	}
}
