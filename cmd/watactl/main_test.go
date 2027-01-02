package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

func TestAConfigurationIsAcceptedOnlyWhenTheServicesStartOnIt(t *testing.T) {
	content, err := os.ReadFile("../../etc/config_example.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, one := range map[string]struct {
		section, key string
		value        any
		want         string
	}{
		"as it is": {"logging", "level", "INFO", "ACCEPTED\n"},
		"refused by its own checks": {"logging", "level", "LOUD",
			"REFUSED Invalid logging level: LOUD. Must be one of ['DEBUG', 'INFO', 'WARNING', 'ERROR', 'CRITICAL']\n"},
		"a format Go does not write": {"logging", "format", "%(lineno)d %(message)s",
			"REFUSED logging.format: WATA in Go writes %(asctime)s, %(levelname)s, %(name)s and %(message)s alone, and not %(lineno)d\n"},
		"a password as it is": {"postgresql", "dsn", "postgresql://wata:100%sure a^b@postgres:5432/wata", "ACCEPTED\n"},
		"a password cut in two": {"postgresql", "dsn", "postgresql://wata:a-made-up/secret@postgres:5432/wata",
			"REFUSED postgresql.dsn: the address cannot be read: in a password, / ? # and @ are written %2F %3F %23 and %40\n"},
	} {
		t.Run(name, func(t *testing.T) {
			value, err := pyjson.Unmarshal(content)
			if err != nil {
				t.Fatal(err)
			}
			value.(*pyjson.Object).Get(one.section).(*pyjson.Object).Set(one.key, one.value)
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, pyjson.MustMarshal(value, pyjson.Style{}), 0o600); err != nil {
				t.Fatal(err)
			}
			var out, wrong bytes.Buffer
			code := run(t.Context(), []string{"check-config", path}, &out, &wrong)
			if out.String() != one.want || (code == 0) != strings.HasPrefix(one.want, "ACCEPTED") || wrong.Len() > 0 {
				t.Errorf("%d, %q, %q", code, &out, &wrong)
			}
		})
	}
}

func TestWhatIsNotAskedAsItShouldBeIsNotDone(t *testing.T) {
	t.Setenv("WATA_CONFIG_PATH", "")
	for asked, want := range map[string]struct {
		code int
		said string
	}{
		"":                                 {2, "usage: watactl check-config"},
		"check":                            {2, "usage: watactl check-config"},
		"check-config a b":                 {2, "usage: watactl check-config"},
		"prices":                           {2, "usage: watactl check-config"},
		"prices buy":                       {2, "usage: watactl check-config"},
		"prices export":                    {2, "usage: wataprices [-h] --from FIRST_DAY"},
		"prices export --from 2026-10-12":  {10, "WATA_CONFIG_PATH not set\n"},
		"prices probe":                     {2, "usage: wataprices probe [-h]"},
		"prices probe --uic 4910":          {10, "WATA_CONFIG_PATH not set\n"},
		"prices tradable --minutes 31":     {2, "usage: wataprices tradable [-h]"},
		"prices tradable":                  {10, "WATA_CONFIG_PATH not set\n"},
		"prices history":                   {2, "usage: wataprices history [-h] --days DAYS"},
		"prices history --days 2026-11-24": {10, "WATA_CONFIG_PATH not set\n"},
		"ta-runner now":                    {2, "usage: watactl check-config"},
		"ta-replay":                        {2, "watactl ta-replay: a rule or a script is asked, with --rule or --script\n"},
		"ta-replay --rule a --script b":    {2, "watactl ta-replay: a rule or a script is asked, with --rule or --script\n"},
		"ta-replay --rule a":               {2, "watactl ta-replay: a day is asked, with --from\n"},
		"ta-replay --rule a --from today":  {2, "invalid value \"today\" for flag -from: Invalid isoformat string: 'today'\n"},
		"ta-replay --rule a --from 2026-10-13 --side mid":  {2, "invalid value \"mid\" for flag -side: it is bid or ask\n"},
		"ta-replay --rule a --from 2026-10-13 --appends 2": {2, "flag provided but not defined: -appends\n"},
		"ta-replay --rule a --from 2026-10-13 today":       {2, "watactl ta-replay: nothing is taken but flags: today\n"},
		"ta-replay --rule a --from 2026-10-13 --map Up":    {2, "--map 'Up': TITLE=ACTION, the action one of "},
		"ta-replay -h":                                          {0, "Usage of watactl ta-replay:\n"},
		"ta-bench --rule a":                                     {2, "watactl ta-bench: a day is asked, with --day\n"},
		"ta-bench --script a --day 2026-10-133":                 {2, "invalid value \"2026-10-133\" for flag -day: "},
		"ta-bench --rule a --day 2026-10-13 --history-days few": {2, "invalid value \"few\" for flag -history-days: "},
		"ta-bench --rule a --day 2026-10-13 --map Up=buy":       {2, "--map 'Up=buy': TITLE=ACTION, the action one of "},
		"ta-bench --help":                                       {0, "Usage of watactl ta-bench:\n"},
	} {
		var out, wrong bytes.Buffer
		if code := run(t.Context(), strings.Fields(asked), &out, &wrong); code != want.code || !strings.HasPrefix(wrong.String(), want.said) || out.Len() > 0 {
			t.Errorf("%s: %d, %q, %q", asked, code, &out, &wrong)
		}
	}
}

// A configuration that a service would not start on is said as the commands say what stops them.
func TestAConfigurationRefusedStopsACommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WATA_CONFIG_PATH", path)
	for _, asked := range [][]string{{"ta-replay", "--rule", "a", "--from", "2026-10-13"}, {"ta-bench", "--rule", "a", "--day", "2026-10-13"}} {
		var out, wrong bytes.Buffer
		if code := run(t.Context(), asked, &out, &wrong); code != 1 || !strings.HasPrefix(wrong.String(), `{"error": "`) || out.Len() > 0 {
			t.Errorf("%s: %d, %q, %q", asked[0], code, &out, &wrong)
		}
	}
}
