package web

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
	"github.com/IOITI/wata/internal/reference"
)

type texts struct {
	Plain   string  `query:"plain" default:"none"`
	Needed  string  `query:"needed" max_length:"5"`
	Short   *string `query:"short" max_length:"5"`
	Between *string `query:"between" min_length:"2" max_length:"4"`
	Status  *string `query:"status" pattern:"^(open|closed)$"`
	Order   string  `query:"order" default:"asc" pattern:"^(asc|desc)$"`
	From    *string `query:"from"`
}

type numbers struct {
	Limit  int64    `query:"limit" default:"200" ge:"1" le:"2000"`
	Offset int64    `query:"offset" default:"0" ge:"0"`
	Whole  *int64   `query:"whole"`
	Least  *int64   `query:"least" ge:"1"`
	Above  *float64 `query:"above" gt:"0"`
	Share  float64  `query:"share" default:"0.5" ge:"0.1" le:"5"`
	On     bool     `query:"on" default:"false"`
}

type days struct {
	Day  pytime.Date  `path:"day"`
	From *pytime.Date `query:"from"`
	To   *pytime.Date `query:"to"`
}

type lists struct {
	Ref   *[]string `query:"ref"`
	About []string  `query:"about" default:"[]" max_length:"3"`
	Few   *[]string `query:"few" max_length:"2"`
}

type pin struct {
	ID      string `json:"id" max_length:"12"`
	Version int64  `json:"version" ge:"1"`
}

type everything struct {
	Name     string            `json:"name" max_length:"8"`
	Path     string            `json:"path" default:"/" min_length:"1" max_length:"6" pattern:"^/"`
	Revision int64             `json:"revision"`
	Mode     string            `json:"mode" default:"off" oneof:"off shadow live"`
	Kind     *string           `json:"kind" oneof:"autopilot"`
	Days     *int64            `json:"days" ge:"0" le:"30"`
	Percent  float64           `json:"percent" default:"1.5" ge:"0.1" le:"5"`
	Amount   *float64          `json:"amount" ge:"1000" le:"1000000"`
	On       bool              `json:"on"`
	Off      *bool             `json:"off"`
	From     *pytime.Date      `json:"from"`
	Tags     *[]string         `json:"tags"`
	IDs      []string          `json:"ids" min_length:"1" max_length:"3"`
	Horizons *[]int64          `json:"horizons"`
	Pin      pin               `json:"pin"`
	Pins     []pin             `json:"pins" default:"[]" max_length:"2"`
	Other    *pin              `json:"other"`
	Config   *pyjson.Object    `json:"config"`
	Parts    *pyjson.Object    `json:"parts" values:"string" default:"{}"`
	Kept     *pyjson.Object    `json:"kept" values:"integer" default:"{}"`
	Rows     *[]*pyjson.Object `json:"rows" max_length:"2"`
	Value    any               `json:"value"`
	Given    Given
}

type nothing struct{}

func (p pin) object() *pyjson.Object { return pyjson.Obj("id", p.ID, "version", p.Version) }

