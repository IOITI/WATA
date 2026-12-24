package pyjson

import (
	"errors"
	"math"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pynum"
	"github.com/IOITI/wata/internal/reference"
)

func TestDocumentsAreReadAndWrittenAsPythonDoes(t *testing.T) {
	type document struct {
		Text            string  `json:"text"`
		Plain           string  `json:"plain"`
		Compact         string  `json:"compact"`
		Unicode         *string `json:"unicode"`
		Sorted          string  `json:"sorted"`
		Indented        string  `json:"indented"`
		IndentedUnicode *string `json:"indented_unicode"`
	}
	reference.Each(t, "documents", func(c document) error {
		value, err := UnmarshalString(c.Text)
		if err != nil {
			return reference.Different(strconv.Quote(c.Text), err, c.Plain)
		}
		for _, one := range []struct {
			style Style
			want  *string
		}{
			{Style{}, &c.Plain},
			{Style{Compact: true}, &c.Compact},
			{Style{Unicode: true}, c.Unicode},
			{Style{SortKeys: true}, &c.Sorted},
			{Style{Indent: 2}, &c.Indented},
			{Style{Indent: 1, Unicode: true, SortKeys: true}, c.IndentedUnicode},
		} {
			if one.want == nil {
				continue
			}
			if got, err := Marshal(value, one.style); err != nil || string(got) != *one.want {
				return reference.Different(strconv.Quote(c.Text), strconv.Quote(string(got)), strconv.Quote(*one.want))
			}
		}
		return nil
	})
}

func TestTwoValuesAreEqualAsPythonFindsThem(t *testing.T) {
	reference.Each(t, "equal", func(c struct {
		A, B string
		Want bool
	}) error {
		a, errA := UnmarshalString(c.A)
		b, errB := UnmarshalString(c.B)
		if got := Equal(a, b); errA != nil || errB != nil || got != c.Want || Equal(b, a) != c.Want {
			return reference.Different(c.A+" and "+c.B, got, c.Want)
		}
		return nil
	})
	made := Obj("a", []int{1, 2}, "b", []string{"x"}, "c", []*Object{Obj("d", 1)}, "e", (*Object)(nil), "f", []float64{0.5}, "g", []int64{7}, "h", 3,
		"i", pynum.Whole(9), "j", pynum.Real(9))
	read, err := UnmarshalString(`{"h":3,"g":[7],"f":[0.5],"e":null,"c":[{"d":1}],"b":["x"],"a":[1,2],"i":9.0,"j":9}`)
	if err != nil || !Equal(made, read) || !Equal(read, made) {
		t.Errorf("what Go gives is not what is read of it: %v", err)
	}
	if Equal(made, made.Clone().Set("a", []int{1, 3})) || Equal(Obj("h", nil), Obj("i", nil)) {
		t.Error("two objects that differ are equal")
	}
	if Equal(pynum.Real(math.NaN()), pynum.Real(math.NaN())) || Equal(pynum.Whole(1), int64(2)) || Truthy(pynum.Real(0)) || !Truthy(pynum.Whole(1)) {
		t.Error("a number that remembers its kind is not taken for the number it is")
	}
}

func TestADocumentIsRefusedInPythonsWords(t *testing.T) {
	type document struct {
		Text  string  `json:"text"`
		Want  string  `json:"want"`
		Error *string `json:"error"`
	}
	for _, name := range []string{"refusals", "trailing_commas"} {
		reference.Each(t, name, func(c document) error {
			value, err := UnmarshalString(c.Text)
			if c.Error == nil {
				if err != nil {
					return reference.Different(strconv.Quote(c.Text), err, c.Want)
				}
				if got := MustMarshal(value, Style{}); string(got) != c.Want {
					return reference.Different(strconv.Quote(c.Text), string(got), c.Want)
				}
				return nil
			}
			var refusal *SyntaxError
			if !errors.As(err, &refusal) || "JSONDecodeError: "+refusal.Error() != *c.Error {
				return reference.Different(strconv.Quote(c.Text), err, *c.Error)
			}
			return nil
		})
	}
}

