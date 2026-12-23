package notifier

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/telegram"
)

const (
	// Telegram answers within seconds: without a limit, a request that hangs would hold every message behind it.
	sendWithin = 10 * time.Second
	// A message Telegram could not take for now is tried again after this.
	retryAfter = 5 * time.Second
	// What is being sent when Docker stops the service has this long to finish. Docker waits 10 s, and closing the
	// connection to RabbitMQ may take 2.
	finishWithin = 7 * time.Second
)

// sender sends the messages of the queue to the bot's chat.
type sender struct {
	write func(ctx context.Context, text any, within time.Duration) (telegram.Answer, error) // a telegram.Bot's
	note  func(ok bool, detail string)                                                       // hears how Telegram took each
	log   *slog.Logger
}

// handle sends one message. nil takes it out of the queue: Telegram has it, or never will, for what the message is. An
// error leaves it there, first to be tried again.
func (s *sender) handle(ctx context.Context, item []byte) error {
	if err := ctx.Err(); err != nil {
		return err // stopped between two messages
	}
	message, err := messageOf(item)
	if err != nil {
		s.log.Error("A queued item that is no message was dropped: " + err.Error())
		return nil
	}
	sending, cancel := program.Grace(ctx, finishWithin)
	defer cancel()
	answer, err := s.write(sending, message, sendWithin)
	if silent := (*telegram.Unreachable)(nil); errors.As(err, &silent) {
		s.log.Error("Telegram could not be reached: " + silent.Requests)
		return s.later(ctx, silent.Requests)
	}
	if err != nil {
		return err // stopped, and Telegram did not answer in the time left
	}
	if answer.Taken() {
		s.log.Info("Sent to Telegram: " + pytext.Str(message))
		s.note(true, "Messages taken")
		return nil
	}
	s.log.Error(fmt.Sprintf("Telegram refused a message (%d): %s", answer.Status, answer.Description()))
	why := fmt.Sprintf("%d %s", answer.Status, answer.Description())
	if !forGood(answer) {
		return s.later(ctx, why)
	}
	s.log.Error("Dropped a message Telegram refused: " + pytext.Str(message))
	s.note(false, "Refused a message: "+why)
	return nil
}

// later keeps a message that Telegram could not take for now, after a pause.
func (s *sender) later(ctx context.Context, why string) error {
	s.note(false, "Could not take a message for now: "+why)
	select {
	case <-ctx.Done():
	case <-time.After(retryAfter):
	}
	return errors.New(why)
}

// forGood says whether Telegram refused the message itself, which it would refuse again. When the bot or its chat is
// wrong (a token replaced or revoked, a chat left), every message is refused alike: they are kept for when it is set
// right.
func forGood(answer telegram.Answer) bool {
	switch answer.Status {
	case 401, 403, 404, 429:
		return false
	}
	return answer.Status >= 400 && answer.Status < 500 && !strings.Contains(strings.ToLower(answer.Description()), "chat not found")
}

// messageOf reads an item of the queue, {"message": …}. The error is the name of what is wrong with it.
func messageOf(item []byte) (any, error) {
	value, err := pyjson.Unmarshal(item)
	if wrong := (*pyjson.SyntaxError)(nil); errors.As(err, &wrong) {
		return nil, errors.New("JSONDecodeError")
	}
	if errors.Is(err, pyjson.ErrTooDeep) {
		return nil, errors.New("RecursionError")
	}
	if err != nil {
		return nil, errors.New("UnicodeDecodeError")
	}
	object, is := value.(*pyjson.Object)
	if !is {
		return nil, errors.New("TypeError")
	}
	if !object.Has("message") {
		return nil, errors.New("KeyError")
	}
	return object.Get("message"), nil
}
