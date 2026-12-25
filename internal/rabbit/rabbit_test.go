package rabbit

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/IOITI/wata/internal/config"
)

// line is the way to RabbitMQ, which a test can cut or stop.
type line struct {
	server Server
	said   *bytes.Buffer
	// silentAfter is how many frames of RabbitMQ's reach a connection made from now on, all of them when negative: a
	// server that hangs after so many answers.
	silentAfter atomic.Int64
	// deaf is a server that reads no more, as RabbitMQ does with those who publish when it is short of memory.
	deaf atomic.Bool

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
	l.silentAfter.Store(-1)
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
			go l.ask(server, client)
			go answer(client, server, l.silentAfter.Load())
		}
	}()
	return l
}

func (l *line) ask(server, client net.Conn) {
	defer server.Close()
	for buffer := make([]byte, 1<<16); ; {
		n, err := client.Read(buffer)
		if err != nil {
			return
		}
		for l.deaf.Load() {
			time.Sleep(5 * time.Millisecond)
		}
		if _, err := server.Write(buffer[:n]); err != nil {
			return
		}
	}
}

// answer passes on the first frames of the server's, all of them when negative.
func answer(client, server net.Conn, frames int64) {
	defer client.Close()
	for ; ; frames-- {
		// A frame is its kind, its channel and its size, then so many bytes and one more.
		head := make([]byte, 7)
		if _, err := io.ReadFull(server, head); err != nil {
			return
		}
		rest := make([]byte, binary.BigEndian.Uint32(head[3:])+1)
		if _, err := io.ReadFull(server, rest); err != nil {
			return
		}
		if frames == 0 {
			_, _ = io.Copy(io.Discard, server)
			return
		}
		if _, err := client.Write(append(head, rest...)); err != nil {
			return
		}
	}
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
	t.Cleanup(func() { _ = l.remove(context.Background(), queue) })
	return queue
}

func (l *line) remove(ctx context.Context, queue Queue) error {
	c, err := l.server.connect(ctx, func(ch *amqp.Channel) error {
		_, err := ch.QueueDelete(queue.Name, false, false, false)
		return err
	})
	c.hangUp()
	return err
}

