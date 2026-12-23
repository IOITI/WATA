package rabbit

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/config"
)

// line is the way to RabbitMQ, which a test can cut.
type line struct {
	server Server
	said   *bytes.Buffer

	mutex sync.Mutex
	open  []net.Conn
}

// newLine leads to the RabbitMQ that WATA_TEST_RABBITMQ names (user:password@host), one that can be thrown away.
func newLine(t *testing.T) *line {
	t.Helper()
	address := os.Getenv("WATA_TEST_RABBITMQ")
	if address == "" {
		if os.Getenv("WATA_TEST_REQUIRE_LIVE") != "" {
			t.Fatal("WATA_TEST_RABBITMQ names no RabbitMQ, and this run is meant to use one")
		}
		t.Skip("WATA_TEST_RABBITMQ names no RabbitMQ (python -m conformance.fakes.broker stands in for one)")
	}
	login, host, _ := strings.Cut(address, "@")
	user, password, _ := strings.Cut(login, ":")
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, defaultPort)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &line{said: &bytes.Buffer{}}
	l.server = Server{Host: listener.Addr().String(), User: user, Password: password, Log: slog.New(slog.NewTextHandler(l, nil))}
	t.Cleanup(func() {
		_ = listener.Close()
		l.cut()
	})
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", host)
			if err != nil {
				_ = client.Close()
				continue
			}
			l.mutex.Lock()
			l.open = append(l.open, client, server)
			l.mutex.Unlock()
			for _, way := range [][2]net.Conn{{client, server}, {server, client}} {
				go func() {
					_, _ = io.Copy(way[0], way[1])
					_ = way[0].Close()
				}()
			}
		}
	}()
	return l
}

func (l *line) Write(text []byte) (int, error) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	return l.said.Write(text)
}

func (l *line) cut() {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	for _, one := range l.open {
		_ = one.Close()
	}
	l.open = nil
}

func (l *line) log() string {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	return l.said.String()
}

// queue is one of a test's own, deleted after it.
func (l *line) queue(t *testing.T, durable bool) Queue {
	t.Helper()
	queue := Queue{Name: "wata-test-" + rand.Text(), Durable: durable}
	t.Cleanup(func() {
		c, err := l.server.dial(context.Background())
		if err != nil {
			return
		}
		defer hangUp(c)
		if ch, err := c.Channel(); err == nil {
			_, _ = ch.QueueDelete(queue.Name, false, false, false)
		}
	})
	return queue
}

func (l *line) waiting(t *testing.T, queue Queue) int {
	t.Helper()
	c, err := l.server.dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer hangUp(c)
	ch, err := c.Channel()
	if err != nil {
		t.Fatal(err)
	}
	state, err := ch.QueueDeclarePassive(queue.Name, queue.Durable, false, false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	return state.Messages
}

// next gives the next n messages handed over, or fails.
func next(t *testing.T, messages <-chan string, n int) []string {
	t.Helper()
	var got []string
	for range n {
		select {
		case message := <-messages:
			got = append(got, message)
		case <-time.After(15 * time.Second):
			t.Fatalf("after %q, no message came", got)
		}
	}
	return got
}

func within(t *testing.T, limit time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	t.Cleanup(cancel)
	return ctx
}

func TestMessagesAreTakenInTheirOrderOneAtATime(t *testing.T) {
	l := newLine(t)
	queue := l.queue(t, true)
	publisher := l.server.Publisher(queue)
	defer publisher.Close()
	for i := range 5 {
		if err := publisher.Publish(within(t, 5*time.Second), fmt.Append(nil, "message ", i)); err != nil {
			t.Fatal(err)
		}
	}
	if n := l.waiting(t, queue); n != 5 {
		t.Errorf("%d messages wait in the queue", n)
	}

	ctx, stop := context.WithCancel(t.Context())
	started, goOn, over := make(chan string), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(over)
		l.server.Consume(ctx, queue, func(message []byte) {
			started <- string(message)
			<-goOn
		})
	}()
	for i := range 3 {
		if got := next(t, started, 1)[0]; got != fmt.Sprint("message ", i) {
			t.Errorf("handed over: %q", got)
		}
		goOn <- struct{}{}
	}
	// Stopped while the fourth is being handled: it is finished, and the fifth stays for whoever comes next.
	next(t, started, 1)
	stop()
	goOn <- struct{}{}
	<-over
	if n := l.waiting(t, queue); n != 1 {
		t.Errorf("%d messages wait in the queue after the stop", n)
	}
}

