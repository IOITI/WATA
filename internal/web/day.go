package web

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pytime"
)

// day reads a day as pydantic does: 2026-10-12, a moment that is a midnight whatever its zone, or the number that stands
// for one, seconds since 1970 or thousandths of a second.
func day(value any, at *place, wrong *faults) (pytime.Date, bool) {
	var found moment
	switch value := value.(type) {
	case string:
		found = momentIn(value)
	case int64:
		found = momentOf(value)
	case *big.Int:
		if found.wrong = tooLate; value.Sign() < 0 {
			found.wrong = tooEarly
		}
	case float64:
		found = momentAt(value)
	default:
		wrong.add("date_type", at, "Input should be a valid date", value)
		return pytime.Date{}, false
	}
	switch {
	case found.wrong != "":
		wrong.add("date_from_datetime_parsing", at, "Input should be a valid date or datetime, "+found.wrong, value, "error", found.wrong)
	case found.late:
		wrong.add("date_from_datetime_inexact", at, "Datetimes provided to dates should have zero time - e.g. be exact dates", value)
	case found.year == 0:
		const said = "year 0 is out of range"
		wrong.add("date_parsing", at, "Input should be a valid date in the format YYYY-MM-DD, "+said, value, "error", said)
	default:
		return pytime.NewDate(found.year, found.month, found.day), true
	}
	return pytime.Date{}, false
}

// moment is what was read of one: its date, whether it is later than the midnight that begins it, or why it is none.
type moment struct {
	year  int
	month time.Month
	day   int
	late  bool
	wrong string
}

const (
	tooEarly = "dates before 0000 are not supported as unix timestamps"
	tooLate  = "dates after 9999 are not supported as unix timestamps"

	// mostSeconds is how far a number counts seconds: one further from 0 counts their thousandths.
	mostSeconds = 20_000_000_000
	firstSecond = -62_167_219_200 // of the year 0
	lastSecond  = 253_402_300_799 // of the year 9999
)

func momentOf(number int64) moment {
	if number >= -mostSeconds && number <= mostSeconds {
		return since1970(number, false)
	}
	rest := number % 1000
	if number /= 1000; rest < 0 {
		number--
	}
	return since1970(number, rest != 0)
}

func momentAt(number float64) moment {
	if math.IsNaN(number) {
		return moment{wrong: "NaN values not permitted"}
	}
	if math.Abs(number) > mostSeconds {
		number /= 1000
	}
	seconds := math.Floor(number)
	switch {
	case seconds < firstSecond:
		return moment{wrong: tooEarly}
	case seconds > lastSecond:
		return moment{wrong: tooLate}
	}
	return since1970(int64(seconds), math.Round((number-seconds)*1e6) != 0)
}

func since1970(seconds int64, more bool) moment {
	switch {
	case seconds < firstSecond:
		return moment{wrong: tooEarly}
	case seconds > lastSecond:
		return moment{wrong: tooLate}
	}
	found := moment{late: more || seconds%86_400 != 0}
	found.year, found.month, found.day = time.Unix(seconds, 0).UTC().Date()
	return found
}

// momentIn reads a moment written in a text, or the number it holds. What is neither is said wrong as a moment.
func momentIn(text string) moment {
	found := dateIn(text)
	if found.wrong == "" && len(text) > 10 {
		found.late, found.wrong = timeIn(text[10:])
	}
	if found.wrong == "" {
		return found
	}
	digits := strings.TrimPrefix(strings.TrimPrefix(text, "+"), "-")
	if whole, fraction, pointed := strings.Cut(digits, "."); len(digits) < len(text)-1 || !areFigures(whole) || !areFigures(fraction) || digits == "" || digits == "." {
		return found
	} else if _, err := strconv.ParseInt("0"+whole, 10, 64); err != nil {
		return found
	} else if pointed {
		number, _ := strconv.ParseFloat(text, 64)
		return momentAt(number)
	}
	number, _ := strconv.ParseInt(text, 10, 64)
	return momentOf(number)
}

