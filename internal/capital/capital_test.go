package capital

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

// A made-up login, which is nobody's.
const (
	key      = "made-up-key-7Qz"
	email    = "nobody@example.com"
	password = `a made-up "pass-word" é`
)

func TestNothingButWhatAFeedNeedsIsAskedFor(t *testing.T) {
	reference.Each(t, "allowed", func(c struct{ Method, Path, Refused string }) error {
		err := check(c.Method, c.Path)
		if err == nil && c.Refused == "" {
			return nil
		}
		if err == nil || err.Error() != c.Refused || !errors.Is(err, ErrNotAllowed) {
			return reference.Different(c.Method+" "+c.Path, err, c.Refused)
		}
		return nil
	})
}

func TestALoginIsWholeOrThereIsNone(t *testing.T) {
	reference.Each(t, "logins", func(c struct {
		Key, Identifier, Password, Text string
		Missing                         []string
		Printed, Scrubbed               *string
	}) error {
		login := LoginOf(pyjson.Obj("api_key", c.Key, "identifier", c.Identifier, "password", c.Password))
		for i, value := range []string{c.Key, c.Identifier, c.Password} {
			t.Setenv(Variables[i], value)
		}
		around, missing := LoginOfEnvironment()
		if !reflect.DeepEqual(around, login) || !slices.Equal(missing, c.Missing) {
			return reference.Different(c.Key, missing, c.Missing)
		}
		if login == nil || c.Printed == nil {
			if login != nil || c.Printed != nil {
				return reference.Different(c.Key+c.Identifier+c.Password, login, c.Printed)
			}
			return nil
		}
		for _, format := range []string{"%v", "%+v", "%s", "%#v"} {
			if printed := fmt.Sprintf(format, login); printed != "Login"+*c.Printed {
				return reference.Different(format, printed, *c.Printed)
			}
		}
		if scrubbed := login.Scrub(c.Text); scrubbed != *c.Scrubbed {
			return reference.Different(c.Text, scrubbed, *c.Scrubbed)
		}
		return nil
	})
	if LoginOf(nil) != nil || LoginOf(pyjson.Obj("api_key", 7, "identifier", email, "password", password)) != nil {
		t.Error("a login of what is no text")
	}
}

func TestTheStreamIsWhereCapitalSaysWhenThatIsAPlaceForTheTokens(t *testing.T) {
	reference.Each(t, "hosts", func(c struct{ Host, Stream string }) error {
		if stream := streamOf(parsed(t, c.Host)); stream != c.Stream {
			return reference.Different(c.Host, stream, c.Stream)
		}
		return nil
	})
}

func TestADescriptionIsReadAsPythonReadsIt(t *testing.T) {
	reference.Each(t, "descriptions", func(c struct {
		Said, Fault                         string
		Name, Type, Currency, Hours, Status *string
		Decimals                            *int
	}) error {
		said, _ := parsed(t, c.Said).(*pyjson.Object)
		m, err := describe(said)
		if err == nil {
			_, err = ReadHours(m.OpeningHours)
		}
		if err != nil || c.Fault != "" {
			if err == nil || err.Error() != c.Fault {
				return reference.Different(c.Said, err, c.Fault)
			}
			return nil
		}
		var hours *string
		if m.OpeningHours != nil {
			hours = new(string(pyjson.MustMarshal(m.OpeningHours, pyjson.Style{})))
		}
		got, want := []any{m.Name, m.Type, m.Currency, m.Status, hours, m.Decimals}, []any{c.Name, c.Type, c.Currency, c.Status, c.Hours, c.Decimals}
		if !reflect.DeepEqual(got, want) || m.Said != said {
			return reference.Different(c.Said, written(got), written(want))
		}
		return nil
	})
}

// written writes values that may be missing.
func written(values []any) string {
	var said []string
	for _, value := range values {
		if at := reflect.ValueOf(value); at.IsNil() {
			said = append(said, "none")
		} else {
			said = append(said, fmt.Sprint(at.Elem()))
		}
	}
	return strings.Join(said, " | ")
}

func TestAMarketIsOpenWhenItsHoursSayItAsInPython(t *testing.T) {
	reference.Each(t, "hours", func(c struct {
		Said, Fault string
		Known       bool
		Moments     [][]any
	}) error {
		said, _ := parsed(t, c.Said).(*pyjson.Object)
		hours, err := ReadHours(said)
		if err != nil || c.Fault != "" {
			if err == nil || err.Error() != c.Fault {
				return reference.Different(c.Said, err, c.Fault)
			}
			return nil
		}
		if (hours != nil) != c.Known {
			return reference.Different(c.Said, hours != nil, c.Known)
		}
		for _, moment := range c.Moments {
			at := aMoment(t, moment[0].(string))
			next := ""
			if opens, is := hours.Next(at); is {
				next = pytime.ISO(opens)
			}
			wanted, _ := moment[2].(string)
			if hours.Open(at) != moment[1] || next != wanted {
				return reference.Different(c.Said+" at "+pytime.ISO(at), fmt.Sprint(hours.Open(at), " ", next), fmt.Sprint(moment[1:]))
			}
		}
		return nil
	})
}

