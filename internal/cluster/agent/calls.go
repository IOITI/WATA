package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// What the agents, and the operator's commands, ask of an agent: a request and an answer in JSON.

const (
	mostSaid   = 4 << 20
	mostListed = 64 << 20
)

// refusal is an answer that says no, in a sentence.
type refusal struct {
	status int
	words  string
}

func (r *refusal) Error() string { return r.words }

func reply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func refuse(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func read(w http.ResponseWriter, r *http.Request, into any) bool { return readOf(w, r, into, mostSaid) }

// readOf reads a request that may be this long.
func readOf(w http.ResponseWriter, r *http.Request, into any, most int64) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, most)).Decode(into); err != nil {
		refuse(w, http.StatusBadRequest, errors.New("The request cannot be read."))
		return false
	}
	return true
}

func call(ctx context.Context, client *http.Client, path string, asked, into any) error {
	return callOf(ctx, client, path, asked, into, mostSaid)
}

// callOf is a call whose answer may be this long.
func callOf(ctx context.Context, client *http.Client, path string, asked, into any, most int64) error {
	text, err := json.Marshal(asked)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://wata"+path, bytes.NewReader(text))
	if err != nil {
		return err
	}
	answer, err := client.Do(r)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return refusedBy(answer.StatusCode, io.LimitReader(answer.Body, mostSaid))
	}
	said, err := io.ReadAll(io.LimitReader(answer.Body, most))
	if err != nil || into == nil {
		return err
	}
	return json.Unmarshal(said, into)
}

func refusedBy(status int, body io.Reader) error {
	var no struct {
		Error string `json:"error"`
	}
	if json.NewDecoder(body).Decode(&no) != nil || no.Error == "" {
		no.Error = fmt.Sprintf("The agent refused (%d).", status)
	}
	return &refusal{status, no.Error}
}
