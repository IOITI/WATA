package scheduler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/ask"
	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/rabbit"
)

const (
	// RabbitMQ takes a message in a moment, or not at all.
	putWithin = 15 * time.Second
	// What is in hand when Docker stops the service is finished in the 10 s Docker gives it: a signal is tried this long,
	// and what then has to be said has this long to reach the queue.
	deliverAtStop = 7 * time.Second
	putAtStop     = 2 * time.Second
)

// retryWaits are the pauses between the attempts to hand a signal over: three attempts in all.
var retryWaits = []time.Duration{2 * time.Second, 4 * time.Second}

// signal hands a signal to the web server, where the trader finds it. One that could not be handed over is said on
// Telegram: positions may be held that nobody expects.
func (s *service) signal(ctx context.Context, message *pyjson.Object) {
	action := pytext.Str(message.Get("action"))
	failed := func(why string) {
		s.tell(ctx, fmt.Sprintf("The scheduler could not send %s to the web server: %s. "+
			"The position monitor sells what is still held once the day's close is past.", action, why))
	}
	token, err := s.token()
	if err != nil {
		s.log.Error(fmt.Sprintf("Not sent to the web server (%s): %s", action, err))
		failed(err.Error())
		return
	}
	trying, cancel := program.Grace(ctx, deliverAtStop)
	defer cancel()
	// A web server that is starting again must not leave the day's positions open, unsaid.
	if err := deliver(trying, func() error { return s.post(trying, message, token) }); err != nil {
		why := words(err)
		s.log.Error("Failed to send internal signal to web_server: " + why)
		failed(why)
		return
	}
	s.log.Info("Sent internal signal to web_server: " + pytext.Str(message))
}

// deliver calls send until it succeeds, again after each pause, and gives its last failure.
func deliver(ctx context.Context, send func() error) error {
	err := send()
	for _, pause := range retryWaits {
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pause):
		}
		err = send()
	}
	return err
}

// toWebServer is the way to the web server the configuration names.
func toWebServer(c *config.Config) func(ctx context.Context, signal *pyjson.Object, token string) error {
	address := strings.TrimRight(c.Text("trade.config.signal_polling.service_url", "http://web_server1:80"), "/") + "/internal/signal"
	within := time.Duration(c.Number("trade.config.signal_polling.request_timeout_seconds", 2) * float64(time.Second))
	return func(ctx context.Context, signal *pyjson.Object, token string) error {
		client := ask.New(within, 0) // and a connection, for each: one kept from the day before would be closed
		defer client.Close()
		answer, err := client.Do(ctx, ask.Request{
			Method: http.MethodPost, URL: address, JSON: signal, Headers: map[string]string{"Authorization": "Bearer " + token},
		})
		if err != nil {
			return err
		}
		return answer.Refused()
	}
}

// words says why the web server did not take a signal. httpx has the system's own words in the code that asks one thing
// at a time, as this one did, and fewer in the code that asks several at once, whose words are ask's.
func words(err error) string {
	if errors.Is(err, context.Canceled) {
		return "timed out" // the service is stopping, and waits no longer
	}
	if lost := (*ask.Unanswered)(nil); errors.As(err, &lost) {
		var refused syscall.Errno
		switch {
		case lost.Kind == "ConnectTimeout", lost.Kind == "ReadTimeout":
			return "timed out"
		case errors.As(lost, &refused):
			said := refused.Error()
			return fmt.Sprintf("[Errno %d] %s%s", int(refused), strings.ToUpper(said[:1]), said[1:])
		}
	}
	return err.Error()
}

// toQueue is the way to RabbitMQ, through a connection for each message: there are a few a day.
func toQueue(server rabbit.Server) func(ctx context.Context, queue rabbit.Queue, message []byte) error {
	return func(ctx context.Context, queue rabbit.Queue, message []byte) error {
		ctx, cancel := context.WithTimeout(ctx, putWithin)
		defer cancel()
		publisher := server.Publisher(queue)
		defer publisher.Close()
		return publisher.Publish(ctx, message)
	}
}
