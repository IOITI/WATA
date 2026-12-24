package webtoken

import (
	"bytes"
	"strings"
	"testing"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): it reads the configuration before its arguments, so
// that even its help ended with a TypeError where WATA_CONFIG_PATH is not set.
func TestTheHelpNeedsNoConfiguration(t *testing.T) {
	t.Setenv("WATA_CONFIG_PATH", "")
	var out, wrong bytes.Buffer
	if code := Command(t.Context(), []string{"--help"}, &out, &wrong); code != 0 || !strings.Contains(out.String(), "Rotate the TradingView webhook's token") || wrong.Len() > 0 {
		t.Errorf("its help ends with %d: %s%s", code, &out, &wrong)
	}
	out.Reset()
	if code := Command(t.Context(), nil, &out, &wrong); code != 1 || wrong.String() != "WATA_CONFIG_PATH environment variable is not set\n" || out.Len() > 0 {
		t.Errorf("without a configuration it ends with %d: %s%s", code, &out, &wrong)
	}
}
