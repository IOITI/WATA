package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/rabbit"
	"github.com/IOITI/wata/internal/reference"
)

const token = "123456789:made-up-for-the-tests-0123456789ab" // as BotFather's are, and nobody's

// request is one that was made of Telegram.
type request struct{ Path, Kind, Body string }

// botAPI stands in for Telegram: it answers as it is told, and keeps what was asked.
func botAPI(t *testing.T, status int, body string) (address string, asked *[]request) {
	t.Helper()
	asked = &[]request{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text, _ := io.ReadAll(r.Body)
		*asked = append(*asked, request{r.URL.Path, r.Header.Get("Content-Type"), string(text)})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return server.URL, asked
}

func TestWhatIsAskedOfTelegramIsWhatPythonAsks(t *testing.T) {
	type question struct {
		Chat, Text       string // JSON
		Path, Kind, Body string
		Within           reference.Float
		Queue, Queued    *string
	}
	address, asked := botAPI(t, 200, `{"ok": true}`)
	reference.Each(t, "asked", func(q question) error {
		chat, err := pyjson.UnmarshalString(q.Chat)
		if err != nil {
			return err
		}
		text, err := pyjson.UnmarshalString(q.Text)
		if err != nil {
			return err
		}
		if q.Within != reference.Float(directly.Seconds()) {
			return reference.Different("how long Telegram has", directly, q.Within)
		}
		*asked = nil
		answer, err := Bot{Token: token, Chat: chat, API: address}.Write(t.Context(), text, directly)
		if err != nil || !answer.Taken() {
			return reference.Different(q.Text, fmt.Sprint(answer, err), "that it is taken")
		}
		if want := []request{{q.Path, q.Kind, q.Body}}; !slices.Equal(*asked, want) {
			return reference.Different(q.Text, *asked, want)
		}
		if words, is := text.(string); is && (string(Message(words)) != *q.Queued || rabbit.Telegram.Name != *q.Queue) {
			return reference.Different(q.Text+" in the queue", string(Message(words)), *q.Queued)
		}
		return nil
	})
}

func TestWhatTelegramSaysIsReadAsPythonReadsIt(t *testing.T) {
	type question struct{ Answer, Want string }
	reference.Each(t, "descriptions", func(q question) error {
		address, _ := botAPI(t, 400, q.Answer)
		bot := Bot{Token: token, API: address}
		answer, err := bot.Write(t.Context(), "hello", directly)
		if err != nil || answer.Taken() || answer.Status != 400 {
			return reference.Different(q.Answer, fmt.Sprint(answer, err), "a refusal")
		}
		if direct, err := bot.WriteDirectly(t.Context(), "hello", directly); err != nil || !reflect.DeepEqual(direct, answer) {
			return reference.Different(q.Answer+", for another service", fmt.Sprint(direct, err), answer)
		}
		if got := answer.Description(); got != q.Want {
			return reference.Different(q.Answer, got, q.Want)
		}
		return nil
	})
}

// wire answers each connection as say does, whatever is asked on it.
func wire(t *testing.T, say func(net.Conn)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = connection.Read(make([]byte, 1<<16)) // the request
				say(connection)
			}()
		}
	}()
	return "http://" + listener.Addr().String()
}

