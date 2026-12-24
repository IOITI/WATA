package migrate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/program/argparse"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

func TestTheLineOfKeygenIsReadAsPythonReadIt(t *testing.T) {
	reference.Each(t, "line", func(c struct {
		Line   []string
		Code   int
		Said   string
		Values *struct {
			Command string
			Root    *string
		}
	},
	) error {
		var root *string
		line := keygenParser
		line.Options = []argparse.Option{{Name: "--root", Takes: argparse.One, Set: func(v []string) error { root = &v[0]; return nil }}}
		var out, wrong bytes.Buffer
		code, ends := line.Parse(c.Line, &out, &wrong)
		if !ends {
			code = -1
		}
		_, said, _ := strings.Cut(wrong.String(), ": error: ")
		same := c.Values == nil || (root == nil) == (c.Values.Root == nil) && (root == nil || *root == *c.Values.Root)
		if code != c.Code || strings.TrimSuffix(said, "\n") != c.Said || !same {
			return reference.Different(fmt.Sprintf("%q", c.Line), []any{code, said, root}, []any{c.Code, c.Said, c.Values})
		}
		return nil
	})
}

func TestTheEnvFileIsReadAsPythonReadsIt(t *testing.T) {
	reference.Each(t, "env", func(c struct {
		Text   string
		Values map[string]string
	},
	) error {
		// Python opens the file as text, every kind of line end read as one.
		text := strings.ReplaceAll(strings.ReplaceAll(c.Text, "\r\n", "\n"), "\r", "\n")
		if got := envLines(text); !maps.Equal(got, c.Values) {
			return reference.Different(fmt.Sprintf("%q", c.Text), got, c.Values)
		}
		return nil
	})
}

func value(t *testing.T, raw json.RawMessage) any {
	read, err := pyjson.Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	return read
}

func TestWhatThePurgeTakesOutIsWhatPythonTakesOut(t *testing.T) {
	reference.Each(t, "purged", func(c struct {
		Before, After json.RawMessage
		Found         bool
	},
	) error {
		got := value(t, c.Before)
		found := purged(got)
		if found != c.Found || !pyjson.Equal(got, value(t, c.After)) {
			return reference.Different(string(c.Before), []any{found, got}, []any{c.Found, string(c.After)})
		}
		return nil
	})
}

func TestThePurgeAsksForWhatPythonAsksFor(t *testing.T) {
	reference.Each(t, "needed", func(c struct {
		Environment string
		Names       []string
	},
	) error {
		if got := needed(c.Environment, over(nil)); !slices.Equal(got, c.Names) { // which Python asks as without the lines of .env
			return reference.Different(c.Environment, got, c.Names)
		}
		return nil
	})
}
