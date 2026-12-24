package capital

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/reference"
)

// happening is something at a moment, in microseconds from the start: [12500, "hears", "a text"].
type happening [3]any

func happened(at int64, what, text string) happening { return happening{float64(at), what, text} }

// taking is how the other end of the stream takes a connection, and what it does on it so many milliseconds after.
type taking struct {
	At      int64
	Opens   string
	Answers bool
	Says    []happening
}

// loggingIn is how Capital.com takes a login.
type loggingIn struct {
	At, Takes int64
	Status    int
	Headers   map[string]string
	Answer    string
}

// look is how the stream stands at a moment.
type look struct {
	At          int64
	Since       *int64
	Connections int
	LastBreak   string `json:"last_break"`
	Answers     map[string]string
}

// otherEnd stands for Capital.com: it takes the logins and the connections as it is told to, and notes what it hears.
type otherEnd struct {
	begun       time.Time
	logins      []loggingIn
	connections []taking
	looked      func()

	mu    sync.Mutex
	asked []happening // the logins and the connections
	heard []happening
}

func (e *otherEnd) now() int64 { return time.Since(e.begun).Microseconds() }

func (e *otherEnd) note(what, text string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.heard = append(e.heard, happened(e.now(), what, text))
}

var errNotAsked = errors.New("Python asked for no more")

func (e *otherEnd) logsIn(r *http.Request) (*http.Response, error) {
	e.mu.Lock()
	e.asked = append(e.asked, happened(e.now(), "login", ""))
	if len(e.logins) == 0 {
		e.mu.Unlock()
		return nil, errNotAsked
	}
	next := e.logins[0]
	e.logins = e.logins[1:]
	e.mu.Unlock()
	if err := pause.For(r.Context(), time.Duration(next.Takes)*time.Millisecond); err != nil {
		return nil, err
	}
	headers := http.Header{}
	for name, value := range next.Headers {
		headers.Set(name, value)
	}
	return &http.Response{StatusCode: next.Status, Header: headers, Body: io.NopCloser(strings.NewReader(next.Answer)), Request: r}, nil
}

func (e *otherEnd) opens(r *http.Request) (*http.Response, error) {
	e.mu.Lock()
	e.asked = append(e.asked, happened(e.now(), "connection", ""))
	if len(e.connections) == 0 {
		e.mu.Unlock()
		return nil, errNotAsked
	}
	next := e.connections[0]
	e.connections = e.connections[1:]
	e.mu.Unlock()
	trace := httptrace.ContextClientTrace(r.Context())
	trace.GetConn("")
	if next.Opens == "refused" {
		return nil, &net.OpError{Op: "dial", Err: syscall.EPERM}
	}
	trace.GotConn(httptrace.GotConnInfo{})
	switch next.Opens {
	case "hung up":
		return nil, io.EOF
	case "silent":
		<-r.Context().Done()
		return nil, r.Context().Err()
	case "yes":
		near, far := ends()
		(&talk{otherEnd: e, far: far, answers: next.Answers}).begin(next.Says)
		accepted := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		return &http.Response{StatusCode: http.StatusSwitchingProtocols, Body: near, Request: r, Header: http.Header{
			"Upgrade": {"websocket"}, "Connection": {"Upgrade"}, "Sec-Websocket-Accept": {base64.StdEncoding.EncodeToString(accepted[:])},
		}}, nil
	}
	code, elsewhere, _ := strings.Cut(next.Opens, " ")
	status, err := strconv.Atoi(code)
	return &http.Response{StatusCode: status, Header: http.Header{"Location": {elsewhere}}, Body: http.NoBody, Request: r}, err
}

// The frames of a WebSocket by what they are.
const (
	textFrame  = 0x1
	closeFrame = 0x8
	pingFrame  = 0x9
	pongFrame  = 0xA
)

// talk is the server's side of a WebSocket, frame by frame.
type talk struct {
	*otherEnd
	far     *end
	answers bool // Capital.com's own pings

	turn   sync.Mutex
	silent bool // it says nothing any more
	noPong bool // it answers no ping any more
	closes bool // it said that it closes
}

