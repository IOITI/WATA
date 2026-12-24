package pydantic

import (
	"math"
	"strconv"
	"strings"
	"time"
)

const inexact = "Datetimes provided to dates should have zero time - e.g. be exact dates"

// Date converts a value to a day, written YYYY-MM-DD, or says why it is none: a day, a moment at midnight, or a moment
// counted in seconds (in milliseconds past 2e10) from 1970.
func Date(loc []string, value any) (string, *Error) {
	refuse := func(kind, said string) (string, *Error) {
		e := wrong(loc, kind, said, value)
		return "", &e
	}
	if text, is := value.(string); is {
		day, problem := dayOf(text)
		switch problem {
		case "":
			return day, nil
		case inexact:
			return refuse("date_from_datetime_inexact", inexact)
		}
		return refuse("date_from_datetime_parsing", "Input should be a valid date or datetime, "+problem)
	}
	if _, is := value.(bool); is {
		return refuse("date_type", "Input should be a valid date")
	}
	seconds, e := Float(loc, value)
	if e != nil {
		return refuse("date_type", "Input should be a valid date")
	}
	day, problem := stamped(seconds)
	switch problem {
	case "":
		return day, nil
	case inexact:
		return refuse("date_from_datetime_inexact", inexact)
	}
	return refuse("date_from_datetime_parsing", "Input should be a valid date or datetime, "+problem)
}

func stamped(value float64) (string, string) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "", "NaN values not permitted"
	}
	seconds := value
	if math.Abs(value) > 2e10 {
		seconds = value / 1000
	}
	seconds = math.Round(seconds*1e6) / 1e6 // a moment is held to the microsecond
	switch {
	case seconds < -62167219200:
		return "", "dates before 0000 are not supported as unix timestamps"
	case seconds > 253402300799:
		return "", "dates after 9999 are not supported as unix timestamps"
	case seconds != math.Trunc(seconds) || math.Mod(seconds, 86400) != 0:
		return "", inexact
	}
	return time.Unix(int64(seconds), 0).UTC().Format("2006-01-02"), ""
}

// dayOf reads a text as a day, and if it is none as a moment.
func dayOf(text string) (string, string) {
	number := func(at, length int) (int, bool) {
		n := 0
		for i := at; i < at+length; i++ {
			if text[i] < '0' || text[i] > '9' {
				return 0, false
			}
			n = n*10 + int(text[i]-'0')
		}
		return n, true
	}
	// A count from 1970 is a moment too.
	if unsigned := signless(text); unsigned != "" {
		whole, fraction, pointed := strings.Cut(unsigned, ".")
		number := digits(whole+fraction) && (!pointed || strings.Count(unsigned, ".") == 1)
		if _, err := strconv.ParseInt("0"+whole, 10, 64); err == nil && number {
			x, _ := strconv.ParseFloat(text, 64)
			return stamped(x)
		}
	}
	if len(text) < 10 {
		return "", "input is too short"
	}
	year, ok := number(0, 4)
	switch {
	case !ok:
		return "", "invalid character in year"
	case text[4] != '-':
		return "", "invalid date separator, expected `-`"
	}
	month, ok := number(5, 2)
	switch {
	case !ok:
		return "", "invalid character in month"
	case text[7] != '-':
		return "", "invalid date separator, expected `-`"
	}
	day, ok := number(8, 2)
	switch {
	case !ok:
		return "", "invalid character in day"
	case month < 1 || month > 12:
		return "", "month value is outside expected range of 1-12"
	case day < 1 || day > time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day():
		return "", "day value is outside expected range"
	}
	if len(text) == 10 {
		return text, ""
	}
	midnight, problem := clock(text[10:])
	switch {
	case problem != "":
		return "", problem
	case !midnight:
		return "", inexact
	}
	return text[:10], ""
}

// clock reads what follows a day in a moment: T12:30, its seconds, their fraction and its offset. It says whether the time
// is midnight.
func clock(text string) (bool, string) {
	if !strings.ContainsRune("Tt _", rune(text[0])) {
		return false, "invalid datetime separator, expected `T`, `t`, `_` or space"
	}
	rest := text[1:]
	midnight := true
	two := func(most int, what string) string {
		if len(rest) < 2 {
			return "input is too short"
		}
		if rest[0] < '0' || rest[0] > '9' || rest[1] < '0' || rest[1] > '9' {
			return "invalid character in " + what
		}
		n := int(rest[0]-'0')*10 + int(rest[1]-'0')
		if n > most {
			return what + " value is outside expected range of 0-" + strconv.Itoa(most)
		}
		midnight = midnight && n == 0
		rest = rest[2:]
		return ""
	}
	if problem := two(23, "hour"); problem != "" {
		return false, problem
	}
	if rest == "" {
		return false, "input is too short"
	}
	if rest[0] != ':' {
		return false, "invalid time separator, expected `:`"
	}
	rest = rest[1:]
	if problem := two(59, "minute"); problem != "" {
		return false, problem
	}
	if rest != "" && rest[0] == ':' {
		rest = rest[1:]
		if problem := two(59, "second"); problem != "" {
			return false, problem
		}
		if rest != "" && (rest[0] == '.' || rest[0] == ',') {
			rest = rest[1:]
			n := 0
			for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
				midnight = midnight && rest[n] == '0'
				n++
			}
			switch {
			case n == 0:
				return false, "second fraction value is more than 6 digits long"
			case n > 6:
				return false, "second fraction value is more than 6 digits long"
			}
			rest = rest[n:]
		}
	}
	switch {
	case rest == "", rest == "Z", rest == "z":
		return midnight, ""
	case rest[0] != '+' && rest[0] != '-':
		return false, "unexpected extra characters at the end of the input"
	}
	rest = rest[1:]
	offset := midnight
	if problem := two(23, "timezone hour"); problem != "" {
		return false, "invalid timezone sign"
	}
	rest = strings.TrimPrefix(rest, ":")
	if problem := two(59, "timezone minute"); problem != "" {
		return false, "invalid timezone minute"
	}
	if rest != "" {
		return false, "unexpected extra characters at the end of the input"
	}
	return offset, ""
}

// signless is a number's text without its one sign.
func signless(text string) string {
	if text != "" && (text[0] == '-' || text[0] == '+') {
		return text[1:]
	}
	return text
}
