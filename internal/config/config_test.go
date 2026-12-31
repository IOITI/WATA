package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/reference"
)

const repository = "../../"

func read(t *testing.T, name string) *pyjson.Object {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(repository, name))
	if err != nil {
		t.Fatal(err)
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		t.Fatal(err)
	}
	return value.(*pyjson.Object)
}

// change puts a value at a path, a list's members by their number, or takes it away when there is no text.
func change(t *testing.T, data *pyjson.Object, path string, text *string) {
	t.Helper()
	var value any
	if text != nil {
		var err error
		if value, err = pyjson.UnmarshalString(*text); err != nil {
			t.Fatal(err)
		}
	}
	keys := strings.Split(path, ".")
	var at any = data
	for i, key := range keys {
		last := i == len(keys)-1
		switch node := at.(type) {
		case []any:
			n, err := strconv.Atoi(key)
			if err != nil {
				t.Fatal(err)
			}
			if last {
				node[n] = value
			}
			at = node[n]
		case *pyjson.Object:
			switch {
			case last && text == nil:
				node.Delete(key)
			case last:
				node.Set(key, value)
			case !node.Has(key):
				node.Set(key, &pyjson.Object{})
			}
			at = node.Get(key)
		}
	}
}

func TestAConfigurationIsRefusedInPythonsWords(t *testing.T) {
	type question struct {
		Base     string       `json:"base"`
		Changes  [][2]*string `json:"changes"`
		Error    string       `json:"error"`
		Refused  bool         `json:"refused"`
		Timezone string       `json:"timezone"`
		Format   string       `json:"format"`
	}
	reference.Each(t, "refusals", func(c question) error {
		data := read(t, c.Base)
		asked := c.Base
		for _, one := range c.Changes {
			change(t, data, *one[0], one[1])
			if one[1] == nil {
				asked += fmt.Sprintf(", without %s", *one[0])
			} else {
				asked += fmt.Sprintf(", %s = %s", *one[0], *one[1])
			}
		}
		config, err := New(data)
		switch {
		case c.Error != "":
			if err == nil || err.Error() != c.Error {
				return reference.Different(asked, err, c.Error)
			}
		case c.Refused:
			if err == nil {
				return reference.Different(asked, "nothing wrong", "it cannot be looked at")
			}
		case err != nil:
			return reference.Different(asked, err, "nothing wrong")
		default:
			if zone := pytext.Str(config.Value("trade.config.general.timezone")); zone != c.Timezone {
				return reference.Different(asked+": the timezone", zone, c.Timezone)
			}
			if format := pytext.Str(config.Value("logging.format")); format != c.Format {
				return reference.Different(asked+": the format", format, c.Format)
			}
		}
		return nil
	})
}

func TestALevelOnTheWrongSideOfZeroIsRefused(t *testing.T) {
	for _, c := range []struct{ level, value, why string }{
		{"stoploss_percent", "15", "Stoploss percentage (15) must be below 0"},
		{"stoploss_percent", "0", "Stoploss percentage (0) must be below 0"},
		{"stoploss_percent", "-0.1", ""},
		{"max_profit_percent", "-10", "Max profit percentage (-10) must be above 0"},
		{"max_profit_percent", "0", "Max profit percentage (0) must be above 0"},
		{"max_profit_percent", "0.1", ""},
	} {
		data := read(t, "etc/config_example.json")
		change(t, data, "trade.config.position_management.performance_thresholds."+c.level, &c.value)
		switch _, err := New(data); {
		case c.why == "" && err != nil:
			t.Errorf("%s of %s: %v", c.level, c.value, err)
		case c.why != "" && (err == nil || !strings.HasPrefix(err.Error(), c.why)):
			t.Errorf("%s of %s: %v, want %q", c.level, c.value, err, c.why)
		}
	}
}

func TestAFileIsReadAndItsValuesFound(t *testing.T) {
	config, err := Load(repository + "etc/config_example.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(config.Warnings) != 1 || !strings.Contains(config.Warnings[0], "webserver.app_secret is using the default value") {
		t.Errorf("what it warns of: %v", config.Warnings)
	}
	if got := config.Text("trade.config.general.timezone", "none"); got != "Europe/Paris" {
		t.Errorf("a text: %v", got)
	}
	if got := config.Number("trade.config.position_management.performance_thresholds.stoploss_percent", 0); got != -15 {
		t.Errorf("a number: %v", got)
	}
	if got := config.Whole("admin.api_port", 0); got != 8082 {
		t.Errorf("a whole number: %v", got)
	}
	if !config.On("admin.actions_enabled", false) || config.On("reporting.telegram_commands", true) {
		t.Error("the switches")
	}
	if got := config.Rule("market_hours").Get("trading_end_hour"); got != int64(22) {
		t.Errorf("a rule's setting: %v", got)
	}
	if config.Rule("macro_news") != nil || config.Section("not.there").Len() != 0 {
		t.Error("what is not there")
	}
	if config.Text("not.there", "a") != "a" || config.Number("not.there", 1.5) != 1.5 || config.Whole("not.there", 3) != 3 || !config.On("not.there", true) {
		t.Error("the fallbacks")
	}

	config.Lay("telegram.bot_token", "from the database")
	config.Lay("telegram.chat_id", "4242")
	if config.Text("telegram.bot_token", "") != "from the database" || config.Text("telegram.chat_id", "") != "4242" {
		t.Error("a credential laid over the file")
	}
}

// The admin lays a credential it reads again while its pages read the configuration: run with -race.
func TestAValueIsLaidUnderItsReaders(t *testing.T) {
	config, err := Load(repository + "etc/config_example.json")
	if err != nil {
		t.Fatal(err)
	}
	section := config.Section("telegram")
	before := section.Get("bot_token")
	var all sync.WaitGroup
	for i := range 4 {
		all.Go(func() {
			for n := range 200 {
				config.Lay("telegram.bot_token", fmt.Sprintf("token-%d-%d", i, n))
				config.Lay(fmt.Sprintf("telegram.made_up_%d.at_%d", i, n), n)
			}
		})
		all.Go(func() {
			for range 200 {
				if config.Text("telegram.bot_token", "") == "" || config.Text("trade.config.general.timezone", "") != "Europe/Paris" {
					t.Error("a value is not there while another is laid")
				}
				for range section.All() {
				}
			}
		})
	}
	all.Wait()
	for i := range 4 {
		if n := config.Section(fmt.Sprintf("telegram.made_up_%d", i)).Len(); n != 200 {
			t.Errorf("%d values of 200 are there: two laid at once, and one lost", n)
		}
	}
	if section.Get("bot_token") != before {
		t.Error("what was read before changed since")
	}
}

func TestAFileThatCannotBeReadIsSaidAsPythonSaysIt(t *testing.T) {
	folder := t.TempDir()
	missing := filepath.Join(folder, "config.json")
	if _, err := Load(missing); err == nil || err.Error() != "Config file not found: "+missing {
		t.Errorf("a file that is not there: %v", err)
	}
	if err := os.WriteFile(missing, []byte("{\"logging\": {\"level\": \"DEBUG\" \"rabbitmq\": {}}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(missing); err == nil || err.Error() != "Expecting ',' delimiter: line 1 column 31 (char 30)" {
		t.Errorf("a file that is no JSON: %v", err)
	}
	if _, err := Load(folder); err == nil {
		t.Error("a folder is read")
	}
	if _, err := Parse([]byte("[]")); err == nil || err.Error() != "'list' object has no attribute 'get'" {
		t.Errorf("a list: %v", err)
	}
}
