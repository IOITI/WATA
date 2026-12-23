package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// keyHeader carries a signal's key: the web server stores the signal of a key once.
	keyHeader = "X-WATA-Signal-Key"
	// A rehearsal is waited for this long, and never sent again: the next one comes soon enough.
	warmWithin = time.Second
	// An idle connection is kept for longer than two rehearsals are apart. A signal then goes out on the one that the last of
	// them used, with no name to look up and no connection to open.
	keepConnection = time.Minute
)

// retryPauses follow the sends that got no answer, five seconds in all: a container starts again in less.
var retryPauses = []time.Duration{250 * time.Millisecond, 750 * time.Millisecond, 1500 * time.Millisecond, 2500 * time.Millisecond}

// noAnswer are the failures after which nobody knows whether the web server took a signal: there was no connection, or it
// broke. The signal's key settles it once it is sent again.
var noAnswer = []string{"ConnectError", "ReadError", "RemoteProtocolError"}

// sent is what became of a signal handed to the web server.
type sent struct {
	taken    bool
	status   *int   // of the web server's answer; nil without one
	uuid     string // the one it gave the signal
	why      string // the signal was not taken
	attempts int    // how many times it was sent
}

// sender hands the signals of the live rules to the web server.
//
// One that got no answer is sent again, under the same key. An answer is final, whatever it says, and so is a request that
// waited its time out. A refused token alone is read again, once: it may have been rotated.
type sender struct {
	address string                                                              // of the web server
	ask     func(ctx context.Context, request ask.Request) (*ask.Answer, error) // an ask.Client's Do
	read    func(ctx context.Context) (string, error)                           // the web server's token, as it is now
	token   string                                                              // the one held: "" until it is read, and once it was refused
	log     *slog.Logger
}

// prepare reads the token ahead of a signal, which then does not wait for it. Once it is held, it costs nothing.
func (s *sender) prepare(ctx context.Context) error {
	if s.token != "" {
		return nil
	}
	token, err := s.read(ctx)
	if err != nil {
		return fmt.Errorf("The web server's token could not be read: %w", err)
	}
	s.token = token
	return nil
}

// send posts a signal under its key. While nobody answers, it is sent again for as long as patience allows.
func (s *sender) send(ctx context.Context, signal *pyjson.Object, key string, patience time.Duration) sent {
	pauses, refused := retryPauses, false
	for attempts := 1; ; attempts++ {
		if err := s.prepare(ctx); err != nil {
			return sent{why: err.Error(), attempts: max(attempts-1, 1)}
		}
		answer, err := s.post(ctx, "/internal/signal", signal, key, 0)
		if err != nil {
			kind, why := unanswered(err)
			if !slices.Contains(noAnswer, kind) || len(pauses) == 0 || pauses[0] > patience {
				return sent{why: why, attempts: attempts}
			}
			next := pauses[0]
			pauses, patience = pauses[1:], patience-next
			s.log.Warn(fmt.Sprintf("The web server gave no answer to a signal (%s): sent again in %.2f s.", why, next.Seconds()))
			pause(ctx, next)
			continue
		}
		switch answer.Status {
		case http.StatusOK:
			given, _ := answer.Object()
			return sent{taken: true, status: &answer.Status, uuid: given.Text("signal_uuid"), attempts: attempts}
		case http.StatusUnauthorized:
			if !refused {
				refused, s.token = true, ""
				continue
			}
			return sent{status: &answer.Status, why: "The web server refused the token", attempts: attempts}
		}
		return sent{status: &answer.Status, why: pytext.Head(pytext.Decode(answer.Body), 300), attempts: attempts}
	}
}

// warm rehearses a signal's way between two signals: a body that the web server reads as a signal and stores nowhere. It
// does not read the token, which prepare does, and sends nothing without one. One that is refused is forgotten, so that
// the new one is there when a signal needs it.
func (s *sender) warm(ctx context.Context, signal *pyjson.Object) {
	if s.token == "" {
		return
	}
	answer, err := s.post(ctx, "/internal/warm", signal, "", warmWithin)
	if err != nil {
		kind, _ := unanswered(err)
		s.log.Debug("A rehearsal of the signals' way got no answer: " + kind)
		return
	}
	if answer.Status == http.StatusUnauthorized {
		s.token = ""
	}
}

func (s *sender) post(ctx context.Context, path string, body *pyjson.Object, key string, within time.Duration) (*ask.Answer, error) {
	headers := map[string]string{"Authorization": "Bearer " + s.token}
	if key != "" {
		headers[keyHeader] = key
	}
	return s.ask(ctx, ask.Request{Method: http.MethodPost, URL: s.address + path, JSON: body, Headers: headers, Within: within})
}

// unanswered names the failure of a request, and says it as the journal has it: ConnectError: All connection attempts failed.
func unanswered(err error) (kind, said string) {
	lost, is := errors.AsType[*ask.Unanswered](err)
	switch {
	case !is:
		return "", err.Error()
	case lost.Words == "":
		return lost.Kind, lost.Kind
	}
	return lost.Kind, lost.Kind + ": " + lost.Words
}

// pause waits, unless ctx ends first, and says whether it has ended.
func pause(ctx context.Context, long time.Duration) (ended bool) {
	if long > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(long):
		}
	}
	return ctx.Err() != nil
}
