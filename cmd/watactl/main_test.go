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

func TestACommandIsKnownByItsWords(t *testing.T) {
	t.Setenv("WATA_CONFIG_PATH", "")
	for words, want := range map[string]struct {
		code int
		says string
	}{
		"check":                           {2, "usage: watactl check-config"},
		"check-config a b":                {2, "usage: watactl check-config"},
		"prices":                          {2, "usage: watactl check-config"},
		"prices buy":                      {2, "usage: watactl check-config"},
		"prices export":                   {2, "usage: wataprices [-h] --from FIRST_DAY"},
		"prices export --from 2026-10-12": {10, "WATA_CONFIG_PATH not set\n"},
		"prices probe":                    {2, "usage: python -m src.price_recorder.probe [-h]"},
		"prices probe --uic 4910":         {10, "WATA_CONFIG_PATH not set\n"},
		"prices tradable --minutes 31":    {2, "usage: wataprices tradable [-h]"},
		"prices tradable":                 {10, "WATA_CONFIG_PATH not set\n"},
	} {
		var out, wrong bytes.Buffer
		if code := run(t.Context(), strings.Fields(words), &out, &wrong); code != want.code || !strings.HasPrefix(wrong.String(), want.says) || out.Len() > 0 {
			t.Errorf("%s: %d, %q, %q", words, code, &out, &wrong)
		}
	}
}
