package editor

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pynum"
)

// mask is what a secret is shown as.
const mask = "********"

// secretPaths are where the configuration keeps secrets, whatever is there.
var secretPaths = []string{
	"authentication.saxo.app_config_object.AppKey", "authentication.saxo.app_config_object.AppSecret", "webserver.app_secret",
	"rabbitmq.authentication.password", "postgresql.dsn", "telegram.bot_token",
}

var (
	// aSecret is the name of a key that holds one whatever its section, so that one added to the configuration later is hidden
	// without being listed above…
	aSecret = regexp.MustCompile(`(?i)secret|password|passwd|token|dsn|api_?key|appkey`)
	// …unless it only says where something is.
	aPlace = regexp.MustCompile(`(?i)(_path|_file|_url|endpoint)\n?$`)
)

// editable are the parts of the configuration that the page may change. The console's switches, the proxies it believes, its
// address and its folders stay the server's: the page they restrict must not be able to undo them.
var editable = []string{
	"trade.rules", "trade.config", "reporting", "logging.level", "admin.session_idle_minutes", "admin.session_max_age_minutes",
	"admin.backtests_enabled", "admin.backtests_max_queued", "admin.backtests_max_period_days", "admin.backtests_signal_cache_mb",
	"admin.mcp_enabled", "admin.mcp", "admin.ai_agent", "admin.luxalgo_enabled",
}

// protected are inside those parts, but say where the services connect and listen. Whoever could change them could point the
// trader at another server, which would then be given the web server's token, feed it signals and choose what it buys. They
// are changed on the server alone.
var protected = []string{
	"trade.config.signal_polling.service_url", "trade.config.watchlist_manager.service_url", "trade.config.watchlist_manager.api_host",
	"trade.config.watchlist_manager.api_port",
}

// at is what is at a path, and whether something is.
func at(node any, path string) (any, bool) {
	for key := range strings.SplitSeq(path, ".") {
		object, is := node.(*pyjson.Object)
		if !is || !object.Has(key) {
			return nil, false
		}
		node = object.Get(key)
	}
	return node, true
}

// put sets what is at a path, and makes what leads there.
func put(config *pyjson.Object, path string, value any) error {
	keys := strings.Split(path, ".")
	last := len(keys) - 1
	for i, key := range keys[:last] {
		if !config.Has(key) {
			config.Set(key, &pyjson.Object{})
		}
		inside, is := config.Get(key).(*pyjson.Object)
		if !is || inside == nil {
			return fmt.Errorf("%s is no object", strings.Join(keys[:i+1], "."))
		}
		config = inside
	}
	config.Set(keys[last], value)
	return nil
}

func remove(config *pyjson.Object, path string) {
	above, last, key := config, strings.LastIndexByte(path, '.'), path
	if last >= 0 {
		inside, _ := at(config, path[:last])
		above, _ = inside.(*pyjson.Object)
		key = path[last+1:]
	}
	if above != nil {
		above.Delete(key)
	}
}

// Protected are the paths of the keys that say where a service connects, which no page may change nor be given to keep.
func Protected() []string { return slices.Clone(protected) }

// Masked is a configuration, or a part of it, without its secrets.
func Masked(node any) any { return masked(node, "") }

func masked(node any, path string) any {
	switch node := node.(type) {
	case *pyjson.Object:
		if node == nil {
			return nil
		}
		shown := &pyjson.Object{}
		for key, value := range node.All() {
			inside := key
			if path != "" {
				inside = path + "." + key
			}
			// A number or a switch under such a name is a setting about the secret, not the secret.
			text, is := value.(string)
			if slices.Contains(secretPaths, inside) || is && text != "" && aSecret.MatchString(key) && !aPlace.MatchString(key) {
				shown.Set(key, mask)
			} else {
				shown.Set(key, masked(value, inside))
			}
		}
		return shown
	case []any:
		shown := make([]any, len(node))
		for i, one := range node {
			shown[i] = masked(one, path+"[]")
		}
		return shown
	}
	return node
}

// unmasked is what a browser sent with each mask replaced by what it stood for: a value shown masked comes back as the mask,
// and must be written as what it was.
func unmasked(node, kept any, path string) (any, error) {
	switch node := node.(type) {
	case string:
		if node != mask {
			return node, nil
		}
		switch kept.(type) {
		case nil, *pyjson.Object, []any:
			return nil, refuse.Invalidf("'%s' was sent masked but has no value on the server to keep", path)
		}
		return kept, nil
	case *pyjson.Object:
		reference, _ := kept.(*pyjson.Object)
		whole := &pyjson.Object{}
		for key, value := range node.All() {
			inside := key
			if path != "" {
				inside = path + "." + key
			}
			value, err := unmasked(value, reference.Get(key), inside)
			if err != nil {
				return nil, err
			}
			whole.Set(key, value)
		}
		return whole, nil
	case []any:
		reference, _ := kept.([]any)
		whole := make([]any, len(node))
		for i, value := range node {
			var before any
			if i < len(reference) {
				before = reference[i]
			}
			value, err := unmasked(value, before, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return nil, err
			}
			whole[i] = value
		}
		return whole, nil
	}
	return node, nil
}