func orNull[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

func dayOrNull(value *pytime.Date) any {
	if value == nil {
		return nil
	}
	return value.String()
}

// theApp are the routes of conformance/reference/web.py.
func theApp(t *testing.T) *Server {
	s := NewServer(slog.New(slog.DiscardHandler), nil)
	s.Get("/texts", func(_ *http.Request, in *texts) (any, error) {
		return pyjson.Obj("plain", in.Plain, "needed", in.Needed, "short", orNull(in.Short), "between", orNull(in.Between),
			"status", orNull(in.Status), "order", in.Order, "from", orNull(in.From)), nil
	})
	s.Get("/numbers", func(_ *http.Request, in *numbers) (any, error) {
		return pyjson.Obj("limit", in.Limit, "offset", in.Offset, "whole", orNull(in.Whole), "least", orNull(in.Least),
			"above", orNull(in.Above), "share", in.Share, "on", in.On), nil
	})
	s.Get("/days/{day}", func(_ *http.Request, in *days) (any, error) {
		return pyjson.Obj("day", in.Day.String(), "from", dayOrNull(in.From), "to", dayOrNull(in.To)), nil
	})
	s.Get("/lists", func(_ *http.Request, in *lists) (any, error) {
		return pyjson.Obj("ref", orNull(in.Ref), "about", in.About, "few", orNull(in.Few)), nil
	})
	s.Get("/places/{place}/of/{count}", func(_ *http.Request, in *struct {
		Place string `path:"place"`
		Count int64  `path:"count"`
	}) (any, error) {
		return pyjson.Obj("place", in.Place, "count", in.Count), nil
	})
	s.Post("/everything", func(_ *http.Request, in *struct {
		Body everything `body:"json"`
	}) (any, error) {
		return in.Body.object(), nil
	})
	s.Post("/pins/{pin}", func(_ *http.Request, in *struct {
		Pin   string `path:"pin"`
		Force bool   `query:"force" default:"false"`
		Body  pin    `body:"json"`
	}) (any, error) {
		return pyjson.Obj("pin", in.Pin, "id", in.Body.ID, "version", in.Body.Version, "force", in.Force), nil
	}, http.StatusCreated)
	s.Put("/object", func(_ *http.Request, in *struct {
		Body *pyjson.Object `body:"json"`
	}) (any, error) {
		return in.Body, nil
	})
	s.Put("/maybe-object", func(_ *http.Request, in *struct {
		Body *pyjson.Object `body:"json" default:"{}"`
	}) (any, error) {
		return in.Body, nil
	})
	s.Patch("/maybe", func(_ *http.Request, in *struct {
		Body *pin `body:"json"`
	}) (any, error) {
		if in.Body == nil {
			return nil, nil
		}
		return in.Body.object(), nil
	})
	s.Put("/file", func(_ *http.Request, in *struct {
		File *multipart.FileHeader `form:"file"`
	}) (any, error) {
		return pyjson.Obj("name", in.File.Filename, "size", in.File.Size), nil
	})
	s.Delete("/pins/{pin}", func(*http.Request, *struct {
		Pin string `path:"pin"`
	}) (any, error) {
		return nil, nil
	}, http.StatusNoContent)
	s.Get("/refused/{status}", func(_ *http.Request, in *struct {
		Status int64 `path:"status"`
	}) (any, error) {
		refusal := Refuse(int(in.Status), "No, « thank you »")
		if in.Status == http.StatusTooManyRequests {
			refusal.Headers = map[string]string{"Retry-After": "5"}
		}
		return nil, refusal
	})
	private := s.Behind(func(r *http.Request) error {
		if r.Header.Get("X-Session") == "" {
			return Refuse(http.StatusUnauthorized, "Not signed in")
		}
		return nil
	})
	private.Get("/private/{number}", func(_ *http.Request, in *struct {
		Number int64 `path:"number"`
	}) (any, error) {
		return pyjson.Obj("number", in.Number), nil
	})
	return s
}

func (e *everything) object() *pyjson.Object {
	pins, horizons, rows, other := []*pyjson.Object{}, orNull(e.Horizons), orNull(e.Rows), any(nil)
	for _, one := range e.Pins {
		pins = append(pins, one.object())
	}
	if e.Other != nil {
		other = e.Other.object()
	}
	return pyjson.Obj("name", e.Name, "path", e.Path, "revision", e.Revision, "mode", e.Mode, "kind", orNull(e.Kind), "days", orNull(e.Days),
		"percent", e.Percent, "amount", orNull(e.Amount), "on", e.On, "off", orNull(e.Off), "from", dayOrNull(e.From), "tags", orNull(e.Tags),
		"ids", e.IDs, "horizons", horizons, "pin", e.Pin.object(), "pins", pins, "other", other, "config", e.Config, "parts", e.Parts,
		"kept", e.Kept, "rows", rows, "value", e.Value, "given", slices.Sorted(maps.Keys(e.Given)))
}

func TestARequestIsAnsweredAsFastAPIAnswersIt(t *testing.T) {
	type question struct {
		Method  string            `json:"method"`
		Target  string            `json:"target"`
		Headers map[string]string `json:"headers"`
		Body    *string           `json:"body"`
		Status  int               `json:"status"`
		Said    map[string]string `json:"said"`
		Answer  string            `json:"answer"`
	}
	app := theApp(t)
	reference.Each(t, "requests", func(c question) error {
		target, err := url.Parse("http://admin.test" + c.Target)
		if err != nil {
			return err
		}
		r := httptest.NewRequest(c.Method, "http://admin.test/", nil)
		r.URL.Path, r.URL.RawPath, r.URL.RawQuery = target.Path, target.RawPath, target.RawQuery
		if c.Body != nil {
			r = httptest.NewRequest(c.Method, "http://admin.test/", strings.NewReader(*c.Body))
			r.URL.Path, r.URL.RawPath, r.URL.RawQuery = target.Path, target.RawPath, target.RawQuery
		}
		for name, value := range c.Headers {
			r.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		asked := fmt.Sprintf("%s %s %v %s", c.Method, c.Target, c.Headers, orNull(c.Body))
		if w.Code != c.Status {
			return reference.Different(asked, fmt.Sprint(w.Code, " ", w.Body), fmt.Sprint(c.Status, " ", c.Answer))
		}
		answer := w.Body.String()
		if c.Method == http.MethodHead {
			answer = ""
		}
		if answer != c.Answer {
			return reference.Different(asked, answer, c.Answer)
		}
		for _, name := range []string{"content-type", "allow", "location", "retry-after", "content-length"} {
			if w.Code == http.StatusNoContent {
				break // Python says of what kind the nothing it answers is
			}
			if got := w.Header().Get(name); got != c.Said[name] {
				return reference.Different(asked+": "+name, got, c.Said[name])
			}
		}
		return nil
	})
}

func TestAHeaderIsReadAsItComes(t *testing.T) {
	reference.Each(t, "headers", func(c struct {
		Sent  []string `json:"sent"` // each byte a letter of Latin-1
		Value *string  `json:"value"`
	}) error {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		for _, value := range c.Sent {
			var raw []byte
			for _, letter := range value {
				raw = append(raw, byte(letter))
			}
			r.Header.Add("X-Asked", string(raw))
		}
		value, sent := Header(r, "x-asked")
		if sent != (c.Value != nil) || sent && value != *c.Value {
			return reference.Different(fmt.Sprint(c.Sent), value, c.Value)
		}
		return nil
	})
}

func TestAQueryIsReadAsItComes(t *testing.T) {
	app := theApp(t)
	reference.Each(t, "queries", func(c struct {
		Query  string `json:"query"`
		Status int    `json:"status"`
		Answer string `json:"answer"`
	}) error {
		r := httptest.NewRequest(http.MethodGet, "/texts", nil)
		r.URL.RawQuery = c.Query
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != c.Status || w.Body.String() != c.Answer {
			return reference.Different(c.Query, fmt.Sprint(w.Code, " ", w.Body), fmt.Sprint(c.Status, " ", c.Answer))
		}
		return nil
	})
}

func TestWhatNoTextHoldsIsNotAnswered(t *testing.T) {
	s := NewServer(slog.New(slog.DiscardHandler), nil)
	given := func(r *http.Request) any {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		value, err := pyjson.Unmarshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	s.Put("/given", func(r *http.Request, _ *nothing) (any, error) { return given(r), nil })
	s.Put("/told", func(r *http.Request, _ *nothing) (any, error) { return JSON(http.StatusOK, given(r), nil) })
	s.Put("/refused", func(r *http.Request, _ *nothing) (any, error) {
		return nil, &Refusal{Status: http.StatusConflict, Detail: given(r)}
	})
	reference.Each(t, "unwritable", func(c struct {
		Body   string `json:"body"`
		Status int    `json:"status"`
		Kind   string `json:"kind"`
		Answer string `json:"answer"`
	}) error {
		for _, path := range []string{"/given", "/told", "/refused"} {
			status, answer := c.Status, c.Answer
			if path == "/refused" && status == http.StatusOK {
				status, answer = http.StatusConflict, `{"detail":`+answer+`}`
			}
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, path, strings.NewReader(c.Body)))
			if got := w.Header().Get("Content-Type"); w.Code != status || w.Body.String() != answer || got != c.Kind {
				return reference.Different(path+" "+c.Body, fmt.Sprint(w.Code, " ", got, " ", w.Body), fmt.Sprint(status, " ", c.Kind, " ", answer))
			}
		}
		return nil
	})
}

func TestTheRoutesSayWhatTheyTakeAsFastAPIDoes(t *testing.T) {
	described := map[string]string{}
	for _, route := range theApp(t).Described() {
		name := fmt.Sprintf("%s %s", route.Get("method"), route.Get("path"))
		described[name] = string(pyjson.MustMarshal(route, pyjson.Style{SortKeys: true, Unicode: true}))
	}
	reference.Each(t, "routes", func(c struct {
		Route     string `json:"route"`
		Described string `json:"described"`
	}) error {
		if described[c.Route] != c.Described {
			return reference.Different(c.Route, described[c.Route], c.Described)
		}
		delete(described, c.Route)
		return nil
	})
	if !t.Failed() && len(described) > 0 {
		t.Errorf("Python has no such routes: %v", slices.Collect(maps.Keys(described)))
	}
}

func TestAnAnswerMayBeItsOwn(t *testing.T) {
	s := NewServer(slog.New(slog.DiscardHandler), nil)
	s.Get("/elsewhere", func(*http.Request, *nothing) (any, error) { return Redirect("/system?saxo=handed-over"), nil })
	s.Get("/later", func(*http.Request, *nothing) (any, error) {
		return JSON(http.StatusTooManyRequests, pyjson.Obj("detail", "Too many"), map[string]string{"Retry-After": "9"})
	})
	s.Get("/unsaid", func(*http.Request, *nothing) (any, error) { return math.NaN(), nil })
	s.Get("/more", func(*http.Request, *nothing) (any, error) {
		return nil, &Refusal{Status: http.StatusNotFound, Detail: "No such backtest", More: pyjson.Obj("replaced", "a1")}
	})
	s.Mount("/assets", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.URL.Path) }))
	for path, want := range map[string]string{
		"/elsewhere":      "303 /system?saxo=handed-over ",
		"/later":          `429 9 {"detail":"Too many"}`,
		"/unsaid":         "500  Internal Server Error",
		"/more":           `404  {"detail":"No such backtest","replaced":"a1"}`,
		"/assets/a/b.js":  "200  /assets/a/b.js",
		"/assets/":        "200  /assets/",
		"/assetsnot/b.js": `404  {"detail":"Not Found"}`,
	} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if got := fmt.Sprintf("%d %s%s %s", w.Code, w.Header().Get("Location"), w.Header().Get("Retry-After"), w.Body); got != want {
			t.Errorf("%s: %s, wanted %s", path, got, want)
		}
	}
}

func TestAnErrorTheServiceKnowsIsAnsweredItsWayAndAnotherIsAFault(t *testing.T) {
	known := errors.New("the database is away")
	s := NewServer(slog.New(slog.DiscardHandler), func(err error) *Refusal {
		if errors.Is(err, known) {
			return Refuse(http.StatusServiceUnavailable, "The database is unavailable")
		}
		return nil
	})
	s.Get("/known", func(*http.Request, *nothing) (any, error) { return nil, fmt.Errorf("reading: %w", known) })
	s.Get("/unknown", func(*http.Request, *nothing) (any, error) { return nil, errors.New("a fault") })
	s.Get("/panic", func(*http.Request, *nothing) (any, error) { panic("a fault") })
	s.Otherwise(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for path, want := range map[string]string{
		"/known":    `503 {"detail":"The database is unavailable"}`,
		"/unknown":  "500 Internal Server Error",
		"/panic":    "500 Internal Server Error",
		"/anything": "418 ",
	} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if got := fmt.Sprintf("%d %s", w.Code, w.Body); got != want {
			t.Errorf("%s: %s, wanted %s", path, got, want)
		}
	}
}
