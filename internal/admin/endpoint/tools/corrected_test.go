package tools

import (
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

func TestLessThanNoRandomEntriesCostsItsDays(t *testing.T) {
	for repetitions, want := range map[int]int64{-1: 10, -500: 10, 0: 10, 5: 60} {
		if got := costOf(pyjson.Obj("baseline", pyjson.Obj("repetitions", repetitions)), 10); got != want {
			t.Errorf("%d random entries over 10 days cost %d", repetitions, got)
		}
	}
}
