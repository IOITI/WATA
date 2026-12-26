// Package vote is where the servers of a cluster keep the document that says who leads, so that one of them at a time can
// replace it: a file of a storage bucket for two servers, or the servers themselves once they are three.
package vote

import (
	"context"
	"errors"

	"github.com/IOITI/wata/internal/cluster"
)

// Store keeps one paper. It reads neither its document nor its signature: only its serial.
type Store interface {
	// Read gives the paper that stands, ErrNone before the first.
	Read(ctx context.Context) (cluster.Paper, error)
	// Replace puts a paper in the place of the one with this serial, 0 for none, and gives the one that stands then: its own,
	// or the one it was refused for. After an error nobody knows whether it was accepted, nor whether it still will be.
	Replace(ctx context.Context, expected int64, paper cluster.Paper) (cluster.Paper, error)
}

// ErrNone is a store where nothing was written yet.
var ErrNone = errors.New("The servers have no document yet.")

// follows refuses a paper that is not the next of the one it replaces.
func follows(expected int64, paper cluster.Paper) error {
	if expected < 0 || paper.Serial != expected+1 {
		return errors.New("A document follows the one it replaces by one serial.")
	}
	return nil
}
