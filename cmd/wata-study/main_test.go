package main

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/IOITI/wata/internal/pine/runner"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/research/study"
)

// A database that fails, as a copy does that the leader writes to meanwhile, says nothing of the script. Nor does a runner that the
// kernel stopped, whose answer is given all the same.
func TestWhatIsTheFaultOfTheServer(t *testing.T) {
	db, err := postgres.Open("postgresql://wata@127.0.0.1:1/wata", postgres.Options{Max: 1}, slog.New(slog.DiscardHandler)) // nobody is there
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, refused := db.Holds(t.Context(), "0/1")
	stopped := &runner.Down{Why: "The Pine runner ended (exit code -9): stopped by the kernel (SIGKILL), most likely for memory: the admin's children are the first it stops"}
	if !fault(refused) || !fault(stopped) {
		t.Errorf("a database that failed (%v), or a runner that the kernel stopped, passes for the script's", refused)
	}
	if answer, err := (&study.Study{Fault: fault}).Failed(refused); answer != nil || !errors.Is(err, refused) {
		t.Errorf("%v, %v", answer, err)
	}
	answer, err := (&study.Study{Fault: fault}).Failed(stopped)
	if err != nil || pyjson.Truthy(answer.Get("ok")) {
		t.Errorf("%v, %v", answer, err)
	}
	for _, one := range []error{nil, errors.New("There is no such asset."), &runner.Down{Why: "it was too long"}, &runner.Down{Why: "The Pine runner ended (exit code 3): ended with code 3"}} {
		if fault(one) {
			t.Errorf("%v is not the server's fault", one)
		}
	}
}
