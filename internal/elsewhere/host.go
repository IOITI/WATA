package elsewhere

import (
	"archive/tar"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/process"
)

const (
	freshWithin = 100 * time.Second // a set of files is copied every minute
	freshEvery  = 250 * time.Millisecond
	answerAfter = time.Second // at the latest: how long a question waits for something new
	lookEvery   = 100 * time.Millisecond
	// aloneAfter is how long a program goes on once nobody asks after it: less than the other side waits before it runs it there.
	aloneAfter = 15 * time.Second
	mostAtOnce = 8
	mostOutput = 1 << 20 // in one answer
)

// Child is a program under way.
type Child interface {
	Ended() <-chan struct{}
	Exit() process.Exit
	Terminate()
	Kill()
}

// Host runs the programs that the console of the leader sends here.
type Host struct {
	Version string
	// Database says whether this server's copy holds all that was written so far.
	Database func(ctx context.Context, written string) (bool, error)
	// Unbroken is the same twice when that copy cut nobody's read in between. nil: that is not known.
	Unbroken func(ctx context.Context) (string, error)
	// Files says when the copy of a set of the leader's files that was whole last began, by the clock of whoever copies them.
	Files func(ctx context.Context, set string) (time.Time, error)
	// Hurry has it copied at once, and gives the moment of the order by that same clock, which need not be this program's.
	Hurry func(ctx context.Context, set string) (time.Time, error)
	Start func(program string, arguments []string, output string) (Child, error)
	// Memory is what this console's container has of it, After what is done once a program has ended. Both may be nil.
	Memory func() (process.Usage, bool)
	After  func()
	Log    *slog.Logger
	Alone  time.Duration // instead of aloneAfter: a test's
	Folder string        // where the work is kept meanwhile, instead of the system's: a test's

	mu      sync.Mutex
	working map[string]*work
	all     sync.WaitGroup
}

type work struct {
	folder     string
	places     []string
	end        context.CancelFunc
	aloneAfter time.Duration

	mu      sync.Mutex
	child   Child
	told    told
	heard   time.Time
	known   map[string]mark // what the other side has
	pending map[string]mark // and has once it says so
	output  int64
	written int64
}

// Handler answers the leader's console until ctx ends, which ends the programs too.
func (h *Host) Handler(ctx context.Context) http.Handler {
	h.working = map[string]*work{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /programs", func(w http.ResponseWriter, r *http.Request) {
		id, err := h.takes(ctx, http.MaxBytesReader(w, r.Body, mostSent))
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		_, _ = io.WriteString(w, id)
	})
	mux.HandleFunc("GET /programs/{id}", func(w http.ResponseWriter, r *http.Request) {
		got, err := strconv.Atoi(r.URL.Query().Get("got"))
		one := h.one(r.PathValue("id"))
		if one == nil || err != nil {
			http.Error(w, "There is no such program here.", http.StatusNotFound)
			return
		}
		one.answers(r.Context(), w, got)
	})
	mux.HandleFunc("DELETE /programs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if one := h.one(r.PathValue("id")); one != nil {
			one.stops(r.URL.Query().Has("forget"))
		}
	})
	return mux
}

// Wait comes back once every program has ended.
func (h *Host) Wait() { h.all.Wait() }

func (h *Host) one(id string) *work {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.working[id]
}

// room says whether so many megabytes of memory are free here, as far as that is known.
func (h *Host) room(needed int) error {
	if h.Memory == nil || needed == 0 {
		return nil
	}
	if has, known := h.Memory(); known && has.Limit-has.Used < int64(needed)<<20 {
		return fmt.Errorf("Its console has %d MB of memory free, and %d are needed.", (has.Limit-has.Used)>>20, needed)
	}
	return nil
}