func TestAFailureIsNamedAsPythonNamesItAndSaysNothingOfTheToken(t *testing.T) {
	untrusted := httptest.NewUnstartedServer(http.NotFoundHandler())
	untrusted.Config.ErrorLog = log.New(io.Discard, "", 0) // which would say that it is not trusted
	untrusted.StartTLS()
	defer untrusted.Close()
	saying := func(words string, then func(net.Conn)) string {
		return wire(t, func(connection net.Conn) {
			_, _ = io.WriteString(connection, words)
			then(connection)
			_ = connection.Close()
		})
	}
	hungUp := func(net.Conn) {}
	reset := func(connection net.Conn) {
		time.Sleep(50 * time.Millisecond) // what was said before is read before
		_ = connection.(*net.TCPConn).SetLinger(0)
	}
	silent := func(net.Conn) { time.Sleep(time.Second) }
	secured := func(address string) string { return strings.Replace(address, "http:", "https:", 1) }
	const begun = "HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n{\"ok\": true"
	at := map[string]string{
		"nobody listens":              "http://127.0.0.1:1",
		"no such name":                "http://telegram.invalid",
		"a handshake with no answer":  secured(saying("", silent)),
		"hung up in the handshake":    secured(saying("", hungUp)),
		"no TLS where it is expected": secured(saying("HTTP/1.1 400 Bad Request\r\n\r\n", hungUp)),
		"nor anything known":          secured(saying("+OK POP3 ready\r\n", hungUp)),
		"a certificate of nobody's":   untrusted.URL,
		"a handshake refused":         secured(saying("\x15\x03\x03\x00\x02\x02\x28", hungUp)),
		"hung up before an answer":    saying("", hungUp),
		"reset before an answer":      saying("", reset),
		"no answer in time":           saying("", silent),
		"what is no HTTP":             saying("+OK POP3 ready\r\n", hungUp),
		"half an answer":              saying(begun, hungUp),
		"half an answer, then reset":  saying(begun, reset),
		"an answer that stops":        saying(begun, silent),
	}
	type question struct{ Case, Requests, HTTPX string }
	reference.Each(t, "failures", func(q question) error {
		bot := Bot{Token: token, Chat: "4242", API: at[q.Case]}
		answer, err := bot.Write(t.Context(), "hello", 300*time.Millisecond)
		if want := (&Unreachable{q.Requests}); !reflect.DeepEqual(err, error(want)) || answer.Status != 0 {
			return reference.Different(q.Case, fmt.Sprintf("%+v %#v", answer, err), want)
		}
		if _, err := bot.WriteDirectly(t.Context(), "hello", 300*time.Millisecond); !reflect.DeepEqual(err, error(&Unreachable{q.HTTPX})) {
			return reference.Different(q.Case+", for another service", err, q.HTTPX)
		}
		for _, said := range []string{err.Error(), fmt.Sprintf("%+v %#v", err, err), fmt.Sprint(bot), fmt.Sprintf("%+v", &bot)} {
			if strings.Contains(said, "made-up") || strings.Contains(said, "127.0.0.1") {
				return errors.New("the address is said, and the token in it: " + said)
			}
		}
		return nil
	})
	impossible := Bot{Token: "a\x7fmade-up", API: "http://127.0.0.1:1"}
	_, one := impossible.Write(t.Context(), "hello", time.Second)
	_, other := impossible.WriteDirectly(t.Context(), "hello", time.Second)
	for _, err := range []error{one, other} {
		if !reflect.DeepEqual(err, error(&Unreachable{"InvalidURL"})) {
			t.Errorf("a token no address can hold: %v", err)
		}
	}
}

func TestAConnectionThatIsNotMadeInTimeIsNamedSo(t *testing.T) {
	late := &net.OpError{Op: "dial", Err: os.ErrDeadlineExceeded}
	if got := *unreachable(late, false); got != (Unreachable{"ConnectTimeout"}) {
		t.Errorf("%+v", got)
	}
}

func TestARequestEndsWithWhoeverAskedForIt(t *testing.T) {
	address := wire(t, func(c net.Conn) {
		time.Sleep(time.Second)
		_ = c.Close()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	bot := Bot{Token: token, API: address}
	_, one := bot.Write(ctx, "hello", 10*time.Second)
	_, other := bot.WriteDirectly(ctx, "hello", 10*time.Second)
	if !errors.Is(one, context.DeadlineExceeded) || !errors.Is(other, context.DeadlineExceeded) {
		t.Errorf("%v, %v", one, other)
	}
}

func TestEachRequestHasItsOwnConnection(t *testing.T) {
	kept := 0
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if !r.Close {
			kept++
		}
	}))
	defer server.Close()
	for range 2 {
		if _, err := (Bot{Token: token, API: server.URL}).Write(t.Context(), "hello", time.Second); err != nil {
			t.Error(err)
		}
	}
	if kept > 0 {
		t.Errorf("%d connections are kept open, which Telegram may close as a message leaves on one", kept)
	}
}