// aligned gives whole numbers back the point they have in the file. A browser cannot tell 25.0 from 25, so that every number
// without decimals comes back whole: the checks want a point in some fields, and the file should not change where the operator
// changed nothing.
func aligned(sent, kept any) any {
	switch value := sent.(type) {
	case *pyjson.Object:
		reference, is := kept.(*pyjson.Object)
		if !is {
			return sent
		}
		whole := &pyjson.Object{}
		for key, one := range value.All() {
			whole.Set(key, aligned(one, reference.Get(key)))
		}
		return whole
	case []any:
		reference, is := kept.([]any)
		if !is {
			return sent
		}
		whole := make([]any, len(value))
		for i, one := range value {
			var before any
			if i < len(reference) {
				before = reference[i]
			}
			if rule, is := one.(*pyjson.Object); is {
				if same := ofType(reference, rule.Get("rule_type")); same != nil {
					before = same
				}
			}
			whole[i] = aligned(one, before)
		}
		return whole
	}
	if _, point := kept.(float64); point {
		return pointed(sent)
	}
	return sent
}

// pointed is a whole number with a point, and any other value as it is.
func pointed(value any) any {
	if _, is := value.(bool); !is && pyjson.IsInt(value) {
		number, _ := pyjson.Number(value)
		return number
	}
	return value
}

// ofType finds a rule by its type rather than its place, for it is harmless to put them in another order. nil when none is of
// it.
func ofType(rules []any, kind any) any {
	for _, one := range slices.Backward(rules) {
		if rule, is := one.(*pyjson.Object); is && rule.Has("rule_type") && pyjson.Equal(rule.Get("rule_type"), kind) {
			return one
		}
	}
	return nil
}

// theDaysNumbers are those the checks want with a point even in a rule that the file does not have.
var theDaysNumbers = []string{"percent_profit_wanted_per_days", "dont_enter_trade_if_day_profit_is_more_than", "max_day_loss_percent"}

func pointTheDays(config *pyjson.Object) {
	found, _ := at(config, "trade.rules")
	list, _ := found.([]any)
	for _, one := range list {
		rule, _ := one.(*pyjson.Object)
		settings, _ := rule.Get("rule_config").(*pyjson.Object)
		if rule.Get("rule_type") != "day_trading" || settings == nil {
			continue
		}
		for _, name := range theDaysNumbers {
			if settings.Has(name) {
				settings.Set(name, pointed(settings.Get(name)))
			}
		}
	}
}

// merge puts the editable parts of what was sent in a configuration, which is read a second time to be compared with. The
// protected settings inside them always end as they are in the file: a change of one is refused, or left out in silence when an
// older version is put back, whose values for them may simply be older.
func merge(config, file, sent *pyjson.Object, puttingBack bool) error {
	for _, path := range editable {
		value, given := at(sent, path)
		if !given {
			continue
		}
		kept, _ := at(file, path)
		value, err := unmasked(value, kept, path)
		if err != nil {
			return err
		}
		if err := put(config, path, aligned(value, kept)); err != nil {
			return err
		}
	}
	for _, path := range protected {
		kept, there := at(file, path)
		now, is := at(config, path)
		if is == there && (!there || pyjson.Equal(now, kept)) {
			continue
		}
		if !puttingBack {
			return refuse.Invalidf("'%s' can only be changed on the server, not from this interface", path)
		}
		if !there {
			remove(config, path)
		} else if err := put(config, path, kept); err != nil {
			return err
		}
	}
	pointTheDays(config)
	return nil
}

// checkOwn holds the console's own limits that the page may change to the catalog's bounds: the console reads them at its
// start without looking at all of them, and a wrong one would stop it there. Those of Claude's endpoint and of the AI agent
// are checked whole, by themselves.
func checkOwn(c *config.Config) error {
	for _, param := range catalog.Params() {
		path := param.Path
		if !strings.HasPrefix(path, "admin.") || strings.HasPrefix(path, "admin.mcp.") || strings.HasPrefix(path, "admin.ai_agent.") ||
			param.Access != catalog.Editable {
			continue
		}
		above, last, _ := strings.Cut(path, ".")
		if !c.Section(above).Has(last) {
			continue
		}
		value := c.Value(path)
		if param.Kind == "bool" {
			if _, is := value.(bool); !is {
				return fmt.Errorf("Config field '%s' must be true or false", path) //nolint:staticcheck // the sentence of the Python
			}
			continue
		}
		least, most, _ := param.Bounds()
		if number, is := pyjson.Whole(value); !is || float64(number) < least || float64(number) > most {
			return fmt.Errorf("Config field '%s' must be a whole number from %s to %s", path, pynum.General(least, 6), pynum.General(most, 6)) //nolint:staticcheck // the sentence of the Python
		}
	}
	return nil
}
