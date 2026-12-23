package pine

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/pytext"
)

const engineSection = "trade.config.ta_engine"

// Where the Technical Analysis folder is in the engine's container, and the Node its image has. They are no settings: the
// configuration can be changed from the admin, and whoever changed these would choose what the engine reads and starts.
const (
	EngineFolder = "/app/var/lib/ta"
	Node         = "node"
)

const webServer = "http://web_server1:80"

// EngineSettings are the TA engine's (trade.config.ta_engine). The engine checks them itself: a mistake there must not
// keep the trader from starting.
type EngineSettings struct {
	Enabled bool
	// HistoryDays are the days of bars a rule's run begins with, before the last restart.
	HistoryDays int
	// RestartTime is when every rule starts again, HH:MM in UTC: best while the market is closed.
	RestartTime string
	// MaxSignalAge is how long after its bar closed a signal is still sent. Older, it is only journaled.
	MaxSignalAge time.Duration
	// StaleFeed is how long the feed may have recorded nothing before no signal is sent.
	StaleFeed time.Duration
	// RunTimeout ends a run, and its runner with it.
	RunTimeout time.Duration
	// The memory of the runner of the live rules, and of the one of the shadow rules, in MB.
	RunnerMemory, ShadowRunnerMemory int
	// ShadowTime is what the shadow rules may take of each tick, after the live ones.
	ShadowTime time.Duration
	// WebServer is the address of the web server that takes the signals.
	WebServer      string
	RequestTimeout time.Duration
	// MonitoringDays is how long the engine keeps what it measures of itself.
	MonitoringDays int
}

// DefaultEngineSettings are those of a configuration that says nothing: the engine is off.
func DefaultEngineSettings() EngineSettings {
	return EngineSettings{
		HistoryDays: 1, RestartTime: "21:15",
		MaxSignalAge: time.Minute, StaleFeed: 90 * time.Second, RunTimeout: 30 * time.Second,
		RunnerMemory: 512, ShadowRunnerMemory: 256, ShadowTime: 5 * time.Second,
		WebServer: webServer, RequestTimeout: 3 * time.Second,
		MonitoringDays: 7,
	}
}

// ReadEngineSettings reads the engine's section of the configuration. When the engine could not run with it, they are the
// default ones, with the refusal: a backtest goes on with those.
func ReadEngineSettings(config interface{ Value(path string) any }) (EngineSettings, error) {
	settings := DefaultEngineSettings()
	given := config.Value(engineSection)
	object, is := given.(*pyjson.Object)
	if pyjson.Truthy(given) && !is {
		return settings, fmt.Errorf("Config field '%s' must be an object", engineSection)
	}
	section := section{object: object}
	settings.RestartTime = section.clock("restart_time", settings.RestartTime)
	settings.WebServer = webServerOf(config.Value("trade.config.signal_polling"))
	settings.Enabled = section.on("enabled", settings.Enabled)
	settings.HistoryDays = section.whole("history_days", settings.HistoryDays, 0, MaxHistoryDays)
	settings.MaxSignalAge = section.seconds("max_signal_age_seconds", settings.MaxSignalAge, 5, 3600)
	settings.StaleFeed = section.seconds("stale_feed_seconds", settings.StaleFeed, 20, 3600)
	settings.RunTimeout = section.seconds("run_timeout_seconds", settings.RunTimeout, 5, 600)
	settings.RunnerMemory = section.whole("runner_memory_mb", settings.RunnerMemory, 128, 4096)
	settings.ShadowRunnerMemory = section.whole("shadow_runner_memory_mb", settings.ShadowRunnerMemory, 128, 4096)
	settings.ShadowTime = section.seconds("shadow_seconds_per_tick", settings.ShadowTime, 1, 8)
	settings.RequestTimeout = section.seconds("request_timeout_seconds", settings.RequestTimeout, 1, 30)
	settings.MonitoringDays = section.whole("monitoring_days", settings.MonitoringDays, 1, 30)
	if section.refusal != nil {
		return DefaultEngineSettings(), section.refusal
	}
	return settings, nil
}

func webServerOf(polling any) string {
	address := webServer
	if object, is := polling.(*pyjson.Object); is && object.Has("service_url") {
		address = pytext.Str(object.Get("service_url"))
	}
	return strings.TrimRight(address, "/")
}

// section reads the settings of an object of the configuration one after the other, and keeps the first refusal.
type section struct {
	object  *pyjson.Object
	refusal error
}

func (s *section) refuse(key, why string) {
	if s.refusal == nil {
		s.refusal = fmt.Errorf("Config field '%s.%s' must be %s", engineSection, key, why)
	}
}

func (s *section) on(key string, fallback bool) bool {
	if !s.object.Has(key) {
		return fallback
	}
	on, is := s.object.Get(key).(bool)
	if !is {
		s.refuse(key, "true or false")
	}
	return on
}

func (s *section) whole(key string, fallback, least, most int) int {
	if !s.object.Has(key) {
		return fallback
	}
	value, is := pyjson.Whole(s.object.Get(key))
	if !is || value < int64(least) || value > int64(most) {
		s.refuse(key, fmt.Sprintf("a whole number from %d to %d", least, most))
		return fallback
	}
	return int(value)
}

func (s *section) seconds(key string, fallback time.Duration, least, most int) time.Duration {
	return time.Duration(s.whole(key, int(fallback/time.Second), least, most)) * time.Second
}

func (s *section) clock(key, fallback string) string {
	if !s.object.Has(key) {
		return fallback
	}
	text, _ := s.object.Get(key).(string)
	text = pytext.Strip(text)
	if text == "" {
		s.refuse(key, "a text")
	} else if !isClock(text) {
		s.refuse(key, "a time of day, HH:MM (UTC)")
	}
	return text
}

// isClock says whether a text is a time of day, HH:MM.
func isClock(text string) bool {
	if len(text) != len("21:15") || text[2] != ':' {
		return false
	}
	hour, hourErr := strconv.ParseUint(text[:2], 10, 8)
	minute, minuteErr := strconv.ParseUint(text[3:], 10, 8)
	return errors.Join(hourErr, minuteErr) == nil && hour < 24 && minute < 60
}

// RestartMinute is a restart time, HH:MM in UTC, in minutes after midnight. It is read as Python reads it, by the places of
// its characters alone: 2115 is 21:05, and 21:60 is 22:00. The configuration's is checked before; one typed by hand is not.
func RestartMinute(clock string) (int, error) {
	characters := []rune(clock)
	hours, err := integer(characters[:min(2, len(characters))])
	if err != nil {
		return 0, err
	}
	minutes, err := integer(characters[min(3, len(characters)):min(5, len(characters))])
	if err != nil {
		return 0, err
	}
	minute := hours*60 + minutes
	if hour := pynum.FloorDivInt(int64(minute), 60); hour < 0 || hour > 23 {
		return 0, fmt.Errorf("hour must be in 0..23, not %d", hour)
	}
	return minute, nil
}

// integer reads a few characters as Python's int() does: figures of any script, a sign before them, spaces around.
func integer(characters []rune) (int, error) {
	number, sign := strings.TrimSpace(string(characters)), 1
	if rest, negative := strings.CutPrefix(number, "-"); negative {
		number, sign = rest, -1
	} else {
		number = strings.TrimPrefix(number, "+")
	}
	if !isFigures(number) {
		return 0, fmt.Errorf("invalid literal for int() with base 10: %s", pytext.Repr(string(characters)))
	}
	value, err := strconv.Atoi(figures(number))
	return sign * value, err
}
