package claude

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/reference"
)

func TestAnAnswerCutShortIsReadAsTheSDKReadsIt(t *testing.T) {
	type question struct {
		Text, Want string
		Failed     bool
	}
	reference.Each(t, "partial", func(q question) error {
		value, err := parsePartial(q.Text)
		if (err != nil) != q.Failed {
			return reference.Different(q.Text, err, q.Want)
		}
		if err == nil && pytext.ReprOf(value) != q.Want {
			return reference.Different(q.Text, pytext.ReprOf(value), q.Want)
		}
		return nil
	})
}

type scripted func(*http.Request) (*http.Response, error)

func (a scripted) RoundTrip(request *http.Request) (*http.Response, error) { return a(request) }

func TestWhatElseIsAskedOfTheAPIIsPythons(t *testing.T) {
	type question struct {
		Counting                   bool
		Status                     int
		Reply, Params, Got, Failed string
		Seen                       [][]string
	}
	reference.Each(t, "asked", func(q question) error {
		params, err := pyjson.UnmarshalString(q.Params)
		if err != nil {
			t.Fatal(err)
		}
		provider, err := New(func(context.Context) (string, error) { return "test-key", nil }, func(string, string) {})
		if err != nil {
			t.Fatal(err)
		}
		var seen [][]string
		provider.Through(scripted(func(request *http.Request) (*http.Response, error) {
			var body []byte
			if request.Body != nil {
				body, _ = io.ReadAll(request.Body)
			}
			seen = append(seen, []string{request.Method, request.URL.Path, request.Header.Get("anthropic-beta"), string(body)})
			return &http.Response{StatusCode: q.Status, Request: request,
				Header: http.Header{"Content-Type": {"application/json"}, "X-Should-Retry": {"false"}},
				Body:   io.NopCloser(strings.NewReader(q.Reply))}, nil
		}))
		var got *pyjson.Object
		if q.Counting {
			got, err = provider.CountTokens(context.Background(), params.(*pyjson.Object))
		} else {
			got, err = provider.ModelInfo(context.Background(), "claude-sonnet-5-5")
		}
		said, failed := "", ""
		if err != nil {
			failed, _ = FailureOf(err)
		} else {
			said = string(pyjson.MustMarshal(got, pyjson.Style{Compact: true, Unicode: true}))
		}
		if said != q.Got || failed != q.Failed {
			return reference.Different(q.Reply, said+failed, q.Got+q.Failed)
		}
		if len(seen) != len(q.Seen) || len(seen) > 0 && !slices.Equal(seen[0], q.Seen[0]) {
			return reference.Different("request", seen, q.Seen)
		}
		return nil
	})
}

func TestAnAnswerCostsWhatPythonSaysItCosts(t *testing.T) {
	type question struct {
		Usage, Model, Label, Known string
		Cost                       reference.Float
		Writers, Unread            []string
	}
	reference.Each(t, "cost", func(q question) error {
		usage, err := pyjson.UnmarshalString(q.Usage)
		if err != nil {
			t.Fatal(err)
		}
		if got := CostOf(usage.(*pyjson.Object), q.Model); got != float64(q.Cost) {
			return reference.Different(q.Model+" "+q.Usage, got, float64(q.Cost))
		}
		if got := LabelOf(q.Model); got != q.Label {
			return reference.Different("label of "+q.Model, got, q.Label)
		}
		if got := UnreadBy(q.Known, q.Writers); !slices.Equal(got, q.Unread) {
			return reference.Different("unread by "+q.Known, got, q.Unread)
		}
		return nil
	})
}
