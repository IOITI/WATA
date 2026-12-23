package tolive

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func text(value any) string { return string(pyjson.MustMarshal(value, pyjson.Style{})) }

func object(t *testing.T, document string) *pyjson.Object {
	t.Helper()
	found, err := pyjson.UnmarshalString(document)
	if err != nil {
		t.Fatal(err)
	}
	o, _ := found.(*pyjson.Object)
	return o
}

func TestARunsSettingsAreAppliedAsPythonAppliesThem(t *testing.T) {
	reference.Each(t, "apply", func(c struct{ In, Found, Applied string }) error {
		in := object(t, c.In)
		of := func(name string) *pyjson.Object { return in.Get(name).(*pyjson.Object) }
		before := text(of("config"))
		found := Compare(of("run"), of("config"), of("live"))
		if got := text(found.Object()); got != c.Found {
			return fmt.Errorf("%s: got %s\nwanted %s", c.In, got, c.Found)
		}
		wanted, err := pyjson.UnmarshalString(c.Applied)
		if err != nil {
			return err
		}
		for _, one := range wanted.([]any) {
			want := one.(*pyjson.Object)
			chosen := []string{}
			for _, name := range want.Get("chosen").([]any) {
				chosen = append(chosen, name.(string))
			}
			got := pyjson.Obj("chosen", chosen)
			placed, err := Apply(of("run"), of("config"), of("live"), chosen)
			var refusal *refuse.Error
			switch {
			case errors.As(err, &refusal):
				got.Set("refused", err.Error())
			case err != nil:
				got.Set("failed", true)
			default:
				sum := sha256.Sum256([]byte(text(placed)))
				got.Set("placed", hex.EncodeToString(sum[:]))
			}
			got.Set("said", Said(found.Rows, chosen))
			if text(got) != text(want) {
				return fmt.Errorf("%s: got %s\nwanted %s\nplaced %s", c.In, text(got), text(want), text(placed))
			}
		}
		if text(of("config")) != before {
			return fmt.Errorf("%s: the configuration given was changed", c.In)
		}
		return nil
	})
}