func areFigures(text string) bool { return strings.Trim(text, "0123456789") == "" }

// figures reads two figures at a place of a text, -1 when they are not there.
func figures(text string, from int) int {
	if len(text) < from+2 || !areFigures(text[from:from+2]) {
		return -1
	}
	return int(text[from]-'0')*10 + int(text[from+1]-'0')
}

func dateIn(text string) moment {
	if len(text) < 10 {
		return moment{wrong: "input is too short"}
	}
	century, year, month, day := figures(text, 0), figures(text, 2), figures(text, 5), figures(text, 8)
	switch {
	case century < 0 || year < 0:
		return moment{wrong: "invalid character in year"}
	case text[4] != '-':
		return moment{wrong: "invalid date separator, expected `-`"}
	case month < 0:
		return moment{wrong: "invalid character in month"}
	case text[7] != '-':
		return moment{wrong: "invalid date separator, expected `-`"}
	case day < 0:
		return moment{wrong: "invalid character in day"}
	case month < 1 || month > 12:
		return moment{wrong: "month value is outside expected range of 1-12"}
	}
	year += century * 100
	if day < 1 || day > time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day() {
		return moment{wrong: "day value is outside expected range"}
	}
	return moment{year: year, month: time.Month(month), day: day}
}

// timeIn reads what follows the date of a moment: whether it is later than midnight, or why it is no time.
func timeIn(text string) (late bool, wrong string) {
	if !strings.Contains("Tt _", text[:1]) {
		return false, "invalid datetime separator, expected `T`, `t`, `_` or space"
	}
	if text = text[1:]; len(text) < 5 {
		return false, "input is too short"
	}
	hour, minute, second, fraction := figures(text, 0), figures(text, 3), 0, ""
	switch {
	case hour < 0:
		return false, "invalid character in hour"
	case text[2] != ':':
		return false, "invalid time separator, expected `:`"
	case minute < 0:
		return false, "invalid character in minute"
	case hour > 23:
		return false, "hour value is outside expected range of 0-23"
	case minute > 59:
		return false, "minute value is outside expected range of 0-59"
	}
	text = text[5:]
	if rest, is := strings.CutPrefix(text, ":"); is {
		if second = figures(rest, 0); second < 0 {
			return false, "invalid character in second"
		}
		if second > 59 {
			return false, "second value is outside expected range of 0-59"
		}
		if text = rest[2:]; text != "" && (text[0] == '.' || text[0] == ',') {
			after := strings.TrimLeft(text[1:], "0123456789")
			if fraction = text[1 : len(text)-len(after)]; fraction == "" {
				return false, "second fraction digits missing after `.`"
			}
			text = after
		}
	}
	// What is past the millionths of a second is let go.
	fraction = fraction[:min(len(fraction), 6)]
	return hour > 0 || minute > 0 || second > 0 || strings.Trim(fraction, "0") != "", zoneIn(text)
}

// zoneIn reads the zone at the end of a moment, if there is one: why it is none.
func zoneIn(text string) (wrong string) {
	if text == "" || text == "Z" || text == "z" {
		return ""
	}
	if text[0] == 'Z' || text[0] == 'z' {
		return "unexpected extra characters at the end of the input"
	}
	rest := text
	for _, sign := range []string{"+", "-", "\u2212"} {
		if after, is := strings.CutPrefix(text, sign); is {
			rest = after
		}
	}
	if len(rest) == len(text) {
		return "invalid timezone sign"
	}
	hour := figures(rest, 0)
	if hour < 0 {
		return "invalid timezone hour"
	}
	rest = strings.TrimPrefix(rest[2:], ":")
	minute := figures(rest, 0)
	switch {
	case minute < 0:
		return "invalid timezone minute"
	case minute > 59:
		return "timezone minute value is outside expected range of 0-59"
	case hour > 23:
		return "timezone offset must be less than 24 hours"
	case len(rest) > 2:
		return "unexpected extra characters at the end of the input"
	}
	return ""
}
