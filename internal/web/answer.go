package web

import (
	"net/http"
	"strconv"

	"github.com/IOITI/wata/internal/pyjson"
)

// answered is how an answer is written: no blank, letters as they are, and no number that JSON has not.
var answered = pyjson.Style{Compact: true, Unicode: true, Finite: true}

func write(w http.ResponseWriter, r *http.Request, status int, answer any) error {
	if by, is := answer.(http.Handler); is {
		by.ServeHTTP(w, r)
		return nil
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return nil
	}
	text, err := pyjson.Marshal(answer, answered)
	if err != nil {
		return err
	}
	(&Content{Status: status, Type: "application/json", Body: text}).ServeHTTP(w, r)
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	text, err := pyjson.Marshal(value, answered)
	if err != nil {
		failed(w)
		return
	}
	(&Content{Status: status, Type: "application/json", Body: text}).ServeHTTP(w, nil)
}

// Content is an answer made of bytes: a file, or JSON its route wrote itself.
type Content struct {
	Status  int // 200 unless given
	Type    string
	Headers map[string]string
	Body    []byte
}

func (c *Content) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	header := w.Header()
	for name, value := range c.Headers {
		header.Set(name, value)
	}
	if c.Type != "" {
		header.Set("Content-Type", c.Type)
	}
	header.Set("Content-Length", strconv.Itoa(len(c.Body)))
	if c.Status != 0 {
		w.WriteHeader(c.Status)
	}
	_, _ = w.Write(c.Body)
}

// JSON is a value answered with another status than its route's, or with headers.
func JSON(status int, value any, headers map[string]string) (http.Handler, error) {
	text, err := pyjson.Marshal(value, answered)
	if err != nil {
		return nil, err
	}
	return &Content{Status: status, Type: "application/json", Headers: headers, Body: text}, nil
}

// Redirect sends the browser elsewhere, by a GET.
func Redirect(to string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", to)
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusSeeOther)
	})
}
