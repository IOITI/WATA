// Package pause waits for a while, and no longer than its context goes on.
package pause

import (
	"context"
	"time"
)

// For waits so long, or until ctx ends. Its error is ctx's: nil when whoever waited goes on.
func For(ctx context.Context, long time.Duration) error {
	if long <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(long)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
	return ctx.Err()
}