func TestARedirectionIsNoAnswerToFollow(t *testing.T) {
	elsewhere, asked := botAPI(t, 200, `{"ok": true}`)
	server := httptest.NewServer(http.RedirectHandler(elsewhere, http.StatusTemporaryRedirect))
	defer server.Close()
	answer, err := Bot{Token: token, API: server.URL}.Write(t.Context(), "hello", time.Second)
	if err != nil || answer.Status != http.StatusTemporaryRedirect || answer.Taken() || len(*asked) > 0 {
		t.Errorf("%+v %v, and %v was asked elsewhere", answer, err, *asked)
	}
}

func parsed(t *testing.T, changes map[string]any) *config.Config {
	t.Helper()
	content, err := os.ReadFile("../../tests/test_config.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	for path, value := range changes {
		c.Lay(path, value)
	}
	return c
}

func TestTheBotIsTheConfigurations(t *testing.T) {
	bot, is := FromConfig(parsed(t, map[string]any{"telegram.bot_token": token, "telegram.chat_id": "4242"}))
	if !is || bot != (Bot{Token: token, Chat: "4242"}) {
		t.Errorf("%+v %v", bot, is)
	}
	for _, missing := range []map[string]any{
		{"telegram.bot_token": "", "telegram.chat_id": "4242"}, {"telegram.bot_token": token, "telegram.chat_id": ""},
		{"telegram.bot_token": nil, "telegram.chat_id": "4242"}, {"telegram.bot_token": token, "telegram.chat_id": int64(0)},
	} {
		if bot, is := FromConfig(parsed(t, missing)); is {
			t.Errorf("a bot out of %v: %#v", missing, bot)
		}
	}
}

func TestTheStandInIsOnThisMachineAlone(t *testing.T) {
	c := parsed(t, map[string]any{"telegram.bot_token": token, "telegram.chat_id": "4242"})
	for given, taken := range map[string]bool{
		"http://127.0.0.1:8080": true, "http://[::1]:8080": true, "https://10.0.0.1": false, "http://127.0.0.1.example.org": false,
		"http://example.org/127.0.0.1": false, "http://user@example.org": false, "http://localhost": false, "": false, "::": false,
	} {
		t.Setenv(StandIn, given)
		if bot, _ := FromConfig(c); (bot.API == given) != (taken || given == "") || !taken && bot.API != "" {
			t.Errorf("%q leads to %q", given, bot.API)
		}
	}
}

// aQueue takes the messages, or refuses them all.
type aQueue struct {
	refuses error
	taken   []string
	closed  int
}

func (q *aQueue) Connect(context.Context) error { return q.refuses }
func (q *aQueue) Close()                        { q.closed++ }
func (q *aQueue) Publish(_ context.Context, message []byte) error {
	if q.refuses == nil {
		q.taken = append(q.taken, string(message))
	}
	return q.refuses
}

func aSender(t *testing.T, q *aQueue, api string, changes map[string]any) (*Sender, *bytes.Buffer) {
	t.Helper()
	t.Setenv(StandIn, api)
	var said bytes.Buffer
	sender := NewSender(parsed(t, changes), slog.New(slog.NewTextHandler(&said, &slog.HandlerOptions{
		Level: slog.LevelDebug,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	})))
	sender.queue = q
	return sender, &said
}

var aBot = map[string]any{"telegram.bot_token": token, "telegram.chat_id": "4242"}

func lines(said *bytes.Buffer) []string {
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(said.String(), " logger=src.mq_telegram.async_tools", ""), "\n"), "\n")
}

