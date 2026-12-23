package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rabbit"
)

// directly is how long Telegram has to take a message sent to it by the service that has something to say.
const directly = 10 * time.Second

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
	connected atomic.Bool // said once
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
	refused := s.queue.Publish(ctx, Message(text))
	if refused == nil {
		s.sayConnected()
		s.log.Debug(fmt.Sprintf("Telegram message published (%d chars)", pytext.Len(text)))
		return nil
	}
	if ctx.Err() != nil {
		return refused // whoever asked waits no more
	}
	s.log.Warn(fmt.Sprintf("RabbitMQ did not take a Telegram message (%s): sent to Telegram directly.", rabbit.Kind(refused)))
	if s.sendDirectly(ctx, text) {
		return nil
	}
	return refused
}

func (s *Sender) sendDirectly(ctx context.Context, text string) bool {
	bot, is := FromConfig(s.config)
	if !is {
		return false
	}
	failure := bot.writeDirectly(ctx, text, directly)
	if failure != "" && ctx.Err() == nil { // and not because whoever asked waits no more
		s.log.Error("Telegram did not take the message sent directly either: " + failure)
	}
	return failure == ""
}

// writeDirectly sends a text to the bot's chat as every service but telegram's does, and names what kept Telegram from
// taking it: "" when it took it. The name is all that is given of a failure, whose words have the token in them, and it
// says nothing once ctx has ended.
func (b Bot) writeDirectly(ctx context.Context, text string, within time.Duration) (failure string) {
	client := ask.New(within, 0)
	defer client.Close()
	answer, err := client.Do(ctx, ask.Request{Method: http.MethodPost, URL: b.address("sendMessage"), JSON: b.message(text)})
	lost := (*ask.Unanswered)(nil)
	switch {
	case errors.As(err, &lost):
		return lost.Kind
	case err != nil: // nothing was asked: a token that no address can hold
		return "InvalidURL"
	case answer.Refused() != nil:
		return "HTTPStatusError"
	}
	return ""
}

// Close closes the connection to RabbitMQ.
func (s *Sender) Close() {
	s.queue.Close()
	if s.connected.Swap(false) {
		s.log.Info("AsyncTelegramSender connection closed.")
	}
}
