package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// answered is how an answer is written: no blank, letters as they are, no number that JSON has not, and the text of a day
// or of a moment.
var answered = pyjson.Style{Compact: true, Unicode: true, Finite: true, Default: dated}

func dated(value any) (any, error) {
	switch value := value.(type) {
	case time.Time:
		return pytime.ISO(value), nil
	case pytime.Date:
		return value.String(), nil
	}
	return nil, fmt.Errorf("a %T cannot be answered", value)
}

// asJSON writes an answer. One with half a pair of UTF-16 in a text has no form in UTF-8, and cannot be answered: Python
// fails there too.
func asJSON(value any) ([]byte, error) {
	text, err := pyjson.Marshal(value, answered)
	if err == nil && !utf8.Valid(text) {
		return nil, errors.New("half a pair of UTF-16 cannot be answered")
	}
	return text, err
}

func write(w http.ResponseWriter, r *http.Request, status int, answer any) error {
	if by, is := answer.(http.Handler); is {
		by.ServeHTTP(w, r)
		return nil
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return nil
	}
	text, err := asJSON(answer)
	if err != nil {
		return err
	}
	(&Content{Status: status, Type: "application/json", Body: text}).ServeHTTP(w, r)
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	text, err := asJSON(value)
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
	text, err := asJSON(value)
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
