package study

import (
	"errors"
	"testing"

	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres/postgrestest"
	"github.com/IOITI/wata/internal/pyjson"
)

// Whoever reads an answer takes it for the script's: a database that refuses, as a copy does that the leader writes to meanwhile,
// is none.
func TestADatabaseThatRefusesIsNoAnswer(t *testing.T) {
	db := postgrestest.New(t).Open(t, nil)
	_, refused := db.Holds(t.Context(), "no place of its log")
	if answer, err := Failed(refused); refused == nil || answer != nil || !errors.Is(err, refused) {
		t.Errorf("%v gives %v, %v", refused, answer, err)
	}
	answer, err := Failed(&runner.Down{Why: "it was too long"})
	if err != nil || pyjson.Truthy(answer.Get("ok")) || answer.In("error").Text("message") != "The script did not finish: it was too long" {
		t.Errorf("a script's own failure: %v, %v", answer, err)
	}
}