func (s *talk) begin(says []happening) {
	for _, next := range says {
		time.AfterFunc(time.Duration(next[0].(float64))*time.Millisecond, func() { s.does(next[1].(string), next[2].(string)) })
	}
	go func() {
		defer s.note("is left", "")
		for from := bufio.NewReader(s.far); ; {
			kind, content, err := nextFrame(from)
			if err != nil {
				return
			}
			s.hears(kind, content)
		}
	}()
}

// nextFrame reads a frame, of which each byte is masked as a client's are.
func nextFrame(from *bufio.Reader) (kind byte, content []byte, err error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(from, head); err != nil {
		return 0, nil, err
	}
	long := uint64(head[1] & 0x7F)
	if long >= 126 {
		more := make([]byte, map[uint64]int{126: 2, 127: 8}[long])
		if _, err := io.ReadFull(from, more); err != nil {
			return 0, nil, err
		}
		long = binary.BigEndian.Uint64(append(make([]byte, 8-len(more)), more...))
	}
	masked := make([]byte, 4+long)
	_, err = io.ReadFull(from, masked)
	for i := range masked[4:] {
		masked[4+i] ^= masked[i%4]
	}
	return head[0] & 0x0F, masked[4:], err
}

// says sends a frame.
func (s *talk) says(kind byte, content []byte) {
	if s.silent {
		return
	}
	head := []byte{0x80 | kind, byte(len(content))}
	if len(content) >= 126 {
		head = binary.BigEndian.AppendUint16([]byte{0x80 | kind, 126}, uint16(len(content)))
	}
	_, _ = s.far.Write(append(head, content...))
}

func (s *talk) hears(kind byte, content []byte) {
	s.turn.Lock()
	defer s.turn.Unlock()
	switch kind {
	case textFrame:
		s.note("hears", string(content))
		if s.answers && bytes.Contains(content, []byte(`"ping"`)) {
			time.AfterFunc(20*time.Millisecond, func() {
				s.does("says", `{"status": "OK", "destination": "ping", "correlationId": "2", "payload": {}}`)
			})
		}
	case pingFrame:
		s.note("is asked", "")
		if !s.noPong {
			s.says(pongFrame, content)
		}
	case closeFrame:
		said := "1005 "
		if len(content) >= 2 {
			said = fmt.Sprintf("%d %s", binary.BigEndian.Uint16(content), content[2:])
		}
		s.note("is told", said)
		if !s.closes {
			s.says(closeFrame, content)
		}
		if s.closes = true; !s.silent {
			s.far.out.end(io.EOF)
		}
	}
}

