package luxalgo

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/reference"
)

// read reads a value written as Python's text of JSON.
func read(t *testing.T, text string) any {
	t.Helper()
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func object(t *testing.T, text string) *pyjson.Object {
	t.Helper()
	found, _ := read(t, text).(*pyjson.Object)
	return found
}

// written is a value as json.dumps(value, ensure_ascii=False) writes it.
func written(value any) string {
	return string(pyjson.MustMarshal(value, pyjson.Style{Unicode: true}))
}

// outcome is what a call gave, as the questions say it.
type outcome struct {
	Text    *string `json:"text"`
	Error   string  `json:"error"`
	Unknown bool    `json:"unknown"`
}

func (o outcome) differs(asked, text string, err error) error {
	var said *Refusal
	switch {
	case err == nil && o.Text != nil && *o.Text == text:
		return nil
	case o.Error != "" && err != nil && err.Error() == o.Error:
		errors.As(err, &said)
		if said != nil && said.Unknown == o.Unknown {
			return nil
		}
	}
	got := strconv.Quote(text)
	if err != nil {
		got = "the error " + err.Error()
	}
	want := "the error " + o.Error
	if o.Text != nil {
		want = strconv.Quote(*o.Text)
	}
	return reference.Different(asked, got, want)
}

func TestTheArgumentsAreCheckedAsPythonChecksThem(t *testing.T) {
	reference.Each(t, "arguments", func(c struct {
		Schema    string  `json:"schema"`
		Arguments string  `json:"arguments"`
		Cleaned   string  `json:"cleaned"`
		Want      *string `json:"want"`
	}) error {
		cleaned := withoutPurpose(object(t, c.Schema))
		if written(cleaned) != c.Cleaned {
			return reference.Different(c.Schema, written(cleaned), c.Cleaned)
		}
		want := ""
		if c.Want != nil {
			want = *c.Want
		}
		if got := argumentsRefusal("library_search", object(t, c.Arguments), object(t, c.Cleaned)); got != want {
			return reference.Different(c.Cleaned+" "+c.Arguments, got, want)
		}
		return nil
	})
}

func TestWhatIsAnsweredIsSaidAsPythonSaysIt(t *testing.T) {
	server := newStandIn(t)
	reference.Each(t, "answers", func(c struct {
		Tool       string   `json:"tool"`
		Served     []string `json:"served"`
		Arguments  string   `json:"arguments"`
		Structured bool     `json:"structured"`
		Result     string   `json:"result"`
		Sent       *string  `json:"sent"`
		Want       outcome  `json:"want"`
	}) error {
		server.serve(listingOf(c.Served), object(t, c.Result))
		client := server.client(slog.New(slog.DiscardHandler), nil)
		text, err := client.Call(context.Background(), c.Tool, object(t, c.Arguments), c.Structured)
		calls := server.calls()
		switch {
		case c.Sent == nil && len(calls) != 0:
			return reference.Different(c.Result, "a call", "none")
		case c.Sent != nil && (len(calls) != 1 || written(calls[0].arguments) != *c.Sent):
			return reference.Different(c.Result, calls, *c.Sent)
		}
		return c.Want.differs(c.Tool+" "+c.Arguments+" "+c.Result, text, err)
	})
}

func TestTheToolsAreThoseListedThatWATACalls(t *testing.T) {
	server := newStandIn(t)
	reference.Each(t, "tools", func(c struct {
		Listed string `json:"listed"`
		Want   string `json:"want"`
	}) error {
		listed, _ := read(t, c.Listed).([]any)
		server.serve(listed, nil)
		tools, err := server.client(slog.New(slog.DiscardHandler), nil).Tools(context.Background())
		if err != nil {
			return err
		}
		if written(tools) != c.Want {
			return reference.Different(c.Listed, written(tools), c.Want)
		}
		return nil
	})
}

func TestASourceIsWholeOrNothing(t *testing.T) {
	server := newStandIn(t)
	reference.Each(t, "source", func(c struct {
		Result string  `json:"result"`
		Want   outcome `json:"want"`
	}) error {
		server.serve(listingOf([]string{"library_get_source_code"}), object(t, c.Result))
		found, err := server.client(slog.New(slog.DiscardHandler), nil).Source(context.Background(), "a-slug")
		text := ""
		if err == nil {
			text = written(found)
		}
		return c.Want.differs(c.Result, text, err)
	})
}

func TestTheCallsOfAnHourAndTheAnswersKept(t *testing.T) {
	server := newStandIn(t)
	reference.Each(t, "limits", func(c struct {
		Steps []struct {
			At    reference.Float `json:"at"`
			Tool  string          `json:"tool"`
			Slug  string          `json:"slug"`
			Times int             `json:"times"`
			Asked int             `json:"asked"`
			Error *string         `json:"error"`
		} `json:"steps"`
	}) error {
		server.serve(listingOf([]string{"library_get_indicator", "library_search"}), pyjson.Obj("content", []any{}))
		client := server.client(slog.New(slog.DiscardHandler), nil)
		now := 0.0
		client.now = func() float64 { return now }
		for i, step := range c.Steps {
			now = float64(step.At)
			before := len(server.calls())
			var err error
			for number := range step.Times {
				given := pyjson.Obj("slug", step.Slug)
				if step.Times > 1 {
					given = pyjson.Obj("limit", number)
				}
				_, err = client.Call(context.Background(), step.Tool, given, false)
			}
			said, want := "", ""
			if err != nil {
				said = err.Error()
			}
			if step.Error != nil {
				want = *step.Error
			}
			if asked := len(server.calls()) - before; asked != step.Asked || said != want {
				return reference.Different("step "+strconv.Itoa(i), []any{asked, said}, []any{step.Asked, want})
			}
		}
		return nil
	})
}

func declaredAsPythonSaysIt(found Declared) *pyjson.Object {
	titles := []any{}
	for _, title := range found.AlertConditions {
		titles = append(titles, title)
	}
	return pyjson.Obj("alertconditions", titles, "alert_calls", found.AlertCalls, "strategy", found.Strategy)
}

func TestWhatASourceDeclares(t *testing.T) {
	reference.Each(t, "declared", func(c struct {
		Source string `json:"source"`
		Want   string `json:"want"`
	}) error {
		if got := written(declaredAsPythonSaysIt(declared(c.Source))); got != c.Want {
			return reference.Different(strconv.Quote(c.Source), got, c.Want)
		}
		return nil
	})
}

func TestWhatIsKeptOfACheck(t *testing.T) {
	reference.Each(t, "entry", func(c struct {
		Found   string          `json:"found"`
		Checked string          `json:"checked"`
		At      reference.Float `json:"at"`
		Want    string          `json:"want"`
	}) error {
		if got := written(entryOf(object(t, c.Found), object(t, c.Checked), float64(c.At))); got != c.Want {
			return reference.Different(c.Found+" "+c.Checked, got, c.Want)
		}
		return nil
	})
}

func TestWhoSignedInIsReadFromTheToken(t *testing.T) {
	reference.Each(t, "account", func(c struct {
		Token string `json:"token"`
		Want  string `json:"want"`
	}) error {
		if got := accountOf(read(t, c.Token)); got != c.Want {
			return reference.Different(c.Token, got, c.Want)
		}
		return nil
	})
}

// As the image's Python reads them: that of before 3.14.11 ended there, so the questions leave them out.
func TestPaddingBeforeTheEndOfATokenIsPassedOver(t *testing.T) {
	for token, want := range map[string]string{
		"head.eyJlbWF==pbCI6ICJBIE5hbWUif\nQ.sig":                                                 "A Name",
		"head.eyJuYW1lIjogIkEgTmFtZSJ=9.sig":                                                      "A Name",
		"head.eyJwcmVmZXJyZWR=fdX!Nlcm5hbWUiOiA1fQ==.sig":                                         "5",
		"head.eyJlbWFpbCI6ICJvcEBleGFtcGxlLmNvbSIsICJwcmVmZX==JyZWRfdXNlcm5hbWUiOiAiQSBOYW1lIn0=": "op@example.com",
	} {
		if got := accountOf(token); got != want {
			t.Errorf("%q is of %s, wanted %s", token, got, want)
		}
	}
}

func TestASignInIsBegunFromAPagesSiteAlone(t *testing.T) {
	reference.Each(t, "origin", func(c struct {
		Origin string `json:"origin"`
		Want   bool   `json:"want"`
	}) error {
		if got := anOrigin(c.Origin); got != c.Want {
			return reference.Different(strconv.Quote(c.Origin), got, c.Want)
		}
		return nil
	})
}

func TestAPastedAddressIsReadAsPythonReadsIt(t *testing.T) {
	reference.Each(t, "pasted", func(c struct {
		Address string            `json:"address"`
		Want    map[string]string `json:"want"`
	}) error {
		got := queryOf(c.Address)
		if len(got) != len(c.Want) {
			return reference.Different(strconv.Quote(c.Address), got, c.Want)
		}
		for name, value := range c.Want {
			if got[name] != value {
				return reference.Different(strconv.Quote(c.Address), got, c.Want)
			}
		}
		return nil
	})
}

func TestWhatTheAuthorisationServerAnswers(t *testing.T) {
	reference.Each(t, "server", func(c struct {
		Status     int    `json:"status"`
		Metadata   string `json:"metadata"`
		Registered string `json:"registered"`
		Want       struct {
			Client string   `json:"client"`
			Names  []string `json:"names"`
			Error  string   `json:"error"`
		} `json:"want"`
	}) error {
		signIn := NewSignIn(&memoryVault{})
		signIn.over(roundTrip(func(request *http.Request) (int, string) {
			if strings.HasSuffix(request.URL.Path, "oauth-authorization-server") {
				return c.Status, c.Metadata
			}
			return http.StatusOK, c.Registered
		}))
		address, err := signIn.Begin(context.Background(), "https://admin.example")
		asked := c.Metadata + " " + c.Registered + " " + strconv.Itoa(c.Status)
		if c.Want.Error != "" {
			if err == nil || err.Error() != c.Want.Error {
				return reference.Different(asked, err, c.Want.Error)
			}
			return nil
		}
		if err != nil {
			return reference.Different(asked, err, c.Want.Client)
		}
		parsed, err := url.Parse(address)
		if err != nil {
			return err
		}
		var names []string
		for _, pair := range strings.Split(parsed.RawQuery, "&") {
			name, _, _ := strings.Cut(pair, "=")
			names = append(names, name)
		}
		if client := parsed.Query().Get("client_id"); client != c.Want.Client || !slices.Equal(names, c.Want.Names) {
			return reference.Different(asked, []any{client, names}, []any{c.Want.Client, c.Want.Names})
		}
		return nil
	})
}

type ids struct {
	scripts []pine.Script
	rules   []pine.Rule
}

func (i ids) All() []pine.Script         { return i.scripts }
func (i ids) Load() (pine.Loaded, error) { return pine.Loaded{Rules: i.rules}, nil }

type originsOf struct{ all *pyjson.Object }

func (o originsOf) All() *pyjson.Object { return o.all }

type summariesOf struct {
	slugs []string
	said  *pyjson.Object
}

func (s summariesOf) Slugs() []string                    { return s.slugs }
func (s summariesOf) Summary(slug string) *pyjson.Object { return s.said.In(slug) }

type backtests struct {
	runs  []*pyjson.Object
	paper *pyjson.Object
}

func (b backtests) Listed() []*pyjson.Object  { return b.runs }
func (b backtests) Paper(bool) *pyjson.Object { return b.paper }

func TestWhatWATAKnowsOfTheIndicators(t *testing.T) {
	reference.Each(t, "known", func(c struct {
		Origins string `json:"origins"`
		Scripts []struct {
			ID      string  `json:"id"`
			Name    string  `json:"name"`
			MadeBy  *string `json:"made_by"`
			Version int     `json:"version"`
		} `json:"scripts"`
		Rules []struct {
			ID     string  `json:"id"`
			Name   string  `json:"name"`
			Mode   string  `json:"mode"`
			MadeBy *string `json:"made_by"`
			Script struct {
				ID string `json:"id"`
			} `json:"script"`
		} `json:"rules"`
		Runs      *string  `json:"runs"`
		Paper     string   `json:"paper"`
		Compat    string   `json:"compat"`
		Checked   []string `json:"checked"`
		Summaries string   `json:"summaries"`
		Verdicts  string   `json:"verdicts"`
		Asked     []string `json:"asked"`
		Whole     bool     `json:"whole"`
		Want      string   `json:"want"`
	}) error {
		folder := t.TempDir()
		for name, content := range map[string]string{compatFile: c.Compat, "verdicts.json": c.Verdicts} {
			if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
				return err
			}
		}
		text := func(given *string) string {
			if given == nil {
				return ""
			}
			return *given
		}
		kept := ids{}
		for _, one := range c.Scripts {
			kept.scripts = append(kept.scripts, pine.Script{ID: one.ID, Name: one.Name, MadeBy: text(one.MadeBy), Version: one.Version})
		}
		for _, one := range c.Rules {
			kept.rules = append(kept.rules, pine.Rule{ID: one.ID, Name: one.Name, Mode: pine.Mode(one.Mode),
				MadeBy: text(one.MadeBy), Script: pine.Pin{ID: one.Script.ID}})
		}
		knowledge := Knowledge{
			Scripts: kept, Rules: kept, Origins: originsOf{object(t, c.Origins)}, Compat: NewStore(folder), Agent: folder,
			Checks: summariesOf{c.Checked, object(t, c.Summaries)},
		}
		runs := backtests{paper: object(t, c.Paper)}
		if c.Runs != nil {
			knowledge.BacktestsOn = true
			listed, _ := read(t, *c.Runs).([]any)
			for _, one := range listed {
				run, _ := one.(*pyjson.Object)
				runs.runs = append(runs.runs, run)
			}
		}
		knowledge.Runs = runs
		known, err := knowledge.Known(c.Asked, c.Whole)
		if err != nil {
			return err
		}
		if got := written(known); got != c.Want {
			return reference.Different(c.Origins, got, c.Want)
		}
		return nil
	})
}