func TestAnObjectKeepsItsOrder(t *testing.T) {
	for _, size := range []int{3, 3 * searched} { // looked through one by one, then through its index
		o := &Object{}
		for i := range size {
			o.Set(strconv.Itoa(i), i)
		}
		o.Set("1", "again")
		o.Delete("0")
		o.Delete("not there")
		o.Set("0", "back")
		copied := o.Clone().Set("2", "changed in the copy")
		if keys := slices.Collect(o.Keys()); len(keys) != size || keys[0] != "1" || keys[size-1] != "0" {
			t.Errorf("of %d keys: %v", size, keys)
		}
		if o.Get("1") != "again" || o.Get("2") != 2 || o.Get("nothing") != nil || !o.Has("2") || o.Has("nothing") || o.Len() != size {
			t.Errorf("of %d keys: %v", size, o)
		}
		if copied.Get("2") != "changed in the copy" || copied.Len() != size {
			t.Errorf("the copy: %v", copied)
		}
	}
	var none *Object
	if none.Len() != 0 || none.Get("a") != nil || none.Has("a") || none.Clone().Len() != 0 {
		t.Error("no Object at all is not an empty one")
	}
}

func TestWhatGoGives(t *testing.T) {
	value := Obj("ints", []int{1, 2}, "none", []string(nil), "floats", []float64{1, 0.5}, "wide", []int64{1 << 40},
		"big", new(big.Int).Lsh(big.NewInt(1), 70), "null", (*Object)(nil), "objects", []*Object{Obj("a", 1.0)}, "text", "é",
		"kept", []any{pynum.Whole(-15), pynum.Real(-15)}, "raw", Raw("[1, 2.50]"), "there", OrNull(new(2.5)), "not there", OrNull[float64](nil))
	want := `{"ints":[1,2],"none":[],"floats":[1.0,0.5],"wide":[1099511627776],"big":1180591620717411303424,"null":null,` +
		`"objects":[{"a":1.0}],"text":"é","kept":[-15,-15.0],"raw":[1, 2.50],"there":2.5,"not there":null}`
	if got := string(MustMarshal(value, Style{Compact: true, Unicode: true})); got != want {
		t.Errorf("%s, not %s", got, want)
	}
	for _, one := range []any{int64(7), 7.0, 7, pynum.Real(7)} {
		if n, is := Kept(one); !is || n.Float() != 7 || n.IsWhole() != IsInt(one) {
			t.Errorf("%v (%T) is kept as %s", one, one, n)
		}
		if x, is := Number(one); !is || x != 7 {
			t.Errorf("%v (%T) is the number %v", one, one, x)
		}
	}
	for _, one := range []any{true, "7", nil} {
		if _, is := Kept(one); is {
			t.Errorf("%v is taken for a number", one)
		}
	}
}

func TestAValueMadeIsReadAsItsTextIs(t *testing.T) {
	made := Obj("whole", 7, "real", 7.0, "kept", []any{pynum.Whole(-15), pynum.Real(-15)}, "texts", []string{"é"}, "days", []int{1, 2}, "wide", []int64{1 << 40},
		"none", (*Object)(nil), "empty", []string(nil), "inside", []*Object{Obj("n", 3, "is", true)}, "text", "a")
	read, err := Unmarshal(MustMarshal(made, Style{}))
	if err != nil || !reflect.DeepEqual(AsRead(made), read) || !reflect.DeepEqual(AsRead(read), read) {
		t.Errorf("%#v, not %#v: %v", AsRead(made), read, err)
	}
	if _, is := made.Get("whole").(int); !is {
		t.Error("the value itself was changed")
	}
}

func TestWhatIsNoJSONIsRefused(t *testing.T) {
	if _, err := Marshal([]any{math.NaN()}, Style{Finite: true}); err == nil || err.Error() != "Out of range float values are not JSON compliant: nan" {
		t.Errorf("NaN where it may not be: %v", err)
	}
	if _, err := Marshal(struct{}{}, Style{}); err == nil {
		t.Error("a struct is written")
	}
	if _, err := Unmarshal([]byte("\"\xff\"")); err == nil {
		t.Error("bytes that are no text are read")
	}
	if _, err := Unmarshal([]byte(strings.Repeat("[", 1_000_000))); !errors.Is(err, ErrTooDeep) {
		t.Errorf("a million arrays one in another: %v", err)
	}
	if value, err := Unmarshal([]byte("\ufeff7")); err != nil || value != int64(7) {
		t.Errorf("a UTF-8 mark before a document: %v, %v", value, err)
	}
	if _, err := UnmarshalString("\ufeff7"); err == nil || err.Error() != "Unexpected UTF-8 BOM (decode using utf-8-sig): line 1 column 1 (char 0)" {
		t.Errorf("a UTF-8 mark in a text: %v", err)
	}
}
