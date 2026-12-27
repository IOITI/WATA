package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/link"
	"github.com/IOITI/wata/internal/cluster/mirror"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pause"
)

// The leader's files, which a server that follows it holds too.

// setWithin is how long the copy of a set may take: the history's first one is some gigabytes.
const setWithin = time.Hour

type file struct {
	Path string `json:"path"`
}

// sends answers those that copy this server's files.
func (a *Agent) sends(mux *http.ServeMux) {
	allowed := func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case !a.holdsData(link.From(r.Context()).Name):
			refuse(w, http.StatusForbidden, errors.New("This server holds nothing of WATA."))
		case !a.leading.Load():
			refuse(w, http.StatusConflict, errors.New("This server does not lead: its files are not the ones to copy."))
		default:
			return true
		}
		return false
	}
	mux.HandleFunc("POST /files", func(w http.ResponseWriter, r *http.Request) {
		var asked named
		if !allowed(w, r) || !read(w, r, &asked) {
			return
		}
		set, is := mirror.Of(asked.Name)
		if !is {
			refuse(w, http.StatusNotFound, errors.New("There is no such set of files."))
			return
		}
		l, err := set.List(a.Base)
		if err != nil {
			refuse(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, l)
	})
	mux.HandleFunc("POST /env", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		e, err := envOf(a.Base)
		if err != nil {
			refuse(w, http.StatusInternalServerError, err)
			return
		}
		reply(w, e)
	})
	mux.HandleFunc("POST /file", func(w http.ResponseWriter, r *http.Request) {
		var asked file
		if !allowed(w, r) || !read(w, r, &asked) {
			return
		}
		from, err := mirror.Open(a.Base, asked.Path)
		if err != nil {
			refuse(w, http.StatusNotFound, err)
			return
		}
		defer from.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = io.Copy(w, from)
	})
}

// mirrors keeps one set of files as the leader has it, while this server follows one.
func (a *Agent) mirrors(ctx context.Context, set mirror.Set) {
	every := set.Every
	if a.Timing.Lead < set.Every {
		every = a.Timing.Lead / 4 // the tests'
	}
	said := ""
	for {
		if from := a.following.Load(); from != nil && *from != "" {
			began := time.Now().UTC() // what changed since may not be in it
			err := fault.Try(func() error { return a.mirror(ctx, set, *from) })
			words := ""
			if err != nil {
				words = err.Error()
			}
			a.mu.Lock()
			seen := a.files[set.Name]
			if seen.Error = words; err == nil {
				seen.At = began
			}
			a.files[set.Name], a.tried[set.Name] = seen, tried{began, err}
			a.mu.Unlock()
			if words != said && ctx.Err() == nil {
				if words != "" {
					a.Log.Warn(fmt.Sprintf("The leader's files (%s) are not all copied: %s", set.Name, words))
				} else {
					a.Log.Info(fmt.Sprintf("The leader's files (%s) are all copied again.", set.Name))
				}
				said = words
			}
		}
		next := time.NewTimer(every)
		select {
		case <-ctx.Done():
			next.Stop()
			return
		case <-a.hurried[set.Name]:
			next.Stop()
		case <-next.C:
		}
	}
}

// hurry has a set of files copied again now.
func (a *Agent) hurry(name string) error {
	next, is := a.hurried[name]
	if !is {
		return errors.New("There is no such set of files.")
	}
	select {
	case next <- struct{}{}:
	default: // it is to be already
	}
	return nil
}

// copiesNow copies the leader's files once more, and comes back once each set was, from what there was as it was asked.
func (a *Agent) copiesNow(ctx context.Context) error {
	asked := time.Now()
	for _, set := range mirror.Sets {
		if err := a.hurry(set.Name); err != nil {
			return err
		}
	}
	for {
		var wrong error
		done := true
		a.mu.Lock()
		for _, set := range mirror.Sets {
			if last := a.tried[set.Name]; last.at.Before(asked) {
				done = false
			} else {
				wrong = errors.Join(wrong, last.err)
			}
		}
		a.mu.Unlock()
		if done {
			return wrong
		}
		if err := pause.For(ctx, 20*time.Millisecond); err != nil {
			return errors.New("The files were not all copied in time.")
		}
	}
}

// tried is how the last copy of a set went, and when it began.
type tried struct {
	at  time.Time
	err error
}

func (a *Agent) mirror(ctx context.Context, set mirror.Set, from string) error {
	m, is := a.named(from)
	if !is {
		return nil
	}
	ctx, end := context.WithTimeout(ctx, setWithin)
	defer end()
	var theirs mirror.Listing
	asking, asked := context.WithTimeout(ctx, voteWithin)
	defer asked()
	if err := callOf(asking, a.client(m), "/files", named{set.Name}, &theirs, mostListed); err != nil {
		return err
	}
	// A server that begins to take the lead leaves its files as they are from there on.
	still := func() error {
		if now := a.following.Load(); now == nil || *now != from {
			return errors.New("This server follows that one no more.")
		}
		return ctx.Err()
	}
	if err := still(); err != nil {
		return nil //nolint:nilerr // nothing failed
	}
	_, err := set.Take(ctx, a.Base, theirs, still, func(ctx context.Context, name string) (io.ReadCloser, error) {
		return fetches(ctx, a.client(m), name)
	})
	if err == nil && set.Name == "settings" {
		err = a.takesEnv(ctx, m, still)
	}
	if still() != nil {
		return nil
	}
	return err
}

// takesEnv keeps what the servers have in common of .env as the leader has it.
func (a *Agent) takesEnv(ctx context.Context, m cluster.Member, still func() error) error {
	ctx, end := context.WithTimeout(ctx, voteWithin)
	defer end()
	var theirs env
	if err := call(ctx, a.client(m), "/env", nil, &theirs); err != nil {
		return err
	}
	if err := still(); err != nil {
		return err
	}
	changed, err := theirs.takes(a.Base, a.settings.Address)
	if changed {
		a.Log.Info("What the servers share of .env was taken from " + m.Name + ".")
	}
	return err
}

func fetches(ctx context.Context, client *http.Client, name string) (io.ReadCloser, error) {
	text, err := json.Marshal(file{name})
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://wata/file", bytes.NewReader(text))
	if err != nil {
		return nil, err
	}
	answer, err := client.Do(r)
	if err != nil {
		return nil, err
	}
	if answer.StatusCode != http.StatusOK {
		defer answer.Body.Close()
		return nil, refusedBy(answer.StatusCode, io.LimitReader(answer.Body, mostSaid))
	}
	return answer.Body, nil
}
