package history

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// recorderSection is where the settings of the price recorder are in the configuration.
const recorderSection = "trade.config.price_recorder"

// Extra is an instrument recorded besides the turbos: the one quoted for an index, for instance.
type Extra struct {
	Label, AssetType string
	UIC              int64
}

// Recorder is what the price recorder records, and when. It is checked by the recorder itself and by the console, and by no
// other service: a mistake in it must not keep the trader from starting.
type Recorder struct {
	On            bool
	RefreshEvery  time.Duration // of the turbos followed
	Most          int           // instruments followed at once
	RefreshRate   int           // of Saxo's quotes, in ms
	Extras        []Extra
	MonthsKept    int // every one of them at 0
	AlertAfter    time.Duration
	RecordsVolume bool // what Saxo counts as traded on each, too
	Zone          *time.Location
	hours         *time.Location // the trading hours are written in: the zone of WATA unless said
	starts, ends  int64
	always        bool // no trading hours are set
	closed        []any
}

// RecorderFrom reads it. Its error is the first thing wrong there.
func RecorderFrom(c *config.Config) (*Recorder, error) {
	given := c.Value(recorderSection)
	section, is := given.(*pyjson.Object)
	if !is && pyjson.Truthy(given) {
		return nil, errors.New("Config field '" + recorderSection + "' must be an object") //nolint:staticcheck // the sentence of the Python
	}
	r := &Recorder{}
	for _, one := range []struct {
		name string
		into *bool
	}{{"enabled", &r.On}, {"record_volume", &r.RecordsVolume}} {
		if on, is := section.Get(one.name).(bool); is {
			*one.into = on
		} else if section.Has(one.name) {
			return nil, fmt.Errorf("Config field '%s.%s' must be true or false", recorderSection, one.name) //nolint:staticcheck // the sentence of the Python
		}
	}
	var wrong error
	whole := func(name string, usual, least int64) int64 {
		if !section.Has(name) {
			return usual
		}
		number, is := pyjson.Whole(section.Get(name))
		if (!is || number < least) && wrong == nil {
			wrong = fmt.Errorf("Config field '%s.%s' must be a whole number of at least %d", recorderSection, name, least) //nolint:staticcheck // the sentence of the Python
		}
		return number
	}
	const years = 1_000_000_000 // of seconds: what a duration can hold
	r.RefreshEvery = time.Duration(min(whole("refresh_interval_seconds", 300, 30), years)) * time.Second
	r.Most = int(whole("max_instruments", 150, 1))
	r.RefreshRate = int(whole("refresh_rate_ms", 1000, 100))
	if wrong == nil {
		r.Extras, wrong = extrasOf(section)
	}
	r.MonthsKept = int(min(whole("retention_months", 0, 0), 12*2000)) // as far back as a date goes
	r.AlertAfter = time.Duration(min(whole("alert_after_seconds", 300, 30), years)) * time.Second
	if wrong != nil {
		return nil, wrong
	}
	return r, r.readHours(c)
}

func extrasOf(section *pyjson.Object) ([]Extra, error) {
	if !section.Has("instruments") {
		return nil, nil
	}
	entries, is := section.Get("instruments").([]any)
	if !is {
		return nil, errors.New("Config field '" + recorderSection + ".instruments' must be a list") //nolint:staticcheck // the sentence of the Python
	}
	var extras []Extra
	for i, one := range entries {
		refused := func(why string) ([]Extra, error) {
			return nil, fmt.Errorf("Config field '%s.instruments[%d]' %s", recorderSection, i, why) //nolint:staticcheck // the sentence of the Python
		}
		entry, is := one.(*pyjson.Object)
		if !is {
			return refused("must be an object with label, uic and asset_type")
		}
		label, _ := entry.Get("label").(string)
		uic, numbered := pyjson.Whole(entry.Get("uic"))
		kind, _ := entry.Get("asset_type").(string)
		switch {
		case label == "":
			return refused("needs a 'label' (text)")
		case !numbered:
			return refused("needs a 'uic' (whole number)")
		case kind == "":
			return refused("needs an 'asset_type' (text, e.g. CfdOnIndex)")
		}
		extras = append(extras, Extra{label, kind, uic})
	}
	return extras, nil
}

// readHours reads when the turbos are expected to quote: outside of it, silence is no incident.
func (r *Recorder) readHours(c *config.Config) (err error) {
	hours := c.Rule("market_hours")
	name := c.Text("trade.config.general.timezone", "Europe/Paris")
	if r.Zone, err = pytime.Zone(name); err != nil {
		return err
	}
	r.hours = r.Zone
	if other := hours.Get("timezone"); pyjson.Truthy(other) {
		if r.hours, err = pytime.Zone(pytext.Str(other)); err != nil {
			return err
		}
	}
	starts, from := pyjson.Whole(hours.Get("trading_start_hour"))
	ends, to := pyjson.Whole(hours.Get("trading_end_hour"))
	r.starts, r.ends, r.always = starts, ends, !from || !to
	r.closed, _ = c.Rule("market_closed_dates").Get("market_closed_dates").([]any)
	return nil
}

// TradingAt says whether the turbos should be quoted at a moment: on a weekday that is no closed date, in the trading hours
// of the configuration.
func (r *Recorder) TradingAt(now time.Time) bool {
	local := now.In(r.hours)
	if day := local.Weekday(); day == time.Saturday || day == time.Sunday {
		return false
	}
	if slices.Contains(r.closed, any(local.Format("02/01/2006"))) {
		return false
	}
	return r.always || r.starts <= int64(local.Hour()) && int64(local.Hour()) < r.ends
}
