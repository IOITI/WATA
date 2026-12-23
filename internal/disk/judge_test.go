package disk

import (
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	found, _ := value.(*pyjson.Object)
	return found
}

func TestTheDiskIsJudgedAsPythonDid(t *testing.T) {
	reference.Each(t, "judged", func(c struct {
		Latest, Config, Level, Reason, Levels, Figures string
		Morning                                        *string
		Now                                            time.Time
	}) error {
		latest, config := object(t, c.Latest), object(t, c.Config)
		judged := Judge(latest, ThresholdsFrom(config), c.Now)
		if string(judged.Level) != c.Level || judged.Reason != c.Reason {
			return reference.Different(c.Latest+c.Config, string(judged.Level)+": "+judged.Reason, c.Level+": "+c.Reason)
		}
		morning := ""
		if c.Morning != nil {
			morning = *c.Morning
		}
		if said := MorningLine(latest, config, c.Now); said != morning {
			return reference.Different(c.Latest+c.Config, said, morning)
		}

		levels, figures := []any{}, &pyjson.Object{}
		if judged.Total != 0 {
			levels = []any{judged.Thresholds.WarningFree, judged.Thresholds.CriticalFree, judged.Thresholds.DaysLeft}
			figures = pyjson.Obj(
				"at", judged.At, "age_hours", judged.AgeHours, "total", judged.Total, "available", judged.Available,
				"free_percent", judged.FreePercent, "available_per_day", judged.AvailablePerDay, "days_to_critical", nil,
			)
			if judged.DaysToCritical != nil {
				figures.Set("days_to_critical", *judged.DaysToCritical)
			}
		}
		if got := string(pyjson.MustMarshal(levels, pyjson.Style{})); got != c.Levels {
			return reference.Different("the levels of "+c.Config, got, c.Levels)
		}
		if got := string(pyjson.MustMarshal(figures, pyjson.Style{})); got != c.Figures {
			return reference.Different("the figures of "+c.Latest+c.Config, got, c.Figures)
		}
		return nil
	})
}

// A sample is read from a folder that several containers write in: what is no sample of the disk ends nothing.
func TestWhatIsNoSampleEndsNothing(t *testing.T) {
	now := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	const unreadable = "⚠️ WATA: Disk: The last sample of the disk cannot be read."
	for text, want := range map[string]string{
		`{"at": "2026-11-20T07:00:00", "filesystems": [{"total": 100, "available": 1}]}`:        unreadable, // from no place
		`{"at": "2026-11-20T07:00:00+00:00", "filesystems": {"total": 100}}`:                    unreadable,
		`{"at": "2026-11-20T07:00:00+00:00", "filesystems": [7, "here"]}`:                       unreadable,
		`{"at": "2026-11-20T07:00:00+00:00", "filesystems": [{"total": "much"}]}`:               unreadable,
		`{"at": "2026-11-20T07:00:00+00:00", "filesystems": [{"total": 9e9, "available": ""}]}`: "🛑 WATA: Disk: 0.0 GB free of 9.0 GB (0.0 %): under the critical level of 5 %.",
	} {
		if said := MorningLine(object(t, text), pyjson.Obj("reporting", []any{1.0}), now); said != want {
			t.Errorf("%s: said %q", text, said)
		}
	}
}
