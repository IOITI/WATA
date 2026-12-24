package front

import "testing"

func TestWhereTwoAnswersPart(t *testing.T) {
	for _, c := range []struct {
		python, golang string
		out            []string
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
		{`{"items":[{"at":1,"id":2}],"now":3}`, `{"items":[{"at":9,"id":2}]}`, []string{"items.*.at", "now"}, "", ""},
		{`{"items":[{"at":1,"id":2}]}`, `{"items":[{"at":1,"id":3}]}`, []string{"items.*.at"}, "items.0.id", "another value"},
		{`{"other":{"at":1}}`, `{"other":{"at":2}}`, []string{"at"}, "other.at", "another value"},
	} {
		found, parts := differ([]byte(c.python), []byte(c.golang), c.out)
		if parts != (c.how != "") || found.where != c.where || found.how != c.how {
			t.Errorf("%s / %s: %q %q %v", c.python, c.golang, found.where, found.how, parts)
		}
	}
}
