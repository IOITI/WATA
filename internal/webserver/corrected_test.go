package webserver

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// posted is a request that brings a body to a path of the inside, or to TradingView's.
func posted(path, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("Authorization", "Bearer inside")
	r.Header.Set(keyHeader, "a key")
	return r
}

func TestASignalThatNoAnswerCanSayIsRefused(t *testing.T) {
	d := aDesk(t)
	handler := d.handler(slog.New(slog.DiscardHandler))
	poll := httptest.NewRequest(http.MethodGet, "/latest-signals?after=0", http.NoBody)
	poll.Header.Set("Authorization", "Bearer inside")
	const sound = `{"action": "long", "indice": "us100", "signal_timestamp": "2026-12-23T10:00:00Z", "alert_timestamp": "2026-12-23T10:00:00Z"`
	for what, body := range map[string]string{
		"a confidence that is no number":   sound + `, "confidence": NaN}`,
		"an index that is half a letter":   strings.Replace(sound, "us100", `\ud800`, 1) + "}",
		"a 30 February":                    strings.Replace(sound, "12-23T10", "02-30T10", 1) + "}",
		"words around its moment":          strings.Replace(sound, `"2026-12-23T10:00:00Z"`, `"at 2026-12-23T10:00:00Z"`, 1) + "}",
		"the 60th second, which is a leap": strings.Replace(sound, "10:00:00", "10:00:60", 1) + "}",
	} {
		for _, path := range []string{signalPath, warmPath, "/webhook?token=outside"} {
			if status, value := answered(t, handler, posted(path, body)); status != http.StatusBadRequest {
				t.Errorf("%s, brought to %s, is answered %d %v", what, path, status, value)
			}
		}
		if status, value := answered(t, handler, poll.Clone(t.Context())); status != http.StatusOK || len(value.([]any)) != 0 {
			t.Errorf("after %s, a poll is answered %d %v", what, status, value)
		}
	}
	// Its key stands for nothing: sent again as it should be, it is taken.
	if status, value := answered(t, handler, posted(signalPath, sound+"}")); status != http.StatusOK || strings.Contains(laidOut(value), "repeated") {
		t.Errorf("sent again in order, it is answered %d %v", status, value)
	}
}

// Python's web server counted from 0 at each start: once it had started again and stored as many signals as a trader had seen,
// that trader was not given them, a close included.
func TestATraderThatWaitsAcrossARestartMissesNoSignal(t *testing.T) {
	place := int64(0)
	for start := range 3 {
		d := aDesk(t)
		handler := d.handler(slog.New(slog.DiscardHandler))
		if status, value := answered(t, handler, brought("long", "us100", "", 0)); status != http.StatusOK {
			t.Fatalf("%d %v", status, value)
		}
		asking, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
		found, err := d.store.newer(asking, place, 20*time.Second)
		stop()
		if err != nil || len(found) != 1 || found[0].seq <= place || found[0].seq > 1<<53 {
			t.Fatalf("start %d: a trader at %d is given %v, %v", start, place, found, err)
		}
		place = found[0].seq
		time.Sleep(2 * time.Millisecond) // a start takes longer
	}
	if content, err := json.Marshal(place); err != nil || strings.ContainsAny(string(content), "eE.") {
		t.Errorf("a place is written %s", content)
	}
}
