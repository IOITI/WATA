package endpoint

// Long work of the tools as jobs. Claude Code ends an HTTP call after 60 s, so a tool that runs a Pine study answers
// within 45 s: when the work is not done by then, it hands back a job, and job_wait gives the tool's own answer once
// there is one. The work goes on whatever becomes of the request that started it. A job belongs to the token that started
// it, is kept 15 minutes after it ends, five of them at most, and is lost if the console restarts.

import (
	"crypto/rand"
	"encoding/hex"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pyjson"
)

const (
	keptFor  = 15 * time.Minute
	keptJobs = 5
)

// answerSoon is how long a tool waits for its work before it hands back a job, and job_wait at most. A test shortens it.
const answerSoon = 45 * time.Second

// Jobs are those at work and lately ended.
type Jobs struct {
	Soon time.Duration // answerSoon when zero

	mu   sync.Mutex
	held []*job
}

type job struct {
	id, tool, caller string
	started          time.Time
	done             chan struct{} // closed once the rest is set
	ended            time.Time
	result           any
	err              error
}

func (j *job) over() bool {
	select {
	case <-j.done:
		return true
	default:
		return false
	}
}

// line is what is said of a job still at work.
func (j *job) line() *pyjson.Object {
	return pyjson.Obj("job", j.id, "state", "running", "tool", j.tool, "seconds", int(math.RoundToEven(time.Since(j.started).Seconds())),
		"next", "job_wait with this job, until it gives the tool's answer")
}

func (j *Jobs) soon() time.Duration {
	if j.Soon > 0 {
		return j.Soon
	}
	return answerSoon
}

// start runs work and holds what it gives. Nothing that happens to the request stops it.
func (j *Jobs) start(tool, caller string, work func() (any, error)) *job {
	id := make([]byte, 6)
	_, _ = rand.Read(id) // never fails
	made := &job{id: hex.EncodeToString(id), tool: tool, caller: caller, started: time.Now(), done: make(chan struct{})}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.prune()
	j.held = append(j.held, made)
	go func() {
		result, err := work()
		made.result, made.err, made.ended = result, err, time.Now()
		close(made.done)
	}()
	return made
}

// forget drops a job whose answer was given by the call that started it.
func (j *Jobs) forget(gone *job) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.held = slices.DeleteFunc(j.held, func(one *job) bool { return one == gone })
}

// atWork is the caller's job still at work, nil for none.
func (j *Jobs) atWork(caller string) *job {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, one := range j.held {
		if one.caller == caller && !one.over() {
			return one
		}
	}
	return nil
}

func (j *Jobs) find(id, caller string) (*job, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, one := range j.held {
		if one.id == id && one.caller == caller {
			return one, nil
		}
	}
	return nil, refuse.NotFoundf("No job %s: it was never made for you, ended more than %s minutes ago, or the admin restarted",
		id, strconv.Itoa(int(keptFor.Minutes())))
}

// prune drops what ended too long ago, then all but the newest five that ended.
func (j *Jobs) prune() {
	var ended []*job
	for _, one := range j.held {
		if one.over() {
			ended = append(ended, one)
		}
	}
	slices.SortStableFunc(ended, func(a, b *job) int { return a.ended.Compare(b.ended) })
	gone := map[*job]bool{}
	for _, one := range ended {
		if time.Since(one.ended) > keptFor {
			gone[one] = true
		}
	}
	ended = slices.DeleteFunc(ended, func(one *job) bool { return gone[one] })
	for _, one := range ended[:max(0, len(ended)-keptJobs)] {
		gone[one] = true
	}
	j.held = slices.DeleteFunc(j.held, func(one *job) bool { return gone[one] })
}
