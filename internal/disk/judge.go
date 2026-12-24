package disk

import (
	"fmt"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytime"
)

// Level says how the server's disk is.
type Level string

const (
	Fine     Level = "ok"
	Warning  Level = "warning"
	Critical Level = "critical"
	Stale    Level = "stale" // its last sample is hours old, or cannot be read: the hourly timer stopped
	Unknown  Level = "none"  // no sample was ever taken
)

// staleHours is the age from which a sample says nothing any more: one is taken each hour, and three missed are no delay.
const staleHours = 3

// Thresholds are the alarm levels of the reporting section.
type Thresholds struct {
	WarningFree  pynum.Number // the free space, in percent, under which the disk warns
	CriticalFree pynum.Number // and under which it is critical
	DaysLeft     int64        // it warns, too, this many days before the critical level at the pace of the last days; 0: never
}

// ThresholdsFrom reads them in config.json. One that is not there has its default.
func ThresholdsFrom(config *pyjson.Object) Thresholds {
	reporting, _ := config.Get("reporting").(*pyjson.Object)
	given := func(key string, otherwise int64) pynum.Number {
		if value, is := pyjson.Kept(reporting.Get(key)); is {
			return value
		}
		return pynum.Whole(otherwise)
	}
	return Thresholds{
		WarningFree:  given("disk_warning_free_percent", 15),
		CriticalFree: given("disk_critical_free_percent", 5),
		DaysLeft:     int64(given("disk_warning_days_left", 14).Float()),
	}
}

// Judged is how the disk is, by its newest sample, and why.
type Judged struct {
	Level  Level
	Reason string

	// What it was judged on, as the console shows it: all of it empty without a sample that can be read.
	At              any // when the sample was taken, as it says
	AgeHours        float64
	Total           int64 // bytes
	Available       int64
	FreePercent     float64
	AvailablePerDay any      // the pace of the last days, as the sample holds it
	DaysToCritical  *float64 // at that pace; nil while the free space does not fall
	Thresholds      Thresholds
}

// Object is the judgement as the console reads it.
func (j Judged) Object() *pyjson.Object {
	said := &pyjson.Object{}
	if j.Total != 0 {
		var days any
		if j.DaysToCritical != nil {
			days = *j.DaysToCritical
		}
		said = pyjson.Obj("at", j.At, "age_hours", j.AgeHours, "total", j.Total, "available", j.Available,
			"free_percent", j.FreePercent, "available_per_day", j.AvailablePerDay, "days_to_critical", days,
			"thresholds", j.Thresholds.Object())
	}
	return said.Set("level", string(j.Level)).Set("reason", j.Reason)
}

// Object is the alarm levels as the console reads them.
func (t Thresholds) Object() *pyjson.Object {
	return pyjson.Obj("warning_free_percent", t.WarningFree, "critical_free_percent", t.CriticalFree, "warning_days_left", t.DaysLeft)
}

// Said is the line that tells it.
func (j Judged) Said() string { return "Disk: " + j.Reason }

// Judge says how the disk is at a moment: the one that holds WATA, by its newest sample, nil when there is none.
func Judge(latest *pyjson.Object, levels Thresholds, now time.Time) Judged {
	if latest.Len() == 0 {
		return Judged{Level: Unknown, Reason: "No sample of the disk yet: the hourly timer (watadisk) is made by the install"}
	}
	at, placed, read := Moment(latest.Get("at"))
	holding := HoldingWATA(latest)
	total, available := size(holding.Get("total")), size(holding.Get("available"))
	if !read || !placed || total == 0 {
		return Judged{Level: Stale, Reason: "The last sample of the disk cannot be read"}
	}

	free := available / total * 100
	critical := float64(total*levels.CriticalFree.Float()) / 100
	trend, _ := latest.Get("trend").(*pyjson.Object)
	var days *float64
	if pace, _ := pyjson.Real(trend.Get("available_per_day")); available <= critical {
		days = new(float64)
	} else if pace < 0 {
		left := (available - critical) / -pace
		days = &left
	}
	age := pytime.Seconds(now.Sub(at)) / 3600

	j := Judged{
		At: latest.Get("at"), AgeHours: pynum.Round(age, 2), Total: int64(total), Available: int64(available),
		FreePercent: pynum.Round(free, 2), AvailablePerDay: trend.Get("available_per_day"), Thresholds: levels,
	}
	pace := ""
	if days != nil {
		shown := pynum.Round(*days, 1)
		j.DaysToCritical = &shown
		pace = fmt.Sprintf("; %s days to the critical level at the pace of the last days", pynum.Fixed(*days, 0))
	}
	left := fmt.Sprintf("%s free of %s (%s %%)", gigabytes(available), gigabytes(total), pynum.Fixed(free, 1))
	switch {
	case age > staleHours:
		j.Level = Stale
		j.Reason = fmt.Sprintf("No sample of the disk for %s h (the hourly timer, watadisk); last: %s", pynum.Fixed(age, 0), left)
	case free < levels.CriticalFree.Float():
		j.Level = Critical
		j.Reason = fmt.Sprintf("%s: under the critical level of %s %%", left, pynum.General(levels.CriticalFree.Float(), 6))
	case free < levels.WarningFree.Float():
		j.Level = Warning
		j.Reason = fmt.Sprintf("%s: under %s %%%s", left, pynum.General(levels.WarningFree.Float(), 6), pace)
	case levels.DaysLeft > 0 && days != nil && *days <= float64(levels.DaysLeft):
		j.Level = Warning
		j.Reason = fmt.Sprintf("%s%s, within %d days", left, pace, levels.DaysLeft)
	default:
		j.Level, j.Reason = Fine, left+pace
	}
	return j
}

// MorningLine is what is said each morning while the disk is not fine; "" when it is, or on a server whose disk was
// never sampled.
func MorningLine(latest, config *pyjson.Object, now time.Time) string {
	judged := Judge(latest, ThresholdsFrom(config), now)
	mark := "⚠️"
	switch judged.Level {
	case Fine, Unknown:
		return ""
	case Critical:
		mark = "🛑"
	}
	return fmt.Sprintf("%s WATA: %s.", mark, judged.Said())
}

// size is a number of bytes, whole; 0 for what is none.
func size(value any) float64 {
	bytes, _ := pyjson.Real(value)
	return float64(int64(bytes))
}

func gigabytes(bytes float64) string { return pynum.Fixed(bytes/1e9, 1) + " GB" }
