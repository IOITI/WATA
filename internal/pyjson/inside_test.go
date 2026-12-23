package pyjson

import "testing"

func TestAValueIsLookedForInside(t *testing.T) {
	value, err := UnmarshalString(`{"a": {"b": {"c": "d"}, "l": [1, {"e": 2}, null]}, "n": null, "t": 5}`)
	if err != nil {
		t.Fatal(err)
	}
	o := value.(*Object)
	if got := o.In("a").In("b").Text("c"); got != "d" {
		t.Errorf("found %q", got)
	}
	if got := o.In("a").In("none").In("deeper").Text("c"); got != "" {
		t.Errorf("found %q where there is nothing", got)
	}
	if o.In("n") != nil || o.In("t") != nil || o.List("a") != nil || o.Text("t") != "" {
		t.Error("another kind of value is taken for the one asked")
	}
	if got := o.In("a").Objects("l"); len(got) != 1 || got[0].Get("e") != int64(2) {
		t.Errorf("found %v", got)
	}
}
