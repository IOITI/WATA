package front

import "testing"

func TestWhereTwoAnswersPart(t *testing.T) {
	for _, c := range []struct {
		python, golang string
		out            []field
		where, how     string
	}{
		{`{"a":1,"b":[1.5,"x",null,true]}`, `{"a": 1, "b": [1.5, "x", null, true]}`, nil, "", ""},
		{`{"a":1}`, `{"a":1.0}`, nil, "a", "another value"},
		{`{"a":1,"b":2}`, `{"b":2,"a":1}`, nil, "a", "in another order"},
		{`{"a":1,"b":2}`, `{"a":1}`, nil, "b", "not in the Go's"},
		{`{"a":1}`, `{"a":1,"b":2}`, nil, "b", "not in the Python's"},
		{`{"a":[1,2]}`, `{"a":[1]}`, nil, "a", "another number of items"},
		{`{"a":[{"b":"x"}]}`, `{"a":[{"b":"y"}]}`, nil, "a.0.b", "another value"},
		{`{"a":{}}`, `{"a":[]}`, nil, "a", "another kind"},
		{`{"a":null}`, `{"a":0}`, nil, "a", "another value"},
		{`[NaN, 123456789012345678901234567890]`, `[NaN, 123456789012345678901234567890]`, nil, "", ""},
		{`[1]`, `no`, nil, "", "the Go's answer is no JSON"},
		{`{"items":[{"at":1,"id":2}],"now":3}`, `{"items":[{"at":9,"id":2}]}`, []field{{path: "items.*.at"}, {path: "now"}}, "", ""},
		{`{"items":[{"at":1,"id":2}]}`, `{"items":[{"at":1,"id":3}]}`, []field{{path: "items.*.at"}}, "items.0.id", "another value"},
		{`{"other":{"at":1}}`, `{"other":{"at":2}}`, []field{{path: "at"}}, "other.at", "another value"},
		{`{"at":"2026-01-02T03:04:05+00:00","s":100}`, `{"at":"2026-01-02T03:04:35Z","s":130}`, []field{{path: "at", near: true}, {path: "s", near: true}}, "", ""},
		{`{"at":"2026-01-02T03:04:05+00:00"}`, `{"at":"2026-01-02T03:06:05+00:00"}`, []field{{path: "at", near: true}}, "at", "another value"},
		{`{"s":100}`, `{}`, []field{{path: "s", near: true}}, "s", "not in the Go's"},
	} {
		found, parts := differ([]byte(c.python), []byte(c.golang), c.out)
		if parts != (c.how != "") || found.where != c.where || found.how != c.how {
			t.Errorf("%s / %s: %q %q %v", c.python, c.golang, found.where, found.how, parts)
		}
	}
}
