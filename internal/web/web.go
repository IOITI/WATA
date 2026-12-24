// Package web is how a service of WATA is asked things over HTTP, and how it answers.
//
// A route says what it takes as a struct: what is in its path, its query and its body, each with its bounds. A request
// that is not so is refused before the route sees it, in the words of FastAPI and of pydantic, which the console, Claude
// and the operator's own scripts have read until now. The rest is the route's: it answers a value, written as JSON, or a
// refusal.
//
//	type asked struct {
//		Status *string      `query:"status" pattern:"^(open|closed)$"`
//		From   *pytime.Date `query:"from"`
//		Limit  int64        `query:"limit" default:"200" ge:"1" le:"2000"`
//	}
//
//	server.Get("/api/positions", func(r *http.Request, in *asked) (any, error) { … })
//
// What a field's tags mean is said by Shape.
package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
)

// Refusal is a request answered with why it is not: a status, and what the page shows of it.
type Refusal struct {
	Status  int
	Detail  any            // a sentence, but for a request that was not as its route takes it: what is wrong with each part
	More    *pyjson.Object // keys beside "detail", for the pages that read some
	Headers map[string]string
}

// Refuse is a refusal said in a sentence.
func Refuse(status int, detail string) *Refusal { return &Refusal{Status: status, Detail: detail} }

// With adds a key beside the detail.
func (r *Refusal) With(key string, value any) *Refusal {
	if r.More == nil {
		r.More = &pyjson.Object{}
	}
	r.More.Set(key, value)
	return r
}

// Saying adds a header.
func (r *Refusal) Saying(header, value string) *Refusal {
	if r.Headers == nil {
		r.Headers = map[string]string{}
	}
	r.Headers[header] = value
	return r
}

func (r *Refusal) Error() string {
	if said, is := r.Detail.(string); is {
		return said
	}
	return string(pyjson.MustMarshal(r.Detail, answered))
}

// ServeHTTP answers it.
func (r *Refusal) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	for name, value := range r.Headers {
		w.Header().Set(name, value)
	}
	said := pyjson.Obj("detail", r.Detail)
	for key, value := range r.More.All() {
		said.Set(key, value)
	}
	writeJSON(w, r.Status, said)
}

// Guard lets a request through or refuses it, before anything it brings is read.
type Guard func(r *http.Request) error

// Server answers the requests of a service with the first of its routes that one matches, in the order they were given.
type Server struct {
	Group

	routes []*route
	log    *slog.Logger
	refuse func(error) *Refusal
	last   http.Handler
}

// NewServer is a server without a route. refuse says how the errors of the service's own packages are answered: nil for
// one it does not know, which is a fault of ours, logged and answered 500.
func NewServer(log *slog.Logger, refuse func(error) *Refusal) *Server {
	s := &Server{log: log, refuse: refuse}
	s.Group = Group{server: s}
	return s
}

// Otherwise answers what no route matches; "Not Found" without it.
func (s *Server) Otherwise(handler http.Handler) { s.last = handler }

// Reads are the paths a GET is answered at, as they were declared.
func (s *Server) Reads() (paths []string) {
	for _, one := range s.routes {
		if one.method == http.MethodGet {
			paths = append(paths, one.path)
		}
	}
	return paths
}

// Group are routes behind the same guards.
type Group struct {
	server *Server
	guards []Guard
}

// Behind are routes behind these guards too, asked after the group's own and in order.
func (g Group) Behind(guards ...Guard) Group {
	return Group{g.server, append(slices.Clip(g.guards), guards...)}
}

// Handler answers a request, whose parts were read and are as its route takes them: with a value written as JSON, with
// an http.Handler that answers by itself (Content, Events, a redirection), or with why it does not.
type Handler[In any] func(r *http.Request, in *In) (any, error)

// Get, Post, Put, Patch and Delete add a route, answered 200, or the status given. A path names its parts in braces;
// {name:path} takes the slashes of all that is left.
func (g Group) Get[In any](path string, handler Handler[In], status ...int) {
	add(g, http.MethodGet, path, handler, status)
}

func (g Group) Post[In any](path string, handler Handler[In], status ...int) {
	add(g, http.MethodPost, path, handler, status)
}

func (g Group) Put[In any](path string, handler Handler[In], status ...int) {
	add(g, http.MethodPut, path, handler, status)
}

func (g Group) Patch[In any](path string, handler Handler[In], status ...int) {
	add(g, http.MethodPatch, path, handler, status)
}

func (g Group) Delete[In any](path string, handler Handler[In], status ...int) {
	add(g, http.MethodDelete, path, handler, status)
}

func add[In any](g Group, method, path string, handler Handler[In], status []int) {
	takes := shapeOf[In](path)
	made := &route{method: method, path: path, parts: partsOf(path), guards: g.guards, takes: takes, status: http.StatusOK}
	if len(status) > 0 {
		made.status = status[0]
	}
	made.serve = func(w http.ResponseWriter, r *http.Request, named map[string]string) error {
		var in In
		if err := takes.request(r, named, &in); err != nil {
			return err
		}
		ctx, end := whole(r.Context())
		defer end() // once the answer is written: a stream's producer lives as long as it, and it hears the browser leave by r
		answer, err := handler(r.WithContext(ctx), &in)
		if err != nil {
			return err
		}
		return write(w, r, made.status, answer)
	}
	g.server.routes = append(g.server.routes, made)
}