func TestAPublisherComesBackByItself(t *testing.T) {
	l := newLine(t)
	queue := l.queue(t, false)
	publisher := l.server.Publisher(queue)
	defer publisher.Close()
	for i := range 3 {
		if err := publisher.Publish(within(t, 5*time.Second), fmt.Append(nil, i)); err != nil {
			t.Fatalf("message %d: %v", i, err)
		}
		l.cut()
	}
	if n := l.waiting(t, queue); n != 3 {
		t.Errorf("%d messages wait in the queue", n)
	}
}

func TestAConsumerComesBackAndIsGivenAgainWhatWasCutOff(t *testing.T) {
	l := newLine(t)
	queue := l.queue(t, true)
	publisher := l.server.Publisher(queue)
	defer publisher.Close()
	messages := make(chan string)
	first := true
	go l.server.Consume(t.Context(), queue, func(message []byte) {
		if first { // lost while it is being handled: its acknowledgement never arrives
			first = false
			l.cut()
			time.Sleep(50 * time.Millisecond)
		}
		messages <- string(message)
	})
	for _, message := range []string{"a", "b"} {
		if err := publisher.Publish(within(t, 10*time.Second), []byte(message)); err != nil {
			t.Fatal(err)
		}
	}
	if got := next(t, messages, 3); !slices.Equal(got, []string{"a", "a", "b"}) {
		t.Errorf("handed over: %q", got)
	}
	if log := l.log(); strings.Count(log, "cannot be read") != 1 || strings.Count(log, "is read again") != 1 {
		t.Errorf("said:\n%s", log)
	}
}

func TestPricesReachWhoFollowsThemAndNobodyElse(t *testing.T) {
	l := newLine(t)
	key := "quote." + rand.Text()
	sender := l.server.Broadcaster()
	defer sender.Close()
	send := func(key, message string) {
		t.Helper()
		if err := sender.Send(within(t, 5*time.Second), key, []byte(message), 10*time.Second); err != nil {
			t.Error(err)
		}
	}
	send(key, "nobody follows it yet")

	messages := make(chan string, 1000)
	go l.server.Listen(t.Context(), key, 50, func(message []byte) { messages <- string(message) })
	followed := func() {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); len(messages) == 0; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("no price came")
			}
			if err := sender.Send(within(t, 5*time.Second), key, []byte("is it followed"), 10*time.Second); err != nil {
				continue // the line was just cut: the next one connects again
			}
		}
		for len(messages) > 0 {
			<-messages
		}
	}
	followed()
	send("bar.US100", "another key")
	send(key, "29143.5")
	for message := range messages {
		if message == "29143.5" {
			break
		}
		if message != "is it followed" {
			t.Fatalf("handed over: %q", message)
		}
	}
	l.cut()
	followed()
}

func TestWhatCannotBeSentIsSaidInTime(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	// A server that takes the call and never says a word.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	silent := Server{Host: listener.Addr().String(), User: "wata", Password: "a-secret-of-tests", Log: log}
	nobody := silent
	nobody.Host = "127.0.0.1:9"
	for name, server := range map[string]Server{"silent": silent, "nobody": nobody} {
		began := time.Now()
		err := server.Publisher(Ops).Publish(within(t, 300*time.Millisecond), []byte("{}"))
		if err == nil || strings.Contains(err.Error(), silent.Password) {
			t.Errorf("%s: %v", name, err)
		}
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("%s: said after %v", name, took)
		}
	}
}

func TestALoginRefusedIsSaid(t *testing.T) {
	l := newLine(t)
	l.server.Password = "not-this-one"
	err := l.server.Publisher(Telegram).Publish(within(t, 10*time.Second), []byte("{}"))
	if err == nil || !strings.Contains(err.Error(), "refused") || strings.Contains(err.Error(), "not-this-one") {
		t.Errorf("a wrong password: %v", err)
	}
}

func TestTheServerIsTheConfigurations(t *testing.T) {
	content, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	if server := FromConfig(c, slog.New(slog.DiscardHandler)); server.Host != "localhost" || server.User == "" || server.Password == "" {
		t.Errorf("%+v", server)
	}
}
