package brief

import (
	"encoding/json"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheBriefIsPythons(t *testing.T) {
	reference.Each(t, "briefs", func(c map[string]json.RawMessage) error {
		asked := &pyjson.Object{}
		for key, raw := range c {
			value, err := pyjson.Unmarshal(raw)
			if err != nil {
				return err
			}
			asked.Set(key, value)
		}
		family, _ := asked.Get("family").(string)
		got := Of(Said{Experiments: asked.Objects("experiments"), Checks: asked.In("checks"), Record: asked.In("record"),
			Queue: asked.Objects("queue"), Family: family, LastTask: asked.In("last_task"), LockBox: asked.In("lockbox"),
			Board: asked.Objects("board")})
		if want := asked.Text("want"); got != want {
			return reference.Different(string(c["family"]), got, want)
		}
		return nil
	})
}