// Exactly hands one path, by whatever method, to a handler of its own, behind the group's guards.
func (g Group) Exactly(path string, handler http.Handler) {
	g.server.routes = append(g.server.routes, &route{
		parts: partsOf(path), guards: g.guards,
		serve: func(w http.ResponseWriter, r *http.Request, _ map[string]string) error {
			handler.ServeHTTP(w, r)
			return nil
		},
	})
}

// Mount hands everything under a path to a handler of its own, behind the group's guards.
func (g Group) Mount(path string, handler http.Handler) {
	g.server.routes = append(g.server.routes, &route{
		parts: append(partsOf(path), part{name: "rest", rest: true}), guards: g.guards,
		serve: func(w http.ResponseWriter, r *http.Request, _ map[string]string) error {
			handler.ServeHTTP(w, r)
			return nil
		},
	})
}

type route struct {
	method string // any when empty
	path   string
	parts  []part
	guards []Guard
	takes  *shape
	status int
	serve  func(w http.ResponseWriter, r *http.Request, named map[string]string) error
}

// part is a piece of a path between two slashes: what it is, or the name it is given.
type part struct {
	text, name string
	rest       bool // all that is left, slashes included
}

func partsOf(path string) []part {
	pieces := strings.Split(path, "/")[1:]
	parts := make([]part, len(pieces))
	for i, piece := range pieces {
		name, named := strings.CutPrefix(piece, "{")
		if !named {
			parts[i] = part{text: piece}
			continue
		}
		name, rest := strings.CutSuffix(strings.TrimSuffix(name, "}"), ":path")
		parts[i] = part{name: name, rest: rest}
	}
	return parts
}

// matches gives what a path names, when it is the route's.
func (one *route) matches(path string) (named map[string]string, is bool) {
	path, rooted := strings.CutPrefix(path, "/")
	if !rooted {
		return nil, false
	}
	for i, part := range one.parts {
		if part.rest {
			return with(named, part.name, path), true
		}
		piece, left, more := strings.Cut(path, "/")
		if more == (i == len(one.parts)-1) {
			return nil, false
		}
		if part.name == "" && piece != part.text || part.name != "" && piece == "" {
			return nil, false
		}
		if part.name != "" {
			named = with(named, part.name, piece)
		}
		path = left
	}
	return named, true
}

func with(named map[string]string, name, value string) map[string]string {
	if named == nil {
		named = map[string]string{}
	}
	named[name] = value
	return named
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if what := recover(); what != nil {
			if what == http.ErrAbortHandler { //nolint:errorlint // the value net/http panics with
				panic(what)
			}
			s.log.Error("A request could not be answered", "path", r.URL.Path, "fault", fmt.Sprintf("%v\n%s", what, debug.Stack()))
			failed(w)
		}
	}()
	if err := s.answer(w, r); err != nil {
		s.refused(w, r, err)
	}
}

func (s *Server) answer(w http.ResponseWriter, r *http.Request) error {
	var other []string
	for _, one := range s.routes {
		named, is := one.matches(r.URL.Path)
		if !is {
			continue
		}
		if one.method != "" && one.method != r.Method {
			other = append(other, one.method)
			continue
		}
		for _, guard := range one.guards {
			if err := guard(r); err != nil {
				return err
			}
		}
		return one.serve(w, r, named)
	}
	if len(other) > 0 {
		// The first route of that path says which method it takes, as the others' are not looked at.
		return &Refusal{Status: http.StatusMethodNotAllowed, Detail: "Method Not Allowed", Headers: map[string]string{"Allow": other[0]}}
	}
	if elsewhere, is := s.slashed(r.URL.Path); is {
		moved := *r.URL
		moved.Path, moved.RawPath = elsewhere, ""
		moved.Host, moved.Scheme = r.Host, scheme(r)
		w.Header().Set("Location", moved.String())
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusTemporaryRedirect)
		return nil
	}
	if s.last != nil {
		s.last.ServeHTTP(w, r)
		return nil
	}
	return Refuse(http.StatusNotFound, "Not Found")
}

// slashed is the path a route has, when the one asked for has a slash at its end too many, or too few.
func (s *Server) slashed(path string) (string, bool) {
	if path == "/" {
		return "", false
	}
	elsewhere := path + "/"
	if strings.HasSuffix(path, "/") {
		elsewhere = strings.TrimRight(path, "/")
	}
	return elsewhere, slices.ContainsFunc(s.routes, func(one *route) bool {
		_, is := one.matches(elsewhere)
		return is
	})
}

func scheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

func (s *Server) refused(w http.ResponseWriter, r *http.Request, err error) {
	if refusal, is := errors.AsType[*Refusal](err); is {
		refusal.ServeHTTP(w, r)
		return
	}
	if s.refuse != nil {
		if refusal := s.refuse(err); refusal != nil {
			refusal.ServeHTTP(w, r)
			return
		}
	}
	if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
		return // whoever asked has left
	}
	s.log.Error("A request could not be answered", "path", r.URL.Path, "error", err)
	failed(w)
}

func failed(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = w.Write([]byte("Internal Server Error"))
}