func TestAMessageGoesThroughTheQueueWhenItTakesIt(t *testing.T) {
	api, asked := botAPI(t, 200, `{"ok": true}`)
	queue := &aQueue{}
	sender, said := aSender(t, queue, api, aBot)
	for _, text := range []string{"Position p1 sold", "Été"} {
		if err := sender.Send(t.Context(), text); err != nil {
			t.Fatal(err)
		}
	}
	sender.Close()
	sender.Close()
	if want := []string{`{"message": "Position p1 sold"}`, `{"message": "\u00c9t\u00e9"}`}; !slices.Equal(queue.taken, want) || len(*asked) > 0 {
		t.Errorf("the queue took %q, Telegram was asked %v", queue.taken, *asked)
	}
	if queue.closed != 2 {
		t.Errorf("the queue was closed %d times", queue.closed)
	}
	if want := []string{
		`level=INFO msg="AsyncTelegramSender connected to RabbitMQ."`,
		`level=DEBUG msg="Telegram message published (16 chars)"`, `level=DEBUG msg="Telegram message published (3 chars)"`,
		`level=INFO msg="AsyncTelegramSender connection closed."`,
	}; !slices.Equal(lines(said), want) {
		t.Errorf("%s", said)
	}
}

func TestAServiceMayConnectBeforeItHasAnythingToSay(t *testing.T) {
	queue := &aQueue{refuses: errors.New("RabbitMQ is down")}
	sender, said := aSender(t, queue, "", aBot)
	if err := sender.Connect(t.Context()); !errors.Is(err, queue.refuses) || said.Len() > 0 {
		t.Errorf("%v, and said %s", err, said)
	}
	sender.Close() // nothing was open
	queue.refuses = nil
	if err := sender.Connect(t.Context()); err != nil {
		t.Error(err)
	}
	if want := []string{`level=INFO msg="AsyncTelegramSender connected to RabbitMQ."`}; !slices.Equal(lines(said), want) {
		t.Errorf("%s", said)
	}
}

func TestWhatRabbitMQDoesNotTakeIsSentToTelegramItself(t *testing.T) {
	api, asked := botAPI(t, 200, `{"ok": true}`)
	sender, said := aSender(t, &aQueue{refuses: errors.New("RabbitMQ is down")}, api, aBot)
	if err := sender.Send(t.Context(), "No price for position p1 since 14:30:40"); err != nil {
		t.Error(err)
	}
	if want := []request{{"/bot" + token + "/sendMessage", "application/json", `{"chat_id": "4242", "text": "No price for position p1 since 14:30:40"}`}}; !slices.Equal(*asked, want) {
		t.Errorf("%v", *asked)
	}
	if want := []string{`level=WARN msg="RabbitMQ did not take a Telegram message (AMQPConnectionError): sent to Telegram directly."`}; !slices.Equal(lines(said), want) {
		t.Errorf("%s", said)
	}
}

func TestAMessageNeitherTookFailsWithWhatTheQueueSaid(t *testing.T) {
	down := errors.New("RabbitMQ is down")
	refusing, _ := botAPI(t, 502, `<html>`)
	for name, c := range map[string]struct {
		api, line string
		bot       map[string]any
	}{
		"Telegram refuses it": {refusing, "HTTPStatusError", aBot},
		"nobody answers":      {"http://127.0.0.1:1", "ConnectError", aBot},
		"no bot is set":       {refusing, "", map[string]any{"telegram.bot_token": "", "telegram.chat_id": "4242"}},
	} {
		sender, said := aSender(t, &aQueue{refuses: down}, c.api, c.bot)
		if err := sender.Send(t.Context(), "hello"); !errors.Is(err, down) {
			t.Errorf("%s: %v", name, err)
		}
		want := []string{`level=WARN msg="RabbitMQ did not take a Telegram message (AMQPConnectionError): sent to Telegram directly."`}
		if c.line != "" {
			want = append(want, `level=ERROR msg="Telegram did not take the message sent directly either: `+c.line+`"`)
		}
		if !slices.Equal(lines(said), want) || strings.Contains(said.String(), "made-up") {
			t.Errorf("%s: %s", name, said)
		}
	}
}

