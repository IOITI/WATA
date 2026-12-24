package front

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/fault"
	"github.com/IOITI/wata/internal/logging"
)

const (
	// largest is the longest answer that is compared, as it goes over the network; unfolded, as it is read.
	largest  = 2 << 20
	unfolded = 8 << 20
	// waiting is how many answers wait to be compared: one that finds the line full is let go.
	waiting = 8
	// patience is how long the Go console, or the Python asked again, has to answer.
	patience = 30 * time.Second
	// writeEvery is how often what was found is written down.
	writeEvery = 10 * time.Second
	// oneRead is how long a console may go on answering what it read once, and a little more: each read it at its own moment.
	oneRead = 65 * time.Second
)

// looker is the console that only looks.
type looker interface {
	Caller(r *http.Request) string
	Answer(w http.ResponseWriter, r *http.Request)
	Follow(ctx context.Context)
	Close()
}

// asked is one read the Python answered.
type asked struct {
	read   read
	target string // the path and query as they were sent
	host   string
	remote string
	header http.Header
	body   []byte
	took   time.Duration
	// due is when it is compared again, for one that parted; the zero time until then.
	due time.Time
}

// comparing is the console that compares, the line of what it has to, and what it found.
type comparing struct {
	address string // where the front listens
	look    looker // nil when it could not be made: everything is then passed on, nothing compared
	queue   chan asked
	late    []asked // those that parted, to compare again: the worker's own
	found   *findings
	log     *slog.Logger
}

// startComparing makes the console that only looks. The front goes on without it when it cannot be made.
func startComparing(c *config.Config, listen string, log *slog.Logger) *comparing {
	made := &comparing{address: listen, queue: make(chan asked, waiting), log: log}
	if err := fault.Try(func() error { return made.open(c) }); err != nil {
		log.Error("Nothing is compared: " + fault.Told(err))
	}
	return made
}

func (c *comparing) open(from *config.Config) error {
	settings, err := admin.SettingsFrom(from)
	if err != nil {
		return err
	}
	if c.address == "" {
		c.address = settings.Listen
	}
	c.found = openFindings(folderOf(settings), time.Now, c.log)
	said, err := logging.OnStderr(from, slog.LevelError)
	if err != nil {
		return err
	}
	looking, err := admin.Look(from, said)
	if err != nil {
		return err
	}
	c.look = looking
	return nil
}

// work compares what is in line, one at a time, until ctx ends; then what was opened is closed. The operator's console is
// this same program: a fault in here ends nothing.
func (c *comparing) work(ctx context.Context, python string) <-chan struct{} {
	done := make(chan struct{})
	if c.look == nil {
		close(done)
		return done
	}
	go fault.Keep(ctx, c.log, "The addresses of the proxies are not followed", c.look.Follow)
	go func() {
		defer close(done)
		fault.Keep(ctx, c.log, "Nothing is compared for a while", func(ctx context.Context) { c.inTurn(ctx, python) })
		fault.Guard(c.log, "The Go console could not be closed", c.look.Close)
	}()
	return done
}

func (c *comparing) inTurn(ctx context.Context, python string) {
	defer c.found.write()
	written := time.NewTicker(writeEvery)
	defer written.Stop()
	for {
		select {
		case <-ctx.Done():
			for _, one := range c.late {
				c.found.wait(one.read.path, -1)
				c.found.dropped(one.read.path)
			}
			return
		case <-written.C:
			for len(c.late) > 0 && !time.Now().Before(c.late[0].due) {
				one := c.late[0]
				c.late = c.late[1:]
				c.found.wait(one.read.path, -1)
				fault.Guard(c.log, "GET "+one.read.path+" could not be compared again", func() { c.atLast(ctx, python, one) })
			}
			c.found.write()
		case one := <-c.queue:
			fault.Guard(c.log, "GET "+one.read.path+" could not be compared", func() { c.compare(ctx, python, one) })
		}
	}
}

// front answers for the Python console, and takes each answer to a read for the line.
func (c *comparing) front(python string) http.Handler {
	caller := func(r *http.Request) string { return remoteOf(r) }
	if c.look != nil {
		caller = c.look.Caller
	}
	proxy := passing(python, caller, c.log)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chosen, known := match(r.URL.Path)
		given := &answer{ResponseWriter: w, started: time.Now()}
		given.keep = c.look != nil && known && chosen.not == "" && r.Method == http.MethodGet &&
			!strings.Contains(r.Header.Get("Accept"), "text/event-stream") && len(c.queue) < cap(c.queue)
		wanted := given.keep
		defer func() {
			if wanted && given.keep {
				fault.Guard(c.log, "GET "+chosen.path+" could not be put in line", func() { c.line(chosen, r, given) })
			}
		}()
		proxy.ServeHTTP(given, r)
	})
}

// line puts an answer in line, or lets it go.
func (c *comparing) line(chosen read, r *http.Request, given *answer) {
	one := asked{
		read: chosen, target: r.RequestURI, host: r.Host, remote: r.RemoteAddr, header: r.Header.Clone(),
		body: given.body.Bytes(), took: time.Since(given.started),
	}
	select {
	case c.queue <- one:
	default:
		c.found.dropped(chosen.path)
	}
}

