package propfirm

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func objects(value any) (found []*pyjson.Object) {
	list, _ := value.([]any)
	for _, one := range list {
		found = append(found, one.(*pyjson.Object))
	}
	return found
}

func TestARunIsSaidToTheSimulatorAsPythonSaysIt(t *testing.T) {
	reference.Each(t, "checks", func(c struct{ In, Want, Said string }) error {
		value, err := pyjson.UnmarshalString(c.In)
		if err != nil {
			return err
		}
		in := value.(*pyjson.Object)
		asked := in.Get("asked").(*pyjson.Object)
		size := func(name string) *float64 {
			if x, is := pyjson.Number(asked.Get(name)); is {
				return &x
			}
			return nil
		}
		answer := &pyjson.Object{}
		refused := func(err error) error {
			var refusal *refuse.Error
			if !errors.As(err, &refusal) || refusal.Kind != refuse.Invalid {
				return err
			}
			answer.Set("refused", err.Error())
			return nil
		}
		figures, err := Of(objects(in.Get("trades")), objects(in.Get("days")), in.Get("settings").(*pyjson.Object))
		if err == nil {
			answer.Set("figures", figures.Object())
			risk, _ := pyjson.Number(asked.Get("risk_percent"))
			product, _ := asked.Get("product_type").(string)
			arguments, refusedRequest := figures.Request(risk, product, size("account_min"), size("account_max"))
			if refusedRequest == nil {
				answer.Set("asked", arguments)
				at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
				answer.Set("kept", figures.Kept(at, arguments, pyjson.Obj("ok", 1)))
			}
			err = refusedRequest
		}
		if err != nil {
			if err := refused(err); err != nil {
				return err
			}
		}
		sum := sha256.Sum256([]byte(reference.Spaced(reference.Uncounted(string(pyjson.MustMarshal(answer, pyjson.Style{}))))))
		if hex.EncodeToString(sum[:]) != c.Want {
			return fmt.Errorf("%s: got %s\nwanted the refusal %q", c.In, pyjson.MustMarshal(answer, pyjson.Style{}), c.Said)
		}
		return nil
	})
}