// does does what the script says next.
func (s *talk) does(what, text string) {
	if what == "is looked at" {
		s.looked()
		return
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	switch what {
	case "falls silent":
		s.silent = true
	case "answers no ping":
		s.noPong = true
	case "is gone":
		s.far.out.end(io.EOF)
	case "says":
		if !s.closes {
			s.says(textFrame, []byte(text))
		}
	case "closes":
		code, reason, _ := strings.Cut(text, " ")
		number, _ := strconv.Atoi(code)
		content := append(binary.BigEndian.AppendUint16(nil, uint16(number)), reason...)
		if code == "1005" {
			content = nil
		}
		if !s.closes {
			s.says(closeFrame, content)
		}
		s.closes = true
	}
}

// roundTrip is a way to a server that is not the network's.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTheStreamIsHeldAsPythonHoldsIt(t *testing.T) {
	reference.Each(t, "streams", func(c struct {
		Shut        [][2]int64
		Stops, Over int64
		Logins      []loggingIn
		Connections []taking
		Quotes      []quotedAt
		Looks       []look
		Heard, Said []happening
	}) (wrong error) {
		synctest.Test(t, func(t *testing.T) {
			log, logger := newBook()
			capitalCom := &otherEnd{begun: time.Now(), logins: c.Logins, connections: c.Connections}
			client := reaching(roundTrip(capitalCom.logsIn), logger)
			var quotes []quotedAt
			stream := NewStream(client, []string{"US100", "DE40"}, func(q Quote) {
				one := quotedAt{At: capitalCom.now(), Epic: q.Epic, Bid: reference.Float(q.Bid), Ask: reference.Float(q.Ask)}
				if !q.Quoted.IsZero() {
					one.Quoted = new(q.Quoted.UnixMilli())
				}
				quotes = append(quotes, one)
			}, func() bool {
				for _, shut := range c.Shut {
					if now := capitalCom.now() / 1000; shut[0] <= now && now < shut[1] {
						return false
					}
				}
				return true
			})
			stream.http.Transport = roundTrip(capitalCom.opens)
			var looks []look
			capitalCom.looked = func() {
				status := stream.Status()
				seen := look{capitalCom.now(), nil, status.Connections, status.LastBreak, status.Answers}
				if !status.Since.IsZero() {
					seen.Since = new(status.Since.Sub(capitalCom.begun).Microseconds())
				}
				capitalCom.mu.Lock()
				defer capitalCom.mu.Unlock()
				looks = append(looks, seen)
			}

			ctx, stop := context.WithCancel(t.Context())
			time.AfterFunc(time.Duration(c.Stops)*time.Millisecond, stop)
			stream.Run(ctx)
			capitalCom.looked()
			over := capitalCom.now()
			synctest.Wait()

			var said, asked []happening
			for _, line := range log.said() {
				said = append(said, happened(line.At.Microseconds(), line.Level, strings.TrimPrefix(line.Text, "src.capital_feed.client: ")))
			}
			for _, login := range c.Logins {
				asked = append(asked, happened(login.At, "login", ""))
			}
			for _, connection := range c.Connections {
				asked = append(asked, happened(connection.At, "connection", ""))
			}
			for _, compared := range []struct {
				what      string
				got, want []happening
			}{
				{"asked", apart(capitalCom.asked, "login"), apart(asked, "login")},
				{"heard", apart(capitalCom.heard, "is asked"), apart(c.Heard, "is asked")},
				{"the log", said, c.Said},
				{"quoted", ofQuotes(quotes), ofQuotes(c.Quotes)},
				{"seen", ofLooks(looks), ofLooks(c.Looks)},
				{"over", []happening{happened(over, "", "")}, []happening{happened(c.Over, "", "")}},
			} {
				if wrong = alike(compared.what, compared.got, compared.want); wrong != nil {
					return
				}
			}
		})
		return wrong
	})
}

// apart puts those of one kind before the others, each in its order: two that come at one moment do in any order.
func apart(all []happening, kind string) []happening {
	var those, others []happening
	for _, one := range all {
		if one[1] == kind {
			those = append(those, one)
		} else {
			others = append(others, one)
		}
	}
	return append(those, others...)
}

// quotedAt is a quote, and when it was read.
type quotedAt struct {
	At       int64
	Epic     string
	Bid, Ask reference.Float
	Quoted   *int64
}

func ofQuotes(quotes []quotedAt) []happening {
	var said []happening
	for _, q := range quotes {
		quoted := "at no time"
		if q.Quoted != nil {
			quoted = strconv.FormatInt(*q.Quoted, 10)
		}
		said = append(said, happened(q.At, "", fmt.Sprint(q.Epic, " ", float64(q.Bid), " ", float64(q.Ask), " ", quoted)))
	}
	return said
}

func ofLooks(looks []look) []happening {
	var said []happening
	for _, l := range looks {
		if l.Since != nil {
			said = append(said, happened(*l.Since, "since", ""))
		}
		var answers []string
		for _, epic := range []string{"US100", "DE40", "OIL_CRUDE", "BRK.B"} {
			if answer, is := l.Answers[epic]; is {
				answers = append(answers, epic+"="+answer)
			}
		}
		said = append(said, happened(l.At, "seen", fmt.Sprint(l.Connections, " ", l.LastBreak, " ", answers)))
	}
	return said
}