// compare asks the Go console what the Python was asked. Where they part, both are asked once more, and again once neither
// holds what it had read, before it is said: what changes by the moment would else be a difference.
func (c *comparing) compare(ctx context.Context, python string, one asked) {
	theirs, ok := unfold(one.body, one.header)
	if !ok {
		return
	}
	found, parts, took := c.against(ctx, one, theirs)
	if parts {
		_, parts, took, ok = c.again(ctx, python, one)
	}
	switch {
	case ctx.Err() != nil:
	case !ok || parts && len(c.late) == waiting:
		c.found.dropped(one.read.path)
	case parts:
		one.due = time.Now().Add(oneRead)
		c.late = append(c.late, one)
		c.found.wait(one.read.path, 1)
		c.found.write()
	default:
		c.note(one, found, false, took)
	}
}

// atLast compares again one that parted, and says it when it still does.
func (c *comparing) atLast(ctx context.Context, python string, one asked) {
	found, parts, took, certain := c.again(ctx, python, one)
	switch {
	case ctx.Err() != nil:
	case !certain:
		c.found.dropped(one.read.path)
	default:
		c.note(one, found, parts, took)
	}
}

func (c *comparing) note(one asked, found parting, parts bool, took time.Duration) {
	path, _, _ := strings.Cut(one.target, "?")
	if first := c.found.note(one.read.path, path, found, parts, one.took, took); first {
		c.log.Warn("Compared: GET " + one.read.path + " differs (wata-admin --compared says where)")
	}
}

// again compares once more what parted, with what the Python answers now. It is certain only while the Python still answers,
// and the same there: what the two read may move between them, a request under way or a file that was just broken.
func (c *comparing) again(ctx context.Context, python string, one asked) (found parting, parts bool, took time.Duration, certain bool) {
	now, ok := c.askAgain(ctx, python, one)
	if !ok {
		return found, false, 0, false
	}
	found, parts, took = c.against(ctx, one, now)
	if !parts {
		return found, false, took, true
	}
	last, ok := c.askAgain(ctx, python, one)
	if !ok {
		return found, true, took, false
	}
	moved, differs := differ(now, last, one.read.out)
	return found, true, took, !differs || moved.where != found.where
}

// against compares the Python's answer with what the Go console answers now.
func (c *comparing) against(ctx context.Context, one asked, python []byte) (parting, bool, time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	r, err := c.request(ctx, "http://"+one.host, one)
	if err != nil {
		return parting{"", "the Go could not be asked"}, true, 0
	}
	r.Host, r.RemoteAddr, r.RequestURI = one.host, one.remote, one.target
	r.Header.Del("Accept-Encoding")
	ours := &held{header: http.Header{}}
	started := time.Now()
	c.look.Answer(ours, r)
	took := time.Since(started)
	switch {
	case ours.status != 0 && ours.status != http.StatusOK:
		return parting{"", "the Go answered " + http.StatusText(ours.status)}, true, took
	case ours.over:
		return parting{"", "the Go's answer is too long"}, true, took
	}
	found, parts := differ(python, ours.body.Bytes(), one.read.out)
	return found, parts, took
}

func (c *comparing) request(ctx context.Context, at string, one asked) (*http.Request, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, at+one.target, http.NoBody)
	if err != nil {
		return nil, err
	}
	r.Header = one.header.Clone()
	return r, nil
}

// askAgain asks the Python once more, as the browser did; false when it does not answer as it did.
func (c *comparing) askAgain(ctx context.Context, python string, one asked) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	r, err := c.request(ctx, "http://"+python, one)
	if err != nil {
		return nil, false
	}
	r.Host = one.host
	r.Header.Set("X-Forwarded-For", c.look.Caller(&http.Request{RemoteAddr: one.remote, Header: one.header}))
	r.Header.Del("X-Forwarded-Proto")
	r.Header.Del("Connection")
	got, err := (&http.Transport{DisableKeepAlives: true, DisableCompression: true}).RoundTrip(r)
	if err != nil {
		return nil, false
	}
	defer func() { _ = got.Body.Close() }()
	if got.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(got.Body, largest+1))
	if err != nil || len(body) > largest {
		return nil, false
	}
	return unfold(body, got.Header)
}

// unfold is an answer as it is read: the Python compresses the long ones for a browser that takes it.
func unfold(body []byte, header http.Header) ([]byte, bool) {
	if len(body) < 2 || body[0] != 0x1f || body[1] != 0x8b {
		return body, true
	}
	reader, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, false
	}
	whole, err := io.ReadAll(io.LimitReader(reader, unfolded+1))
	if err != nil || len(whole) > unfolded {
		return nil, false
	}
	return whole, true
}

// held is what the Go console answers, kept up to a length.
type held struct {
	header http.Header
	status int
	over   bool
	body   bytes.Buffer
}

func (h *held) Header() http.Header { return h.header }

func (h *held) WriteHeader(status int) {
	if h.status == 0 {
		h.status = status
	}
}

func (h *held) Write(content []byte) (int, error) {
	if h.body.Len()+len(content) > unfolded {
		h.over = true
		return 0, io.ErrShortWrite
	}
	return h.body.Write(content)
}