func TestNothingIsSentForWhoeverWaitsNoMore(t *testing.T) {
	api, asked := botAPI(t, 200, `{"ok": true}`)
	sender, said := aSender(t, &aQueue{refuses: context.Canceled}, api, aBot)
	over, end := context.WithCancel(t.Context())
	end()
	if err := sender.Send(over, "hello"); !errors.Is(err, context.Canceled) || said.Len() > 0 || len(*asked) > 0 {
		t.Errorf("%v, said %s, asked %v", err, said, *asked)
	}

	waiting, giveUp := context.WithCancel(t.Context())
	defer giveUp()
	slow := wire(t, func(c net.Conn) {
		giveUp()
		time.Sleep(100 * time.Millisecond)
		_ = c.Close()
	})
	sender, said = aSender(t, &aQueue{refuses: errors.New("RabbitMQ is down")}, slow, aBot)
	if err := sender.Send(waiting, "hello"); err == nil || len(lines(said)) != 1 {
		t.Errorf("%v, said %s", err, said)
	}
}

func TestAMessageIsInTheQueueOfTheTelegramService(t *testing.T) {
	address := os.Getenv("WATA_TEST_RABBITMQ")
	if address == "" {
		if os.Getenv("WATA_TEST_REQUIRE_LIVE") != "" {
			t.Fatal("WATA_TEST_RABBITMQ names no RabbitMQ, and this run is meant to use one")
		}
		t.Skip("WATA_TEST_RABBITMQ names no RabbitMQ (python -m conformance.fakes.broker stands in for one)")
	}
	login, host, _ := strings.Cut(address, "@")
	user, password, _ := strings.Cut(login, ":")
	c := parsed(t, map[string]any{
		"rabbitmq.hostname": host, "rabbitmq.authentication.username": user, "rabbitmq.authentication.password": password,
	})
	log := slog.New(slog.DiscardHandler)
	sender := NewSender(c, log)
	defer sender.Close()
	if err := sender.Send(t.Context(), "through the queue"); err != nil {
		t.Fatal(err)
	}
	ctx, done := context.WithTimeout(t.Context(), 10*time.Second)
	defer done()
	rabbit.FromConfig(c, log).Consume(ctx, rabbit.Telegram, func(message []byte) error {
		if string(message) == `{"message": "through the queue"}` { // and not one that another test left there
			done()
		}
		return nil
	})
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Error("the message never came")
	}
}

// silent is a queue that takes nothing and says nothing, as RabbitMQ is once it is short of memory or of disk.
type silent struct {
	aQueue
	asked int
}

func (q *silent) Publish(ctx context.Context, message []byte) error {
	q.asked++
	if q.refuses != nil {
		<-ctx.Done()
		return ctx.Err()
	}
	return q.aQueue.Publish(ctx, message)
}

// Whoever says something, the trader first, is not held by a queue that does not answer: Python waits for it with no end.
func TestAQueueThatDoesNotAnswerHoldsNobody(t *testing.T) {
	api, asked := botAPI(t, 200, `{"ok": true}`)
	sender, _ := aSender(t, nil, api, aBot)
	queue := &silent{aQueue: aQueue{refuses: errors.New("it is short of memory")}}
	sender.queue = queue
	from := time.Now()
	for range 3 {
		if err := sender.Send(t.Context(), "Position p1 sold"); err != nil {
			t.Error(err)
		}
	}
	if long := time.Since(from); long < queueWithin || long > queueWithin+2*time.Second || len(*asked) != 3 || queue.asked != 1 {
		t.Errorf("3 messages take %s, the queue asked %d times and Telegram %d", long, queue.asked, len(*asked))
	}
	sender.silent.Store(0) // a minute later
	queue.refuses = nil
	if err := sender.Send(t.Context(), "Position p2 sold"); err != nil || len(queue.taken) != 1 || len(*asked) != 3 {
		t.Errorf("once it answers again, it takes %v (%v)", queue.taken, err)
	}
}
