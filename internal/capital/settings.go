package capital

import (
	"cmp"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Section is where the settings of the feed are in the configuration.
const Section = "trade.config.capital_feed"

// The two kinds of accounts Capital.com has: that of made-up money and that of real money. Their prices are the same.
const (
	Demo = "demo"
	Live = "live"
)

// Environments are the two of them.
var Environments = []string{Demo, Live}

// StandIn is the variable that leads a program to a stand-in for Capital.com: the tests from outside. Only an address of
// this machine is taken.
const StandIn = "WATA_CAPITAL_API"

// Address is where the REST API is for a kind of account. It is no setting: whoever could change it would be given the key.
func Address(environment string) string {
	if at, err := url.Parse(os.Getenv(StandIn)); err == nil && isHere(at) {
		return at.String()
	}
	if environment == Live {
		return "https://api-capital.backend-capital.com"
	}
	return "https://demo-api-capital.backend-capital.com"
}

// isHere says whether an address is one of this machine.
func isHere(at *url.URL) bool {
	return slices.Contains([]string{"127.0.0.1", "localhost", "::1"}, strings.ToLower(at.Hostname()))
}

const (
	// mostInstruments is how many Capital.com sends the quotes of on one stream.
	mostInstruments = 40
	// mostDaysKept is the longest a retention of files may be.
	mostDaysKept = 3650
	// defaultFolder is where the history of prices is, unless admin.persistant.price_history_path says otherwise.
	defaultFolder = "/app/var/lib/price_history"
)

var (
	epicPattern  = whole(anEpic)
	labelPattern = whole(`[a-z0-9][a-z0-9_-]{0,31}`)
)

// IsEpic says whether a text may be the name Capital.com gives an instrument.
func IsEpic(text string) bool { return epicPattern.MatchString(text) }

// IsLabel says whether a text may be the name WATA gives one.
func IsLabel(text string) bool { return labelPattern.MatchString(text) }

// Instrument is one that is recorded: by the name Capital.com gives it, and by WATA's, which is the index of the rules
// (us100) and the folder of its files.
type Instrument struct{ Epic, Label string }

// Settings are those of the feed.
//
// They are checked by the feed itself, by the console and at an install, and by no other service: a mistake in them must
// not keep the trader from starting. The login is not among them. Capital.com has no key that can only read prices, and
// the console, which is reached from the web, reads and writes the configuration.
type Settings struct {
	Enabled     bool
	Environment string // Demo or Live: the account the key logs into
	Instruments []Instrument

	Minutes    bool // Capital.com's own candles of each minute are kept, with the volume it gives them
	DayFiles   bool // each finished day of bars is written to a file, for the backtests
	QuoteFiles bool // every quote is, for when the price went where inside its ten seconds

	// How many months of bars are kept, and how many days of each kind of file; every one of them at 0.
	MonthsKept, DayFilesKept, QuoteFilesKept int

	// AlertAfter is how long nothing may be recorded while the market is open before Telegram is told.
	AlertAfter time.Duration
	// Folder is where the history of prices is, for the files.
	Folder string
}

// Mistake is what is wrong with a setting, said as the console says it.
type Mistake string

func (m Mistake) Error() string { return string(m) }

// ReadSettings reads them in the configuration. Its error is the first Mistake there, with which the feed stays idle; any
// other is that of a configuration no service was meant to be given, with which it does not start.
func ReadSettings(c *config.Config) (Settings, error) {
	given := c.Value(Section)
	section, is := given.(*pyjson.Object)
	if !is && pyjson.Truthy(given) {
		return Settings{}, Mistake("Config field '" + Section + "' must be an object")
	}
	r := reader{section: section}
	environment := Demo
	if section.Has("environment") {
		environment = r.environment(section.Get("environment"))
	}
	persistant, err := partOf(c.Section("admin"), "persistant")
	r.wrong = cmp.Or(r.wrong, err)
	folder, _ := persistant.Get("price_history_path").(string)

	// In the order they are checked in.
	const years = 1_000_000_000 // of seconds: what a duration can hold
	s := Settings{
		Environment:    environment,
		Enabled:        r.flag("enabled", false),
		Instruments:    r.instruments(),
		Minutes:        r.flag("minute_volume", true),
		DayFiles:       r.flag("day_files", true),
		MonthsKept:     min(r.whole("retention_months", 0, 0), 12*2000), // as far back as a date goes
		DayFilesKept:   r.days("day_files_retention_days"),
		QuoteFiles:     r.flag("quote_files", true),
		QuoteFilesKept: r.days("quote_files_retention_days"),
		AlertAfter:     time.Duration(min(r.whole("alert_after_seconds", 300, 30), years)) * time.Second,
		Folder:         cmp.Or(folder, defaultFolder),
	}
	return s, r.wrong
}

// Epics are the instruments recorded, by the names Capital.com gives them.
func (s Settings) Epics() []string {
	epics := make([]string, len(s.Instruments))
	for i, one := range s.Instruments {
		epics[i] = one.Epic
	}
	return epics
}

// reader reads the feed's section, and keeps the first mistake it finds there.
type reader struct {
	section *pyjson.Object
	wrong   error
}

func (r *reader) refuse(key, why string) {
	r.wrong = cmp.Or(r.wrong, error(Mistake(fmt.Sprintf("Config field '%s.%s' %s", Section, key, why))))
}

func (r *reader) environment(given any) string {
	switch given.(type) {
	case []any, *pyjson.Object:
		kind := pyjson.TypeName(given)
		r.wrong = cmp.Or(r.wrong, fmt.Errorf("cannot use '%s' as a dict key (unhashable type: '%s')", kind, kind))
	}
	environment, _ := given.(string)
	if !slices.Contains(Environments, environment) {
		r.refuse("environment", "must be one of "+strings.Join(Environments, ", "))
	}
	return environment
}

func (r *reader) flag(key string, usual bool) bool {
	if !r.section.Has(key) {
		return usual
	}
	on, is := r.section.Get(key).(bool)
	if !is {
		r.refuse(key, "must be true or false")
	}
	return on
}

func (r *reader) whole(key string, usual, least int) int {
	if !r.section.Has(key) {
		return usual
	}
	number, is := pyjson.Whole(r.section.Get(key))
	if !is || number < int64(least) {
		r.refuse(key, fmt.Sprintf("must be a whole number of at least %d", least))
	}
	return int(number)
}

func (r *reader) days(key string) int {
	days := r.whole(key, 0, 0)
	if days > mostDaysKept {
		r.refuse(key, fmt.Sprintf("must be at most %d", mostDaysKept))
	}
	return days
}

func (r *reader) instruments() []Instrument {
	const key = "instruments"
	if !r.section.Has(key) {
		return []Instrument{{Epic: "US100", Label: "us100"}}
	}
	entries, _ := r.section.Get(key).([]any)
	if len(entries) == 0 {
		r.refuse(key, "must be a list of at least one instrument")
	}
	if len(entries) > mostInstruments {
		r.refuse(key, fmt.Sprintf("holds more than %d instruments, Capital.com's limit", mostInstruments))
	}
	var instruments []Instrument
	for i, entry := range entries {
		one, why := instrumentOf(entry, instruments)
		if why != "" {
			r.wrong = cmp.Or(r.wrong, error(Mistake(fmt.Sprintf("Config field '%s.%s[%d]'%s", Section, key, i, why))))
			break
		}
		instruments = append(instruments, one)
	}
	return instruments
}

// instrumentOf reads one, which must differ from those before it, or says why it is refused.
func instrumentOf(entry any, before []Instrument) (one Instrument, why string) {
	named, is := entry.(*pyjson.Object)
	if !is {
		return one, " must be an object with epic and label"
	}
	one.Epic, _ = named.Get("epic").(string)
	one.Label, _ = named.Get("label").(string)
	switch {
	case !IsEpic(one.Epic):
		return one, " needs an 'epic', Capital.com's name of the instrument (e.g. US100)"
	case !IsLabel(one.Label):
		return one, " needs a 'label': up to 32 lower-case letters, digits, '-' or '_' (e.g. us100)"
	}
	for _, other := range before {
		if one.Epic == other.Epic {
			return one, ": " + one.Epic + " is listed twice"
		}
	}
	for _, other := range before {
		if one.Label == other.Label {
			return one, ": two instruments are labelled " + pytext.Repr(one.Label)
		}
	}
	return one, ""
}
