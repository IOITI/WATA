package marketdays

import (
	"slices"
	"strconv"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
)

// What runs made is kept by the sessions it holds, not by the number of runs: the first read go first, and one longer
// than all that is kept stays alone.
func TestResultsAreKeptByTheirSessions(t *testing.T) {
	of := func(sessions int) *pyjson.Object {
		held := &pyjson.Object{}
		for n := range sessions {
			held.Set(strconv.Itoa(n), nil)
		}
		return pyjson.Obj("sessions", held)
	}
	s := &Service{}
	part := keptSessions / 5
	for _, key := range []string{"0", "1", "2", "3"} {
		s.keepResults(key, of(part))
	}
	// A run that could not be read counts as one session.
	s.keepResults("unreadable", nil)
	for _, step := range []struct {
		key      string
		sessions int
		kept     []string
	}{
		{"short", 0, []string{"0", "1", "2", "3", "unreadable", "short"}},
		{"long", 3 * part, []string{"3", "unreadable", "short", "long"}},
		{"longest", 2 * keptSessions, []string{"longest"}},
	} {
		s.keepResults(step.key, of(step.sessions))
		if !slices.Equal(s.results.keys, step.kept) || len(s.results.kept) != len(step.kept) {
			t.Errorf("after %s: %v kept, want %v", step.key, s.results.keys, step.kept)
		}
	}
}
