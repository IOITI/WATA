package stream

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// What a frame of a WebSocket holds (RFC 6455, 5.2).
const (
	goingOn = 0x0
	text    = 0x1
	binaryF = 0x2
	closing = 0x8
	ping    = 0x9
	pong    = 0xA
)

// standIn is Saxo's side of a connection: a WebSocket's server written by hand, that does what it did to Python's client.
type standIn struct {
	wire    net.Conn
	does    connection
	began   time.Time
	writing chan struct{} // holds one while something is written: a client that does not read may keep it so for long

	mu     sync.Mutex
	deaf   bool // it no longer answers
	closed bool // it said it closes, or left
	connection
}

func (s *standIn) serve() {
	in := bufio.NewReader(s.wire)
	request, err := http.ReadRequest(in)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.Address = fmt.Sprintf("%s %s %s", request.Method, request.RequestURI, request.Proto)
	s.mu.Unlock()
	time.Sleep(milliseconds(s.does.After))
	switch s.does.Opens {
	case "silent":
		_, _ = io.Copy(io.Discard, in)
	case "401":
		s.send("HTTP/1.1 401 Unauthorized\r\nContent-Length: 0\r\n\r\n")
	case "503":
		s.send("HTTP/1.1 503 Service Unavailable\r\nContent-Length: 4\r\n\r\nbusy")
	case "garbage":
		s.send("hello\r\n\r\n")
	case "yes":
		s.send("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
			accepted(request.Header.Get("Sec-WebSocket-Key")) + "\r\n\r\n")
		go s.speak()
		s.hear(in)
	}
	_ = s.wire.Close()
}

// accepted is what a server answers to the key of a client.
func accepted(key string) string {
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func (s *standIn) send(what string) {
	s.writing <- struct{}{}
	defer func() { <-s.writing }()
	_, _ = io.WriteString(s.wire, what)
}

// frame is one of a server's: unmasked.
func frame(kind byte, data []byte, last bool) string {
	head := []byte{kind}
	if last {
		head[0] |= 0x80
	}
	switch n := len(data); {
	case n < 126:
		head = append(head, byte(n))
	case n < 1<<16:
		head = binary.BigEndian.AppendUint16(append(head, 126), uint16(n))
	default:
		head = binary.BigEndian.AppendUint64(append(head, 127), uint64(n))
	}
	return string(head) + string(data)
}

func (s *standIn) speak() {
	for _, one := range s.does.Then {
		time.Sleep(time.Until(s.began.Add(milliseconds(one.at))))
		data, err := hex.DecodeString(one.data)
		if err != nil {
			panic(err)
		}
		switch one.what {
		case "frame":
			s.send(frame(binaryF, data, true))
		case "part":
			s.send(frame(binaryF, data, false))
		case "rest":
			s.send(frame(goingOn, data, true))
		case "text":
			s.send(frame(text, data, true))
		case "ping":
			s.send(frame(ping, data, true))
		case "deaf":
			s.mu.Lock()
			s.deaf = true
			s.mu.Unlock()
		case "close":
			s.leaves()
			s.send(frame(closing, data, true))
		case "drop":
			s.leaves()
			_ = s.wire.Close()
		default:
			panic(one.what)
		}
	}
}

func (s *standIn) leaves() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

func (s *standIn) hears(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Heard = append(s.Heard, event{time.Since(s.began).Round(time.Millisecond).Milliseconds(), what, ""})
}

func (s *standIn) is(state *bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *state
}

// hear takes what the client says, up to the end of the connection.
func (s *standIn) hear(in *bufio.Reader) {
	pings, ended := 0, false
	for {
		kind, data, err := readFrame(in)
		if err != nil {
			if !ended && !s.is(&s.closed) {
				s.hears("gone")
			}
			return
		}
		switch kind {
		case ping:
			s.hears("ping")
			if pings < len(s.does.Pongs) {
				takes := milliseconds(s.does.Pongs[pings])
				go func() {
					time.Sleep(takes)
					s.send(frame(pong, data, true))
				}()
			}
			pings++
		case pong:
			s.hears("pong " + string(data))
		case closing:
			code, reason := 1005, ""
			if len(data) > 0 {
				code, reason = int(binary.BigEndian.Uint16(data)), string(data[2:])
			}
			s.hears(fmt.Sprintf("close %d %s", code, reason))
			if s.is(&s.deaf) {
				ended = true
				continue
			}
			if !s.is(&s.closed) {
				s.send(frame(closing, data, true))
			}
			return
		}
	}
}

// readFrame reads the next frame of a client's: masked, and whole.
func readFrame(in *bufio.Reader) (kind byte, data []byte, err error) {
	head := [2]byte{}
	if _, err := io.ReadFull(in, head[:]); err != nil {
		return 0, nil, err
	}
	n := uint64(head[1] & 0x7F)
	if n > 125 {
		size := make([]byte, map[uint64]int{126: 2, 127: 8}[n])
		if _, err := io.ReadFull(in, size); err != nil {
			return 0, nil, err
		}
		n = 0
		for _, one := range size {
			n = n<<8 | uint64(one)
		}
	}
	mask := [4]byte{}
	if _, err := io.ReadFull(in, mask[:]); err != nil {
		return 0, nil, err
	}
	data = make([]byte, n)
	if _, err := io.ReadFull(in, data); err != nil {
		return 0, nil, err
	}
	for i := range data {
		data[i] ^= mask[i%4]
	}
	return head[0] & 0x0F, data, nil
}