// takes keeps what is sent, and begins.
func (h *Host) takes(ctx context.Context, body io.Reader) (id string, err error) {
	from := tar.NewReader(body)
	first, err := from.Next()
	if err != nil || first.Name != askedEntry {
		return "", errors.New("What is to be run is not said.")
	}
	var a asked
	if err := json.NewDecoder(from).Decode(&a); err != nil {
		return "", err
	}
	if a.Version != h.Version {
		return "", fmt.Errorf("This server's console runs %s, not %s.", h.Version, a.Version)
	}
	if !slices.Contains(Programs, a.Program) {
		return "", fmt.Errorf("%q is not run here.", a.Program)
	}
	if err := h.room(a.Room); err != nil {
		return "", err
	}
	folder, err := os.MkdirTemp(h.Folder, "wata-elsewhere-")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(folder)
		}
	}()
	one := &work{folder: folder, heard: time.Now(), aloneAfter: cmp.Or(h.Alone, aloneAfter)}
	for i, name := range a.Places {
		if name != filepath.Base(name) || !filepath.IsLocal(name) {
			return "", fmt.Errorf("%q is no name.", name)
		}
		one.places = append(one.places, filepath.Join(folder, strconv.Itoa(i), name))
		if err := os.Mkdir(filepath.Join(folder, strconv.Itoa(i)), 0o700); err != nil {
			return "", err
		}
	}
	for {
		entry, err := from.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		if entry.Typeflag != tar.TypeReg {
			return "", fmt.Errorf("%q is no file.", entry.Name)
		}
		if err := keeps(one.places, entry.Name, from); err != nil {
			return "", err
		}
	}
	if one.known, err = marks(one.places); err != nil {
		return "", err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.working) >= mostAtOnce {
		return "", errors.New("Too many programs run here already.")
	}
	if ctx.Err() != nil {
		return "", errors.New("This console is ending.")
	}
	id = rand.Text()
	h.working[id] = one
	working, end := context.WithCancel(ctx)
	one.end = end
	h.all.Add(1)
	go func() {
		defer h.all.Done()
		h.works(working, one, a)
		h.mu.Lock()
		delete(h.working, id)
		h.mu.Unlock()
		_ = os.RemoveAll(folder)
		if h.After != nil {
			fault.Guard(h.Log, "What follows a program that ran here failed", h.After)
		}
	}()
	return id, nil
}

func (h *Host) output(one *work) string { return filepath.Join(one.folder, outputEntry) }

// works runs a program to its end, and waits until the other side knows it.
func (h *Host) works(ctx context.Context, one *work, a asked) {
	defer one.end()
	var began string
	err := fault.Try(func() (err error) {
		if err = h.fresh(ctx, a); err == nil && h.Unbroken != nil {
			began, err = h.Unbroken(ctx)
		}
		return err
	})
	var child Child
	if err == nil {
		arguments := make([]string, len(a.Arguments))
		for i, argument := range a.Arguments {
			arguments[i] = inPlaces(argument, one.places, true)
		}
		child, err = h.Start(a.Program, arguments, h.output(one))
	}
	if err != nil {
		one.ends(told{Ended: true, Refused: err.Error()})
	} else {
		h.Log.Info(a.Program + " runs here for the server that leads.")
		one.mu.Lock()
		one.child = child
		one.mu.Unlock()
		for over := false; !over; {
			select {
			case <-child.Ended():
				over = true
			case <-ctx.Done():
				child.Terminate()
				select {
				case <-child.Ended():
				case <-time.After(time.Second):
					child.Kill()
					<-child.Ended()
				}
				return
			case <-time.After(time.Second):
				if one.alone() {
					h.Log.Warn(a.Program + " is ended: the server that leads asks after it no more.")
					child.Kill()
					<-child.Ended()
					return
				}
			}
		}
		how := told{Ended: true, Exit: int(child.Exit())}
		if h.Unbroken != nil { // a script may go on without a series that it could not read, and its result be wrong
			if now, err := h.Unbroken(ctx); err != nil || now != began {
				how.Refused = "Its copy of the database did not go on all the while."
			}
		}
		one.ends(how)
	}
	for !one.alone() && pause.For(ctx, time.Second) == nil { // until its last files are fetched, and it is forgotten
	}
}

