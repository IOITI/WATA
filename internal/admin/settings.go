package admin

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pytime"
)

// Settings are the console's own, of the configuration's section "admin", but for those that a part of it reads itself.
type Settings struct {
	Listen     string
	ConfigPath string
	Logs       string // the folder of the services' logs
	Zone       *time.Location

	// Files is the console's folder: its password, its scripts, the agent's conversations.
	Password, Scripts, Agent, FormerTokens string
	Backtests, Prices, Backups             string // folders shared with others

	Idle, Session time.Duration
	Proxies       []string // whose X-Forwarded-For is believed

	Secure, ActionsOn, EditingOn, BacktestsOn, EndpointOn, LuxAlgoOn bool
}

// SettingsFrom reads them. path is where the configuration was read.
func SettingsFrom(c *config.Config, path string) (*Settings, error) {
	zone, err := pytime.Zone(c.Text("trade.config.general.timezone", "Europe/Paris"))
	if err != nil {
		return nil, err
	}
	kept := func(name, usual string) string { return c.Text("admin.persistant."+name, usual) }
	s := &Settings{
		Listen:       net.JoinHostPort(c.Text("admin.api_host", "0.0.0.0"), strconv.Itoa(c.Whole("admin.api_port", 8082))),
		ConfigPath:   path,
		Logs:         c.Text("logging.persistant.log_path", ""),
		Zone:         zone,
		Password:     kept("credentials_path", "/app/var/lib/admin/credentials.json"),
		Scripts:      kept("ta_path", "/app/var/lib/admin/ta"),
		Agent:        kept("agent_path", "/app/var/lib/admin/agent"),
		FormerTokens: kept("mcp_tokens_path", "/app/var/lib/admin/mcp_tokens.json"),
		Backtests:    kept("backtests_path", "/app/var/lib/backtests"),
		Prices:       kept("price_history_path", "/app/var/lib/price_history"),
		Backups:      kept("backups_path", "/app/var/lib/backups"),
		Idle:         time.Duration(c.Whole("admin.session_idle_minutes", 60)) * time.Minute,
		Session:      time.Duration(c.Whole("admin.session_max_age_minutes", 720)) * time.Minute,
		Secure:       c.On("admin.cookie_secure", true),
		ActionsOn:    c.On("admin.actions_enabled", true),
		EditingOn:    c.On("admin.config_edit_enabled", true),
		BacktestsOn:  c.On("admin.backtests_enabled", true),
	}
	if s.EndpointOn, err = strictly(c, "admin.mcp_enabled"); err != nil {
		return nil, err
	}
	if s.LuxAlgoOn, err = strictly(c, "admin.luxalgo_enabled"); err != nil {
		return nil, err
	}
	if s.Proxies, err = hostsOf(c.Value("admin.trusted_proxy_hosts")); err != nil {
		return nil, err
	}
	return s, nil
}

// strictly reads a switch that opens something: off unless asked for, and nothing else than a switch.
func strictly(c *config.Config, path string) (bool, error) {
	switch set := c.Value(path).(type) {
	case nil:
		return false, nil
	case bool:
		return set, nil
	}
	return false, fmt.Errorf("Config field '%s' must be true or false", path) //nolint:staticcheck // the sentence of the Python
}

func hostsOf(set any) ([]string, error) {
	switch set := set.(type) {
	case nil:
		return []string{"traefik"}, nil // the container in front of the console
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
