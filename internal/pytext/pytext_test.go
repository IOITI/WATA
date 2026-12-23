package pytext

import (
	"encoding/hex"
	"slices"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestATextIsCutAndQuotedAsPythonDoes(t *testing.T) {
	type text struct {
		Text  string   `json:"text"`
		N     int      `json:"n"`
		Repr  string   `json:"repr"`
		Len   int      `json:"len"`
		Head  string   `json:"head"`
		Tail  string   `json:"tail"`
		Strip string   `json:"strip"`
		Split []string `json:"split"`
		Lines []string `json:"lines"`
	}
	reference.Each(t, "texts", func(c text) error {
		asked := strconv.QuoteToASCII(c.Text)
		if got := Len(c.Text); got != c.Len {
			return reference.Different("len of "+asked, got, c.Len)
		}
		for _, one := range []struct{ name, got, want string }{
			{"repr", Repr(c.Text), c.Repr}, {"head", Head(c.Text, c.N), c.Head}, {"tail", Tail(c.Text, c.N), c.Tail},
			{"strip", Strip(c.Text), c.Strip},
		} {
			if one.got != one.want {
				return reference.Different(one.name+" of "+asked, strconv.QuoteToASCII(one.got), strconv.QuoteToASCII(one.want))
			}
		}
		if got := Fields(c.Text); !slices.Equal(got, c.Split) {
			return reference.Different("split of "+asked, got, c.Split)
		}
		if got := SplitLines(c.Text); !slices.Equal(got, c.Lines) {
			return reference.Different("splitlines of "+asked, got, c.Lines)
		}
		return nil
	})
}

func TestHalfOfAPairIsACharacter(t *testing.T) {
	type question struct {
		Text string `json:"text"`
		N    int    `json:"n"`
		Len  int    `json:"len"`
		Repr string `json:"repr"`
		Head string `json:"head"`
		Tail string `json:"tail"`
	}
	reference.Each(t, "halves", func(c question) error {
		read, err := pyjson.UnmarshalString(c.Text)
		if err != nil {
			return err
		}
		text := read.(string)
		if got := Len(text); got != c.Len {
			return reference.Different("len of "+c.Text, got, c.Len)
		}
		for _, one := range []struct{ name, got, want string }{
			{"repr", Repr(text), c.Repr}, {"head", Repr(Head(text, c.N)), c.Head}, {"tail", Repr(Tail(text, c.N)), c.Tail},
		} {
			if one.got != one.want {
				return reference.Different(one.name+" of "+c.Text, one.got, one.want)
			}
		}
		return nil
	})
}

func TestBytesAndEscapesAreReadAsPythonReadsThem(t *testing.T) {
	type question struct {
		Hex      string `json:"hex"`
		Read     string `json:"read"`
		Quoted   string `json:"quoted"`
		Unquoted string `json:"unquoted"`
	}
	reference.Each(t, "bytes", func(c question) error {
		data, err := hex.DecodeString(c.Hex)
		if err != nil {
			return err
		}
		if got := Decode(data); got != c.Read {
			return reference.Different("the bytes "+c.Hex, strconv.QuoteToASCII(got), strconv.QuoteToASCII(c.Read))
		}
		if got := Unquote(c.Quoted); got != c.Unquoted {
			return reference.Different(strconv.QuoteToASCII(c.Quoted), strconv.QuoteToASCII(got), strconv.QuoteToASCII(c.Unquoted))
		}
		return nil
	})
}

func TestAValueIsSaidAsPythonSaysIt(t *testing.T) {
	type value struct {
		Text string `json:"text"`
		Repr string `json:"repr"`
		Str  string `json:"str"`
	}
	reference.Each(t, "values", func(c value) error {
		read, err := pyjson.UnmarshalString(c.Text)
		if err != nil {
			return err
		}
		if got := ReprOf(read); got != c.Repr {
			return reference.Different("repr of "+c.Text, got, c.Repr)
		}
		if got := Str(read); got != c.Str {
			return reference.Different("str of "+c.Text, got, c.Str)
		}
		return nil
	})
	if got := ReprOf([]string{"a", "it's"}); got != `['a', "it's"]` {
		t.Errorf("a list of texts: %s", got)
	}
}