// alike says what differs first between what happened in Go and in Python.
func alike(what string, got, want []happening) error {
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || got[i][1] != want[i][1] || got[i][2] != want[i][2] || math.Abs(got[i][0].(float64)-want[i][0].(float64)) > 60_000 {
			from := max(0, i-1)
			return reference.Different(fmt.Sprint(what, " ", i), got[min(from, len(got)):min(i+2, len(got))], want[min(from, len(want)):min(i+2, len(want))])
		}
	}
	return nil
}

func TestAMessageOfAMillionBytesIsTheLongestTaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log, logger := newBook()
		client := reaching(&watchful{}, logger)
		quotes := 0
		stream := NewStream(client, []string{"US100"}, func(Quote) { quotes++ }, func() bool { return true })
		stream.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			other := &otherEnd{begun: time.Now(), connections: []taking{{Opens: "yes"}}}
			answer, err := other.opens(r)
			if err != nil {
				return nil, err
			}
			long := func(most int) []byte {
				const quote = `{"destination": "quote", "payload": {"epic": "US100", "bid": 1, "ofr": 2}}`
				return []byte(quote + strings.Repeat(" ", most-len(quote)))
			}
			far := &end{in: answer.Body.(*end).out, out: answer.Body.(*end).in}
			go func() {
				for _, content := range [][]byte{long(1 << 20), long(1<<20 + 1)} {
					_, _ = far.Write(append(binary.BigEndian.AppendUint64([]byte{0x80 | textFrame, 127}, uint64(len(content))), content...))
				}
			}()
			return answer, nil
		})
		ctx, stop := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer stop()
		stream.Run(ctx)
		synctest.Wait()
		lines := log.said()
		if said := lines[len(lines)-1].Text; quotes != 1 || said !=
			"src.capital_feed.client: Capital.com stream interrupted: sent 1009 (message too big); no close frame received" {
			t.Errorf("%d quotes, then %s", quotes, said)
		}
	})
}

func TestWhyTheStreamIsNotOpened(t *testing.T) {
	dialled := func(err error) error { return &net.OpError{Op: "dial", Net: "tcp", Err: err} }
	for want, err := range map[string]error{
		"[Errno -2] Name or service not known":            dialled(&net.DNSError{IsNotFound: true}),
		"[Errno -3] Temporary failure in name resolution": dialled(&net.DNSError{IsTemporary: true}),
		"[Errno 1] Operation not permitted":               dialled(os.NewSyscallError("connect", syscall.EPERM)),
		"x509: certificate signed by unknown authority":   x509.UnknownAuthorityError{},
	} {
		if said := unopened(err, false, nil); said.Error() != want {
			t.Errorf("%v is said %q", err, said)
		}
	}
}

// A stream that says nothing while every market is closed is kept: its silence is the normal state then.
func TestASilentStreamIsKeptWhileTheMarketsAreClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, logger := newBook()
		capitalCom := &otherEnd{
			begun:       time.Now(),
			logins:      []loggingIn{{Status: 200, Headers: map[string]string{"CST": "cst-1", "X-SECURITY-TOKEN": "token-1"}, Answer: "{}"}},
			connections: []taking{{Opens: "yes", Answers: true}},
		}
		stream := NewStream(reaching(roundTrip(capitalCom.logsIn), logger), []string{"US100"}, func(Quote) {}, func() bool { return false })
		stream.http.Transport = roundTrip(capitalCom.opens)
		ctx, stop := context.WithCancel(t.Context())
		over := make(chan struct{})
		go func() { stream.Run(ctx); close(over) }()
		time.Sleep(3 * longestSilence)
		if status := stream.Status(); status.Since.IsZero() || status.Connections != 1 || status.LastBreak != "" {
			t.Errorf("the stream: %+v", status)
		}
		stop()
		<-over
	})
}
