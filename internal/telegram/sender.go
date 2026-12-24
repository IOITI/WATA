package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rabbit"
)

const (
	// directly is how long Telegram has to take a message sent to it by the service that has something to say.
	directly = 10 * time.Second
	// queueWithin is how long RabbitMQ has to take one. Short of memory or of disk, it takes none and says nothing: the
	// trader, which says what it does, would wait with its signals. queueRest is how long it is then left alone.
	queueWithin = 5 * time.Second
	queueRest   = time.Minute
)

// Message is a text as the queue of the telegram service holds it.
func Message(text string) []byte {
	return pyjson.MustMarshal(pyjson.Obj("message", text), pyjson.Style{})
}

// Sender takes a service's messages to Telegram: through the queue that the telegram service empties, or by itself when
// RabbitMQ does not take one. An alert must not depend on the queue whose failure it may be about. Several goroutines
// may use one.
type Sender struct {
	config    *config.Config
	queue     queue
	log       *slog.Logger
	connected atomic.Bool  // said once
	silent    atomic.Int64 // until when the queue is left alone, in nanoseconds since 1970
}

type queue interface {
	Connect(ctx context.Context) error
	Publish(ctx context.Context, message []byte) error
	Close()
}

// NewSender makes a service's sender. The bot is read in the configuration at each message, its credential being laid
// over it after the start.
func NewSender(c *config.Config, log *slog.Logger) *Sender {
	return &Sender{
		config: c,
		queue:  rabbit.FromConfig(c, log).Publisher(rabbit.Telegram),
		log:    logging.Named(log, "src.mq_telegram.async_tools"),
	}
}

// Connect connects to RabbitMQ ahead of the first message, for a service that does not start without it.
func (s *Sender) Connect(ctx context.Context) error {
	err := s.queue.Connect(ctx)
	if err == nil {
		s.sayConnected()
	}
	return err
}

func (s *Sender) sayConnected() {
	if !s.connected.Swap(true) {
		s.log.Info("AsyncTelegramSender connected to RabbitMQ.")
	}
}

// Send sends a message. It fails only when neither the queue nor Telegram took it, with what the queue said.
func (s *Sender) Send(ctx context.Context, text string) error {
	resting := time.Now().UnixNano() < s.silent.Load()
	if resting && s.sendDirectly(ctx, text) {
		return nil
	}
	refused := s.publish(ctx, Message(text))
	if refused == nil {
		s.sayConnected()
		s.log.Debug(fmt.Sprintf("Telegram message published (%d chars)", pytext.Len(text)))
		return nil
	}
	if ctx.Err() != nil || resting {
		return refused // whoever asked waits no more, or Telegram was asked first
	}
	s.log.Warn(fmt.Sprintf("RabbitMQ did not take a Telegram message (%s): sent to Telegram directly.", rabbit.Kind(refused)))
	if s.sendDirectly(ctx, text) {
		return nil
	}
	return refused
}

// publish puts a message in the queue, for as long as it may take.
func (s *Sender) publish(ctx context.Context, message []byte) error {
	waiting, cancel := context.WithTimeout(ctx, queueWithin)
	defer cancel()
	err := s.queue.Publish(waiting, message)
	if err != nil && ctx.Err() == nil && waiting.Err() != nil {
		s.silent.Store(time.Now().Add(queueRest).UnixNano())
	}
	return err
}

func (s *Sender) sendDirectly(ctx context.Context, text string) bool {
	bot, is := FromConfig(s.config)
	if !is {
		return false
	}
	answer, err := bot.WriteDirectly(ctx, text, directly)
	if err == nil && answer.Taken() {
		return true
	}
	if ctx.Err() == nil { // and not because whoever asked waits no more
		why := "HTTPStatusError"
		if nobody := (*Unreachable)(nil); errors.As(err, &nobody) {
			why = nobody.Kind
		}
		s.log.Error("Telegram did not take the message sent directly either: " + why)
	}
	return false
}

// Close closes the connection to RabbitMQ.
func (s *Sender) Close() {
	s.queue.Close()
	if s.connected.Swap(false) {
		s.log.Info("AsyncTelegramSender connection closed.")
	}
}
