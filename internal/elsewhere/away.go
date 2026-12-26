package elsewhere

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/process"
)

const (
	sendWithin = 2 * time.Minute
	askWithin  = 10 * time.Second
	// lostAfter is how long the other server may be silent: by then it has ended the program (aloneAfter).
	lostAfter  = aloneAfter + 7*time.Second
	againAfter = 500 * time.Millisecond
	endsWithin = 5 * time.Second // once it was asked to stop
	// conflict is PostgreSQL's word for a query of a copy that what the leader writes put an end to.
	conflict = "conflict with recovery"
)

// ErrHere says that the program is to be run on this server.
var ErrHere = errors.New("elsewhere: run here")

// Away is a program to run on the server that waits.
type Away struct {
	Socket    string // leads to the console of that server
	Version   string
	Program   string
	Arguments []string
	Places    []string // the files and folders that it reads and writes, as its arguments name them
	Database  string   // how far this server's database is written
	Files     []string // the sets of files that it reads beside
	Output    io.Writer
	Lost      time.Duration // instead of lostAfter: a test's

	client *http.Client
	last   []byte // the end of what it printed
}

// Run has it run there until it ends, and says how it did. ErrHere: it did not, or not to an end that counts, and nothing of it
// goes on there.
func (a *Away) Run(ctx context.Context) (process.Exit, error) {
	a.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", a.Socket)
	}}}
	id, err := a.sends(ctx)
	if err != nil {
		return 0, a.here(ctx, err)
	}
	address := "http://waits/programs/" + id
	defer func() { // it has nothing to keep any more
		limited, end := context.WithTimeout(context.WithoutCancel(ctx), askWithin)
		defer end()
		a.asks(limited, address+"?forget")
	}()
	lives := context.WithoutCancel(ctx)
	stopped := ctx.Done()
	var until <-chan time.Time
	got, heard := 0, time.Now()
	for {
		now, err := a.hears(lives, address, got)
		switch {
		case err == nil:
			got, heard = now.Serial, time.Now()
		case errors.Is(err, errForgotten) || time.Since(heard) > cmp.Or(a.Lost, lostAfter):
			return 0, a.here(ctx, err)
		}
		if err == nil && now.Ended {
			switch {
			case now.Refused != "":
				return 0, a.here(ctx, errors.New(now.Refused))
			case now.Exit != 0 && bytes.Contains(a.last, []byte(conflict)):
				return 0, a.here(ctx, errors.New("What it read of the copy was changed meanwhile."))
			}
			return process.Exit(now.Exit), nil
		}
		wait := time.NewTimer(0)
		if err != nil {
			wait.Reset(againAfter)
		}
		select {
		case <-stopped:
			stopped, until = nil, time.After(endsWithin)
			limited, end := context.WithTimeout(lives, askWithin)
			a.asks(limited, address)
			end()
		case <-until:
			return 0, ctx.Err()
		case <-wait.C:
		}
		wait.Stop()
	}
}

var errForgotten = errors.New("The other server knows nothing of it any more.")

// here says why it is run on this server after all, unless it was stopped.
func (a *Away) here(ctx context.Context, why error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	fmt.Fprintf(a.Output, "It runs on this server: %s\n", why)
	return ErrHere
}

func (a *Away) sends(ctx context.Context) (string, error) {
	ctx, end := context.WithTimeout(ctx, sendWithin)
	defer end()
	what := asked{Version: a.Version, Program: a.Program, Database: a.Database, Files: a.Files}
	for _, argument := range a.Arguments {
		what.Arguments = append(what.Arguments, inPlaces(argument, a.Places, false))
	}
	for _, place := range a.Places {
		what.Places = append(what.Places, filepath.Base(place))
	}
	text, err := json.Marshal(what)
	if err != nil {
		return "", err
	}
	files, err := marks(a.Places)
	if err != nil {
		return "", err
	}
	body, into := io.Pipe()
	go func() {
		archive := tar.NewWriter(into)
		err := adds(archive, askedEntry, text)
		for name := range files {
			if err != nil {
				break
			}
			var from string
			if from, err = at(a.Places, name); err == nil {
				err = addsFile(archive, name, from)
			}
		}
		_ = into.CloseWithError(errors.Join(err, archive.Close()))
	}()
	defer body.Close()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://waits/programs", body)
	if err != nil {
		return "", err
	}
	answer, err := a.client.Do(r)
	if err != nil {
		return "", errors.New("The other server's console does not answer.")
	}
	defer answer.Body.Close()
	said, err := io.ReadAll(io.LimitReader(answer.Body, 4096))
	if err != nil {
		return "", err
	}
	if answer.StatusCode != http.StatusOK {
		return "", errors.New(strings.TrimSpace(string(said)))
	}
	return string(said), nil
}

// hears asks how it goes, and puts in place what it wrote since.
func (a *Away) hears(ctx context.Context, address string, got int) (now told, err error) {
	ctx, end := context.WithTimeout(ctx, askWithin)
	defer end()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"?got="+strconv.Itoa(got), nil)
	if err != nil {
		return now, err
	}
	answer, err := a.client.Do(r)
	if err != nil {
		return now, err
	}
	defer answer.Body.Close()
	if answer.StatusCode == http.StatusNotFound {
		return now, errForgotten
	}
	if answer.StatusCode != http.StatusOK {
		return now, fmt.Errorf("The other server's console answers %d.", answer.StatusCode)
	}
	from := tar.NewReader(io.LimitReader(answer.Body, mostSent))
	var output []byte
	for {
		entry, err := from.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return now, err
		}
		switch {
		case entry.Name == toldEntry:
			err = json.NewDecoder(from).Decode(&now)
		case entry.Name == outputEntry:
			output, err = io.ReadAll(from)
		case entry.Typeflag == tar.TypeReg:
			err = keeps(a.Places, entry.Name, from)
		}
		if err != nil {
			return now, err
		}
	}
	if now.Serial == 0 {
		return now, errors.New("The other server's answer was cut.")
	}
	a.last = append(a.last, output...)
	a.last = a.last[max(0, len(a.last)-8192):]
	_, err = a.Output.Write(output)
	return now, err
}

func (a *Away) asks(ctx context.Context, address string) {
	if r, err := http.NewRequestWithContext(ctx, http.MethodDelete, address, nil); err == nil {
		if answer, err := a.client.Do(r); err == nil {
			_ = answer.Body.Close()
		}
	}
}
