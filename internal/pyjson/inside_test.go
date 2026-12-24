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

// A list made in Go is read back as one that came from a file: what one part writes, another reads.
func TestAListMadeHereIsReadAsOneThatWasRead(t *testing.T) {
	inner := Obj("a", 1)
	o := Obj("texts", []string{"x"}, "objects", []*Object{inner}, "none", []string{}, "any", []any{"y"}, "text", "z")
	if list := o.List("texts"); len(list) != 1 || list[0] != "x" {
		t.Errorf("texts are read as %v", list)
	}
	if list := o.Objects("objects"); len(list) != 1 || list[0] != inner {
		t.Errorf("objects are read as %v", list)
	}
	if o.List("text") != nil || len(o.List("any")) != 1 {
		t.Error("a text is no list, and a list is itself")
	}
	if Truthy(o.Get("none")) || !Truthy(o.Get("texts")) {
		t.Error("an empty list is not true, one that holds something is")
	}
}
