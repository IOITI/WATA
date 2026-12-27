package study

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/pine/runner/runnertest"
	"github.com/IOITI/wata/internal/pyjson"
)

func TestMain(m *testing.M) { runnertest.Main(m) }

// Whoever reads an answer takes it for the script's: what is the server's fault is none.
func TestTheServersFaultIsNoAnswer(t *testing.T) {
	refused := errors.New("canceling statement due to conflict with recovery")
	s := &Study{Fault: func(err error) bool { return errors.Is(err, refused) }}
	if answer, err := s.Failed(refused); answer != nil || !errors.Is(err, refused) {
		t.Errorf("%v, %v", answer, err)
	}
	for failure, said := range map[error]string{
		error(&runner.Down{Why: "it was too long"}): "The script did not finish: it was too long",
		errors.New("There is no such asset."):       "There is no such asset.",
	} {
		answer, err := s.Failed(failure)
		if err != nil || pyjson.Truthy(answer.Get("ok")) || answer.In("error").Text("message") != said {
			t.Errorf("a script's own failure: %v, %v", answer, err)
		}
	}
}

// An answer is given all the same: there may be no other server to ask.
func TestAnAnswerSaysWhenItMayBeTheServersDoing(t *testing.T) {
	prices := t.TempDir()
	recorded := func(label string) string {
		return filepath.Join(prices, "dukascopy", "bars", label, "2026-10-14.csv.gz")
	}
	for _, label := range []string{"us100", "other"} {
		if err := os.MkdirAll(filepath.Dir(recorded(label)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var packed bytes.Buffer
	zipped := gzip.NewWriter(&packed)
	fmt.Fprintln(zipped, "ts,role,indice,asset_type,uic,bid_open,bid_high,bid_low,bid_close,ask_open,ask_high,ask_low,ask_close,updates")
	for i := range 360 {
		at := time.Date(2026, 10, 14, 6, 0, 10*i, 0, time.UTC).Format(time.RFC3339)
		fmt.Fprintf(zipped, "%s,underlying,us100,Dukascopy,0,100,101,99,100,101,102,100,101,5\n", at)
	}
	if err := errors.Join(zipped.Close(), os.WriteFile(recorded("us100"), packed.Bytes(), 0o600), os.WriteFile(recorded("other"), nil, 0o000)); err != nil {
		t.Fatal(err)
	}

	const hello, ran = `[["say", "{\"id\": @id, \"ok\": true, \"pinets\": \"0\", \"node\": \"v24\"}"]]`, `["say", "{\"id\": @id, \"ok\": true, \"milliseconds\": 1, \"plots\": {}, \"alerts\": [], \"series\": {\"times\": [], \"plots\": {}}}"]`
	asks := func(ticker string) string {
		return fmt.Sprintf(`[["say", "{\"ask\": 1, \"ticker\": \"%s\", \"timeframe\": \"1\"}"]], [%s]`, ticker, ran)
	}
	for name, one := range map[string]struct {
		part  string
		ok    bool
		doubt string // "" for none
	}{
		"a script that runs":                        {`[` + ran + `]`, true, ""},
		"one that fails":                            {`[["say", "{\"id\": @id, \"ok\": false, \"error\": {\"message\": \"No such function\"}}"]]`, false, ""},
		"one that asks for what nobody has":         {asks("DUKASCOPY_NOBODY"), true, ""},
		"one that goes on without what is not read": {asks("DUKASCOPY_OTHER"), true, "permission denied"},
		"one whose runner the kernel stops":         {`[["be killed", ""]]`, false, "exit code -9"},
		"one whose runner ends":                     {`[["exit", 3]]`, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if one.doubt == "permission denied" && os.Geteuid() == 0 {
				t.Skip("root reads every file")
			}
			command, _ := runnertest.Playing(t, "["+hello+", "+one.part+"]")
			s := &Study{Scripts: pine.NewScripts(t.TempDir()), Command: command, Timeout: 20 * time.Second, Prices: prices, Engine: pine.DefaultEngineSettings(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
				Fault: func(err error) bool { return strings.Contains(err.Error(), "exit code -9") }}
			answer, err := s.Do(t.Context(), Run, pyjson.Obj("source", "//@version=6\nindicator('x')", "asset", "dukascopy/us100", "from", "2026-10-14"))
			if err != nil || pyjson.Truthy(answer.Get("ok")) != one.ok {
				t.Fatalf("%s, %v", pyjson.MustMarshal(answer, pyjson.Style{}), err)
			}
			if doubt := s.Doubt(); (doubt != nil) != (one.doubt != "") || doubt != nil && !strings.Contains(doubt.Error(), one.doubt) {
				t.Errorf("%v", doubt)
			}
		})
	}
}