func (l *line) waiting(t *testing.T, queue Queue) int {
	t.Helper()
	var state amqp.Queue
	c, err := l.server.connect(t.Context(), func(ch *amqp.Channel) (err error) {
		state, err = ch.QueueDeclarePassive(queue.Name, queue.Durable, false, false, false, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	c.hangUp()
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
		l.server.Consume(ctx, queue, func(message []byte) error {
			started <- string(message)
			<-goOn
			return nil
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
	messages, there := make(chan string), make(chan struct{})
	first := true
	go l.server.Consume(t.Context(), queue, func(message []byte) error {
		if first { // lost while it is being handled: its acknowledgement never arrives
			first = false
			<-there // the cut is not the publisher's, which waits for its own answer
			l.cut()
			time.Sleep(50 * time.Millisecond)
		}
		messages <- string(message)
		return nil
	})
	for _, message := range []string{"a", "b"} {
		if err := publisher.Publish(within(t, 10*time.Second), []byte(message)); err != nil {
			t.Fatal(err)
		}
	}
	close(there)
	if got := next(t, messages, 3); !slices.Equal(got, []string{"a", "a", "b"}) {
		t.Errorf("handed over: %q", got)
	}
	if log := l.log(); strings.Count(log, "cannot be read") != 1 || strings.Count(log, "is read again") != 1 {
		t.Errorf("said:\n%s", log)
	}
}

// Telegram takes no message for now: the ones behind it wait, and none is lost.
func TestAMessageThatCouldNotBeHandledIsGivenAgainFirst(t *testing.T) {
	l := newLine(t)
	queue := l.queue(t, false)
	publisher := l.server.Publisher(queue)
	defer publisher.Close()
	for _, message := range []string{"a", "b"} {
		if err := publisher.Publish(within(t, 5*time.Second), []byte(message)); err != nil {
			t.Fatal(err)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	messages, over := make(chan string), make(chan struct{})
	go func() {
		defer close(over)
		refusals := 2
		l.server.Consume(ctx, queue, func(message []byte) error {
			messages <- string(message)
			if refusals--; refusals >= 0 {
				return errors.New("too many requests")
			}
			return nil
		})
	}()
	if got := next(t, messages, 4); !slices.Equal(got, []string{"a", "a", "a", "b"}) {
		t.Errorf("handed over: %q", got)
	}
	stop()
	<-over
	if n := l.waiting(t, queue); n != 0 {
		t.Errorf("%d messages wait in the queue once both are handled", n)
	}
	if log := l.log(); log != "" {
		t.Errorf("a message given back is no connection lost, and it was said:\n%s", log)
	}
}

func TestAQueueDeletedUnderItsReaderIsMadeAgain(t *testing.T) {
	l := newLine(t)
	queue := l.queue(t, true)
	messages := make(chan string)
	go l.server.Consume(t.Context(), queue, func(message []byte) error {
		messages <- string(message)
		return nil
	})
	for i := range 2 {
		publisher := l.server.Publisher(queue)
		if err := publisher.Publish(within(t, 5*time.Second), fmt.Append(nil, i)); err != nil {
			t.Fatal(err)
		}
		publisher.Close()
		if got := next(t, messages, 1)[0]; got != fmt.Sprint(i) {
			t.Errorf("handed over: %q", got)
		}
		if err := l.remove(within(t, 5*time.Second), queue); err != nil {
			t.Fatal(err)
		}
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

func TestNothingIsTakenOnceItStops(t *testing.T) {
	l := newLine(t)
	key := "quote." + rand.Text()
	sender := l.server.Broadcaster()
	defer sender.Close()
	ctx, stop := context.WithCancel(t.Context())
	var taken int
	first, over := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(over)
		l.server.Listen(ctx, key, 50, func([]byte) {
			if taken++; taken > 1 {
				return
			}
			close(first)
			time.Sleep(300 * time.Millisecond) // the others come meanwhile, and wait beside the stop
			stop()
		})
	}()
	for followed := false; !followed; {
		if err := sender.Send(within(t, 5*time.Second), key, []byte("a price"), 10*time.Second); err != nil {
			t.Fatal(err)
		}
		select {
		case <-first:
			followed = true
		case <-time.After(20 * time.Millisecond):
		}
	}
	for range 30 {
		if err := sender.Send(within(t, 5*time.Second), key, []byte("a price"), 10*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if <-over; taken != 1 {
		t.Errorf("%d prices were taken, all but one of them once it was stopped", taken)
	}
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

// soon fails when what was given 300 ms took much longer.
func soon(t *testing.T, what string, do func()) {
	t.Helper()
	began := time.Now()
	do()
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("%s: over after %v", what, took)
	}
}

// RabbitMQ hangs after none of its answers, after one, and so on to the last of them: the message taken, or the first one
// handed over.
func TestNothingWaitsLongerThanItMayWhereverRabbitMQHangs(t *testing.T) {
	for answers := range 7 {
		t.Run(fmt.Sprintf("after %d answers", answers), func(t *testing.T) {
			t.Parallel()
			l := newLine(t)
			queue := l.queue(t, true)
			l.silentAfter.Store(int64(answers))
			defer l.silentAfter.Store(-1)
			publisher, sender := l.server.Publisher(queue), l.server.Broadcaster()
			soon(t, "a message", func() {
				if err := publisher.Publish(within(t, 300*time.Millisecond), []byte("{}")); !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("a message: %v", err)
				}
			})
			soon(t, "closing after a message", publisher.Close)
			if answers < 5 { // a price waits for no answer of its own
				soon(t, "a price", func() {
					if err := sender.Send(within(t, 300*time.Millisecond), "quote.US100", []byte("{}"), time.Second); !errors.Is(err, context.DeadlineExceeded) {
						t.Errorf("a price: %v", err)
					}
				})
			}
			soon(t, "closing after a price", sender.Close)
			// Stopped, and not out of time: Docker's stop.
			for what, read := range map[string]func(context.Context){
				"a queue's reader":   func(ctx context.Context) { l.server.Consume(ctx, queue, func([]byte) error { return nil }) },
				"the prices' reader": func(ctx context.Context) { l.server.Listen(ctx, "#", 50, func([]byte) {}) },
			} {
				ctx, stop := context.WithCancel(t.Context())
				time.AfterFunc(300*time.Millisecond, stop)
				soon(t, what, func() { read(ctx) })
			}
		})
	}
}

func TestAServerThatReadsNoMoreHoldsNobody(t *testing.T) {
	l := newLine(t)
	sender := l.server.Broadcaster()
	defer sender.Close()
	price := bytes.Repeat([]byte("9"), 1<<20)
	if err := sender.Send(within(t, 5*time.Second), "quote.US100", price, time.Second); err != nil {
		t.Fatal(err)
	}
	l.deaf.Store(true)
	soon(t, "prices to a server that reads none", func() {
		ctx := within(t, 300*time.Millisecond)
		for range 100 { // what the system holds of them is soon full
			if err := sender.Send(ctx, "quote.US100", price, time.Second); err != nil {
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Error(err)
				}
				return
			}
		}
		t.Error("a hundred prices of 1 MB were sent to nobody")
	})
	l.deaf.Store(false)
	if err := sender.Send(within(t, 5*time.Second), "quote.US100", []byte("1"), time.Second); err != nil {
		t.Errorf("once it reads again: %v", err)
	}
}

func TestAnOpeningThatHangsIsBegunAgain(t *testing.T) {
	l := newLine(t)
	queue := l.queue(t, true)
	publisher := l.server.Publisher(queue)
	defer publisher.Close()
	if err := publisher.Publish(within(t, 5*time.Second), []byte("a")); err != nil {
		t.Fatal(err)
	}
	l.server.openWithin = 500 * time.Millisecond
	l.silentAfter.Store(4)
	messages := make(chan string)
	go l.server.Consume(t.Context(), queue, func(message []byte) error {
		messages <- string(message)
		return nil
	})
	time.Sleep(100 * time.Millisecond) // it hangs meanwhile
	l.silentAfter.Store(-1)
	next(t, messages, 1)
}

func TestALoginRefusedIsSaid(t *testing.T) {
	l := newLine(t)
	l.server.Password = "not-this-one"
	err := l.server.Publisher(Telegram).Publish(within(t, 10*time.Second), []byte("{}"))
	var refused *amqp.Error
	if !errors.As(err, &refused) || refused.Code != amqp.AccessRefused || strings.Contains(err.Error(), "not-this-one") {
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
