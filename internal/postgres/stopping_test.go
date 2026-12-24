package postgres

import (
	"context"
	"testing"
)

// The pages and the evenings put something else where the database failed: a capital left out, positions not read. None of
// it is done for a read that a stop cut, as Python's cancelled task does none of it.
func TestAReadCutByAStopIsNoFailureOfTheDatabase(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if Failed(inWords(ctx, context.Canceled)) {
		t.Error("a cancelled read is said to be the database's failure")
	}
	if !Failed(inWords(t.Context(), context.DeadlineExceeded)) {
		t.Error("a read whose time ran out is no longer one")
	}
}
