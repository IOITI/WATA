package pine

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// What a change hands back is read and compared by its callers: it must say what the file read back says.
func TestASavedRuleReadsAsOneReadBack(t *testing.T) {
	scripts := NewScripts(t.TempDir())
	library, err := scripts.Create(Draft{Name: "Maths", Source: "//@version=6\nlibrary(\"Maths\")\nexport half(float v) =>\n    v / 2\n"})
	if err != nil {
		t.Fatal(err)
	}
	script, err := scripts.Create(Draft{Name: "Cross", Source: "//@version=6\nindicator(\"Cross\")\nimport someone/Maths/1 as m\n" +
		"alertcondition(close > m.half(open), title = \"Enter\", message = \"{}\")\n"})
	if err != nil {
		t.Fatal(err)
	}
	rules := NewRules(scripts)
	loaded, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	fields := pyjson.Obj("name", "one", "asset", pyjson.Obj("provider", "capital", "key", "US100"),
		"bars", pyjson.Obj("type", "time", "timeframe", "1"), "script", pyjson.Obj("id", script.ID, "version", int64(1)),
		"inputs", []any{pyjson.Obj("id", "in_0", "value", int64(3))},
		"alerts", []any{pyjson.Obj("title", "Enter", "action", "long")}, "indice", "us100")
	var saved Saved
	err = rules.Write(func(w *Writer) error {
		saved, err = w.Create(fields, loaded.Revision, Shadow, "")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	read, err := rules.Rule(saved.Rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Rule.Libraries) != 1 || saved.Rule.Libraries[0].ID != library.ID || len(saved.Rule.Inputs) != 1 || len(saved.Rule.Alerts) != 1 {
		t.Errorf("the saved rule has %d libraries, %d inputs, %d alerts", len(saved.Rule.Libraries), len(saved.Rule.Inputs), len(saved.Rule.Alerts))
	}
	if !pyjson.Equal(saved.Rule.Kept, read.Kept) {
		t.Error("the saved rule is not equal to the one read back")
	}
}
