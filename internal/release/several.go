package release

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/lease"
)

// A server that is one of several: what its agent says of it, and what a deploy does otherwise there.

// firstOfSeveral is the first release whose programs ask whether their server leads. One of before would trade beside another.
const firstOfSeveral = "1.3.0"

// several says whether this server is one of several, by the line that has its programs ask who leads.
func (h *host) several() (bool, error) {
	pinned, err := readPins(h.at.pins())
	return err == nil && pinned.Text(lease.Variable) != "", err
}

// waits says whether the programs of this server wait, another one leading or nobody.
func (h *host) waits() (bool, error) {
	several, err := h.several()
	if err != nil || !several {
		return false, err
	}
	_, lost := lease.Now(h.at.lease)
	return lost != nil, nil
}

// gate writes beside the pins whether the programs ask who leads before they act. Each container is told when it is made.
func (h *host) gate(ctx context.Context, on bool) error {
	end, err := h.begin(ctx)
	if err != nil {
		return err
	}
	defer end()
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return err
	}
	if !on {
		if _, err := os.Lstat(filepath.Join(h.at.base, "cluster", "cluster.json")); !errors.Is(err, fs.ErrNotExist) {
			return refusal("This server is still in a cluster: watacluster leave --alone is what ends that")
		}
		pinned.Delete(lease.Variable)
		return pinned.write(h.at.pins())
	}
	newest, err := h.at.newest()
	if err != nil {
		return err
	}
	if err := fitsSeveral(newest); err != nil {
		return err
	}
	pinned.Set(lease.Variable, "on")
	return pinned.write(h.at.pins())
}

func fitsSeveral(version string) error {
	if slices.Compare(numbers(version), numbers(firstOfSeveral)) < 0 {
		return refusef("WATA has several servers, and %s knows nothing of it: it would trade here whichever server leads. The oldest that may run is %s",
			version, firstOfSeveral)
	}
	return nil
}

// allFitSeveral refuses to have a program that would not ask who leads.
func (h *host) allFitSeveral(moves []*move) error {
	several, err := h.several()
	if err != nil || !several {
		return err
	}
	for _, m := range moves {
		if version := versionOf(m.after); version != "" && m.role != backupsRole {
			if err := fitsSeveral(version); err != nil {
				return err
			}
		}
	}
	return nil
}

// ofOneThatWaits is what the guards are given where another server leads: the positions and the market are that one's, and only
// what the console's container runs for itself would be cut short.
func ofOneThatWaits(s *deploy.Situation) *deploy.Situation {
	none := 0
	return &deploy.Situation{PositionsOpen: &none, BacktestsRunning: s.BacktestsRunning, StudyRunning: s.StudyRunning}
}

// tellsAgent tells this server's agent that WATA is stopped here by hand, or runs again: another server would take it for dead.
func (h *host) tellsAgent(ctx context.Context, what string) error {
	several, err := h.several()
	if err != nil || !several {
		return err
	}
	a, err := h.agent(ctx, command{words: []string{what}, within: time.Minute})
	if err != nil {
		return err
	}
	if said := a.out + a.wrong; said != "" {
		h.say(said)
	}
	if a.code != 0 {
		return refusef("watacluster %s did not succeed", what)
	}
	return nil
}

// stoppedByHand says whether WATA is stopped here by hand: its agent keeps a file while it is (StoppedFile of
// internal/cluster/agent).
func (h *host) stoppedByHand() bool {
	_, err := os.Lstat(filepath.Join(h.at.base, "cluster", "stopped.json"))
	return err == nil
}

// onlyWaits says whether all that a service has to do here, once it runs, is to wait.
func (h *host) onlyWaits(role string) (bool, error) {
	if role == "service_control" {
		return false, nil // it waits for no lead
	}
	return h.waits()
}
