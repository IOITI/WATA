package agentreads

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

func given(t *testing.T, text string) *pyjson.Object {
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	object, _ := value.(*pyjson.Object)
	return object
}

func objects(t *testing.T, text string) []*pyjson.Object {
	return given(t, `{"of": `+text+`}`).Objects("of")
}

func parse(text string) (time.Time, error) {
	at, _, err := pytime.Parse(text)
	return at, err
}

func equal(got, want string) error {
	if got != want {
		return reference.Different("answer", got, want)
	}
	return nil
}

func same(value any, want string) error {
	got, err := pyjson.Marshal(value, pyjson.Style{Unicode: true})
	if err != nil {
		return err
	}
	return equal(string(got), want)
}

func TestAddressesAreMaskedAsPythonMasksThem(t *testing.T) {
	reference.Each(t, "masked", func(c struct {
		Text    string          `json:"text"`
		Want    string          `json:"want"`
		Log     json.RawMessage `json:"log"`
		WantLog string          `json:"want_log"`
	}) error {
		if c.Log != nil {
			return same(MaskedLog(given(t, string(c.Log))), c.WantLog)
		}
		return equal(MaskedLine(c.Text), c.Want)
	})
}

func TestTradingNowAsPythonSaysIt(t *testing.T) {
	reference.Each(t, "trading_now", func(c struct{ Overview, Now, Want string }) error {
		now, err := parse(c.Now)
		if err != nil {
			return err
		}
		said, err := TradingNow(given(t, c.Overview), now)
		if err != nil {
			return err
		}
		return same(said, c.Want)
	})
}

func TestChangesAsPythonListsThem(t *testing.T) {
	reference.Each(t, "changes", func(c struct{ History, Audit, Deploy, Since, Until, Want string }) error {
		since, err := parse(c.Since)
		if err != nil {
			return err
		}
		until, err := parse(c.Until)
		if err != nil {
			return err
		}
		return same(ChangesBetween(objects(t, c.History), objects(t, c.Audit), given(t, c.Deploy), since, until), c.Want)
	})
}

func TestWhatWaitsToBeDeployedAsPythonSaysIt(t *testing.T) {
	reference.Each(t, "release", func(c struct {
		Status, Waiting, Applying, Want string
		Held                            map[string]string
	}) error {
		return same(ReleaseNow(given(t, c.Status), c.Held, given(t, c.Waiting), given(t, c.Applying)), c.Want)
	})
}
