package rabbit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestAPublisherMayConnectAheadOfItsFirstMessage(t *testing.T) {
	l := newLine(t)
	publisher := l.server.Publisher(Queue{Name: "rabbit-test-ahead"})
	for range 2 { // the second time it is there already
		if err := publisher.Connect(within(t, 10*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	l.mutex.Lock()
	open := len(l.open) / 2
	l.mutex.Unlock()
	if open != 1 {
		t.Errorf("%d connections made for one publisher", open)
	}
	if err := publisher.Publish(within(t, 10*time.Second), []byte("first")); err != nil {
		t.Error(err)
	}
	publisher.Close()

	l.server.Password = "not-this-one"
	if kind := Kind(l.server.Publisher(Telegram).Connect(within(t, 10*time.Second))); kind != "ProbableAuthenticationError" {
		t.Errorf("a login refused: %s", kind)
	}
}

func TestWhatKeptAMessageIsNamedAsPythonNamesIt(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := closed.Addr().String()
	_ = closed.Close()
	nobody := Server{Host: address, Log: slog.New(slog.DiscardHandler)}.Publisher(Telegram)
	if err := nobody.Connect(t.Context()); Kind(err) != "AMQPConnectionError" {
		t.Errorf("nobody listens: %v", err)
	}
	for name, err := range map[string]error{
		"AMQPConnectionError":         errors.New("the connection was lost"),
		"ProbableAuthenticationError": fmt.Errorf("rabbitmq: %w", &amqp.Error{Code: amqp.AccessRefused}),
		"TimeoutError":                fmt.Errorf("rabbitmq: %w", context.DeadlineExceeded),
	} {
		if kind := Kind(err); kind != name {
			t.Errorf("%v: %s, not %s", err, kind, name)
		}
	}
	if kind := Kind(&amqp.Error{Code: amqp.PreconditionFailed}); kind != "AMQPConnectionError" {
		t.Error(kind)
	}
}