// fresh waits until this server holds what the leader had when it asked.
func (h *Host) fresh(ctx context.Context, a asked) error {
	ctx, end := context.WithTimeout(ctx, min(freshWithin, cmp.Or(a.Within, freshWithin)))
	defer end()
	since := map[string]time.Time{}
	for _, set := range a.Files {
		at, err := h.Hurry(ctx, set)
		if err != nil {
			return err
		}
		since[set] = at
	}
	for {
		is, err := h.Database(ctx, a.Database)
		for _, set := range a.Files {
			if err != nil || !is {
				break
			}
			var began time.Time
			began, err = h.Files(ctx, set)
			is = !began.Before(since[set])
		}
		if err != nil && ctx.Err() == nil {
			return err
		}
		if is && err == nil {
			return nil
		}
		if pause.For(ctx, freshEvery) != nil {
			return errors.New("This server's copy does not hold yet what the leader has.")
		}
	}
}

func (w *work) alone() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return time.Since(w.heard) > w.aloneAfter
}

func (w *work) ends(how told) {
	w.mu.Lock()
	defer w.mu.Unlock()
	how.Serial = w.told.Serial
	w.told = how
}

func (w *work) stops(forget bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if forget || w.child == nil {
		w.end()
		return
	}
	w.child.Terminate()
}

// answers tells how it goes, and gives what is new since the answer that the other side got last.
func (w *work) answers(ctx context.Context, to http.ResponseWriter, got int) {
	for end := time.Now().Add(answerAfter); ; {
		if w.answered(to, got, time.Now().After(end)) {
			return
		}
		if pause.For(ctx, lookEvery) != nil {
			return
		}
	}
}

func (w *work) answered(to http.ResponseWriter, got int, anyway bool) bool {
	w.mu.Lock()
	defer func() { // an answer may take long to cross
		w.heard = time.Now()
		w.mu.Unlock()
	}()
	if w.pending != nil {
		if got == w.told.Serial { // it has the last answer
			w.known, w.output = w.pending, w.written
		}
		w.pending = nil
	}
	now, err := marks(w.places) // how it ended was known before this look: nothing is written after it
	if err != nil {
		http.Error(to, err.Error(), http.StatusInternalServerError)
		return true
	}
	var changed []string
	for name, one := range now {
		if was, is := w.known[name]; !is || was != one {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	output := since(filepath.Join(w.folder, outputEntry), w.output)
	if len(changed) == 0 && len(output) == 0 && !w.told.Ended && !anyway {
		return false
	}
	w.told.Serial++
	w.pending, w.written = now, w.output+int64(len(output))
	said := w.told
	said.Ended = said.Ended && len(output) < mostOutput // what it printed is given whole first
	archive := tar.NewWriter(to)
	err = adds(archive, outputEntry, output)
	for _, name := range changed {
		if err != nil {
			break
		}
		var from string
		if from, err = at(w.places, path.Clean(name)); err == nil {
			err = addsFile(archive, name, from)
		}
	}
	if unread, is := errors.AsType[*fs.PathError](err); is {
		said.Ended, said.Refused, err = true, "What it wrote cannot be read: "+unread.Error(), nil
	}
	text, wrong := json.Marshal(said)
	if err = errors.Join(err, wrong); err == nil {
		err = errors.Join(adds(archive, toldEntry, text), archive.Close()) // last: an answer that holds it is whole
	}
	if err != nil {
		panic(http.ErrAbortHandler) // the answer is cut, for the other side to see that it is
	}
	return true
}

// since is what a file holds after a place in it.
func since(file string, from int64) []byte {
	f, err := os.Open(file) //nolint:gosec // the program's output
	if err != nil {
		return nil
	}
	defer f.Close()
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return nil
	}
	text, _ := io.ReadAll(io.LimitReader(f, mostOutput))
	return text
}
