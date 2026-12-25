package admin

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/admin/endpoint"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/history"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/pytime"
)

// Settings are the console's own, of the configuration's section "admin", but for those that a part of it reads itself.
type Settings struct {
	Listen     string
	ConfigPath string
	Logs       string // the folder of the services' logs
	Zone       *time.Location

	Password, FormerTokens     string // files
	Scripts, Agent             string // folders of the console's own
	Backtests, Prices, Backups string // folders it shares with others

	Idle, Session time.Duration
	Proxies       []string // whose X-Forwarded-For is believed

	// The backtests asked from the pages: how many at once, how many may wait, the longest one, and how many megabytes of the
	// Pine runner's answers are kept for those asked again.
	Workers, Queued, Longest, AnswersKept int

	Endpoint endpoint.Limits // what Claude may use of the server
	AI       agent.Settings

	Secure, ActionsOn, EditingOn, BacktestsOn, EndpointOn, LuxAlgoOn bool
}

// SettingsFrom reads them.
func SettingsFrom(c *config.Config) (*Settings, error) {
	written := c.Value("admin")
	if _, is := written.(*pyjson.Object); !is && c.Holds("admin") {
		return nil, &config.Crash{Kind: "AttributeError", Said: "'" + pyjson.TypeName(written) + "' object has no attribute 'get'"}
	}
	zone, err := pytime.Zone(cmp.Or(c.Text("trade.config.general.timezone", ""), "Europe/Paris"))
	if err != nil {
		return nil, err
	}
	kept := func(name, usual string) string { return c.Text("admin.persistant."+name, usual) }
	s := &Settings{
		Listen:       net.JoinHostPort(c.Text("admin.api_host", "0.0.0.0"), strconv.Itoa(c.Whole("admin.api_port", 8082))),
		ConfigPath:   c.Path,
		Logs:         c.Text("logging.persistant.log_path", ""),
		Zone:         zone,
		Password:     kept("credentials_path", "/app/var/lib/admin/credentials.json"),
		Scripts:      kept("ta_path", "/app/var/lib/admin/ta"),
		Agent:        kept("agent_path", "/app/var/lib/admin/agent"),
		FormerTokens: kept("mcp_tokens_path", "/app/var/lib/admin/mcp_tokens.json"),
		Backtests:    kept("backtests_path", "/app/var/lib/backtests"),
		Prices:       kept("price_history_path", history.Folder),
		Backups:      kept("backups_path", "/app/var/lib/backups"),
		Idle:         time.Duration(c.Whole("admin.session_idle_minutes", 60)) * time.Minute,
		Session:      time.Duration(c.Whole("admin.session_max_age_minutes", 720)) * time.Minute,
		Secure:       c.On("admin.cookie_secure", true),
		ActionsOn:    c.On("admin.actions_enabled", true),
		EditingOn:    c.On("admin.config_edit_enabled", true),
		BacktestsOn:  c.On("admin.backtests_enabled", true),
	}
	own := c.Section("admin")
	if s.EndpointOn, err = strictly(own, "mcp_enabled"); err != nil {
		return nil, err
	}
	if s.LuxAlgoOn, err = strictly(own, "luxalgo_enabled"); err != nil {
		return nil, err
	}
	for _, one := range []struct {
		name  string
		into  *int
		usual int
	}{
		{"backtests_workers", &s.Workers, 1},
		{"backtests_max_queued", &s.Queued, 10},
		{"backtests_max_period_days", &s.Longest, 365},
		{"backtests_signal_cache_mb", &s.AnswersKept, 1024},
	} {
		if *one.into, err = wholeOf(own, one.name, one.usual); err != nil {
			return nil, err
		}
	}
	s.Proxies = []string{"traefik"} // the container in front of the console
	if own.Has("trusted_proxy_hosts") {
		if s.Proxies, err = hostsOf(own.Get("trusted_proxy_hosts")); err != nil {
			return nil, err
		}
	}
	if s.Endpoint, err = endpoint.LimitsFrom(c.Value("admin.mcp")); err != nil {
		return nil, err
	}
	if s.AI, err = agent.SettingsFrom(c.Value("admin.ai_agent")); err != nil {
		return nil, err
	}
	return s, nil
}

// wholeOf reads a number as Python's int() does: a text that is one, and a number cut at its point.
func wholeOf(section *pyjson.Object, key string, usual int) (int, error) {
	if !section.Has(key) {
		return usual, nil
	}
	switch given := section.Get(key).(type) {
	case string:
		number, err := strconv.Atoi(pytext.Strip(given))
		if err != nil {
			return 0, errors.New("invalid literal for int() with base 10: " + pytext.Repr(given))
		}
		return number, nil
	default:
		number, is := pyjson.Real(given)
		if !is {
			return 0, &config.Crash{Kind: "TypeError", Said: fmt.Sprintf(
				"int() argument must be a string, a bytes-like object or a real number, not '%s'", pyjson.TypeName(given))}
		}
		return int(number), nil
	}
}

// strictly reads a switch that opens something: off unless asked for, and nothing else than a switch.
func strictly(section *pyjson.Object, name string) (bool, error) {
	if !section.Has(name) {
		return false, nil
	}
	if set, is := section.Get(name).(bool); is {
		return set, nil
	}
	return false, fmt.Errorf("Config field 'admin.%s' must be true or false", name) //nolint:staticcheck // the sentence of the Python
}

func hostsOf(set any) ([]string, error) {
	switch set := set.(type) {
	case string:
		return []string{set}, nil
	case []any:
		hosts := make([]string, len(set))
		for i, one := range set {
			host, is := one.(string)
			if !is {
				return nil, errHosts
			}
			hosts[i] = host
		}
		return hosts, nil
	}
	return nil, errHosts
}

var errHosts = errors.New("Config field 'admin.trusted_proxy_hosts' must be a list of host names or addresses") //nolint:staticcheck // the sentence of the Python

// Folder is where the console keeps what is its own.
func (s *Settings) Folder() string { return filepath.Dir(filepath.Clean(s.Agent)) }