func TestTheSettingsAreReadOrRefusedInPythonsWords(t *testing.T) {
	t.Setenv(StandIn, "")
	reference.Each(t, "settings", func(c struct {
		Section, Admin, Mistake, Fault string
		Environment, Address, Folder   string
		Enabled, Minutes               bool
		Instruments                    [][2]string
		Epics                          []string
		Months, Days                   int
		DayFiles                       bool `json:"day_files"`
		QuoteFiles                     bool `json:"quote_files"`
		QuoteDays                      int  `json:"quote_days"`
		AlertAfter                     int  `json:"alert_after"`
	}) error {
		s, err := ReadSettings(aConfiguration(t, c.Section, c.Admin))
		asked := c.Section + " " + c.Admin
		if c.Mistake != "" || c.Fault != "" {
			mistake := Mistake("")
			switch {
			case err == nil:
				return reference.Different(asked, "accepted", c.Mistake+c.Fault)
			case errors.As(err, &mistake) != (c.Mistake != ""):
				return reference.Different(asked, fmt.Sprintf("%T", err), c.Mistake+c.Fault)
			case c.Fault != "TypeError" && err.Error() != c.Mistake+c.Fault:
				return reference.Different(asked, err, c.Mistake+c.Fault)
			case c.Fault == "TypeError" && !strings.HasPrefix(err.Error(), "cannot use '"):
				return reference.Different(asked, err, c.Fault)
			}
			return nil
		}
		if err != nil {
			return reference.Different(asked, err, "accepted")
		}
		wanted := Settings{
			Enabled: c.Enabled, Environment: c.Environment, Minutes: c.Minutes, DayFiles: c.DayFiles, QuoteFiles: c.QuoteFiles,
			MonthsKept: min(c.Months, 24000), DayFilesKept: c.Days, QuoteFilesKept: c.QuoteDays,
			AlertAfter: time.Duration(c.AlertAfter) * time.Second, Folder: c.Folder,
		}
		for _, one := range c.Instruments {
			wanted.Instruments = append(wanted.Instruments, Instrument{one[0], one[1]})
		}
		if !reflect.DeepEqual(s, wanted) || !slices.Equal(s.Epics(), c.Epics) || Address(s.Environment) != c.Address {
			return reference.Different(asked, s, wanted)
		}
		return nil
	})
}

func TestTheStandInIsOnThisMachineAlone(t *testing.T) {
	for _, one := range []struct {
		given string
		taken bool
	}{
		{"http://127.0.0.1:4000", true}, {"http://localhost:4000", true}, {"http://[::1]:4000", true},
		{"", false}, {"https://elsewhere.example", false}, {"http://127.0.0.1.example", false}, {"http://10.0.0.7:4000", false}, {"http://%zz", false},
	} {
		t.Setenv(StandIn, one.given)
		for environment, usual := range map[string]string{
			Demo: "https://demo-api-capital.backend-capital.com", Live: "https://api-capital.backend-capital.com",
		} {
			wanted := usual
			if one.taken {
				wanted = one.given
			}
			if address := Address(environment); address != wanted {
				t.Errorf("%q leads a %s account to %s", one.given, environment, address)
			}
		}
	}
}

func TestTheDaysOfAFolderAreThoseThatHaveAFile(t *testing.T) {
	prices := t.TempDir()
	folder := BarsFolder(prices, "us100")
	if folder != prices+"/capital/bars/us100" || QuotesFolder(prices, "us100") != prices+"/capital/quotes/us100" {
		t.Errorf("the bars are in %s, the quotes in %s", folder, QuotesFolder(prices, "us100"))
	}
	if days := DaysIn(folder); days != nil {
		t.Errorf("days without a folder: %v", days)
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"2026-12-02.csv.gz", "2026-12-01.csv.gz", "20261201.csv.gz", "2026-12-03.csv.gz.part", "notes.csv.gz", "2026-12-04.csv", "2026-02-30.csv.gz",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if said := fmt.Sprint(DaysIn(folder)); said != "[2026-12-01 2026-12-02]" {
		t.Errorf("the days are %s", said)
	}
	if name := DayFile(pytime.NewDate(2026, 12, 1)); name != "2026-12-01.csv.gz" {
		t.Errorf("a day's file is %s", name)
	}
}

// parsed is the value of a JSON text.
func parsed(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func aMoment(t *testing.T, text string) time.Time {
	t.Helper()
	at, _, err := pytime.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// aConfiguration is the tests' own with this section of the feed and, unless it is null, this one of the console.
func aConfiguration(t *testing.T, section, admin string) *config.Config {
	t.Helper()
	content, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	c.Lay(Section, parsed(t, section))
	if admin := parsed(t, admin); admin != nil {
		c.Lay("admin", admin)
	}
	return c
}
