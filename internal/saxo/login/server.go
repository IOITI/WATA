package login

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pause"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
)

const (
	// answerWithin is how long Saxo's login server has to take a connection, and then for each part of its answer.
	answerWithin = 10 * time.Second
	// redirections are followed, so many at most.
	redirections = 30
)

// renewalPauses are those before a renewal is asked for again, when no answer came or Saxo could not give one.
var renewalPauses = []time.Duration{time.Second, 2 * time.Second}

// server is Saxo's login server, which turns a refresh token, or the code of a login, into tokens.
//
// Each request is a connection of its own: there is one every twenty minutes. It leaves once, whatever happens to it, as
// the token it carries is good for one use; and only from the server that leads, where WATA has several.
type server struct {
	address string
	app     app
	sure    func(ctx context.Context) error // Options.Sure
	log     *slog.Logger

	// A test's own: less time than answerWithin, a server that is not Saxo's.
	within  time.Duration
	trusted *tls.Config
	dial    func(ctx context.Context, network, address string) (net.Conn, error)
}

// renew asks for tokens with a refresh token. It gives none when Saxo does not: refused is told why, each time it is, and
// "" once they came. No answer, or one that says Saxo cannot give them now, is asked for again, twice; a refusal of the
// token is not. (Saxo takes the token once: had it taken the first request whose answer is lost, its tokens are lost too, and
// asking again costs nothing.) Its error is errRefused when asking again later is of no use either, the end of ctx, or an
// unasked.
func (s *server) renew(ctx context.Context, token string, refused func(why string)) (*pyjson.Object, error) {
	form := form("grant_type", "refresh_token", "refresh_token", token, "client_id", s.app.key, "client_secret", s.app.secret)
	for attempt := 0; ; attempt++ {
		given, err := s.post(ctx, form)
		kept := (*unasked)(nil)
		switch {
		case errors.As(err, &kept):
			s.log.Error("The login is not renewed: " + err.Error())
			return nil, err
		case err != nil:
			why := fmt.Sprintf("no answer from Saxo's token endpoint (%s)", saxo.Kind(err))
			refused(why)
			s.log.Error("Error refreshing the access token: " + why)
		case given.status == http.StatusCreated:
			found, err := given.object()
			if err != nil { // the token sent is of no use any more, and those Saxo gave for it are lost
				why := fmt.Sprintf("its answer holds no tokens that can be read (%s)", saxo.Kind(err))
				refused(why)
				s.log.Error("Saxo renewed the login, but " + why)
				return nil, errRefused
			}
			s.log.Info("Successfully refreshed access token")
			refused("")
			return found, nil
		default:
			// Kept and said: a refusal dropped in silence is a login lapsed that nobody can explain.
			why := given.refusal(token)
			refused(why)
			s.log.Error("Saxo refused to renew the access token: " + why)
			if !isTransient(given.status) {
				return nil, errRefused
			}
		}
		if attempt == len(renewalPauses) {
			return nil, nil
		}
		if err := pause.For(ctx, renewalPauses[attempt]); err != nil {
			return nil, err
		}
	}
}

func isTransient(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	}
	return false
}

// exchange has a code turned into tokens. It gives none when Saxo does not: the log says why. Its error is that of a code
// that never left: an unasked, or an errUnsent.
func (s *server) exchange(ctx context.Context, code string) (*pyjson.Object, error) {
	given, err := s.post(ctx, form("grant_type", "authorization_code", "code", code, "redirect_uri", s.app.redirect,
		"client_id", s.app.key, "client_secret", s.app.secret))
	if kept := (*unasked)(nil); errors.As(err, &kept) || errors.Is(err, errUnsent) {
		s.log.Error(fmt.Sprintf("The code handed over was not sent to Saxo: %v", err))
		return nil, err
	}
	if err == nil && given.status != http.StatusCreated {
		s.log.Error("Failed to exchange code for token: " + given.text())
		return nil, nil
	}
	found := (*pyjson.Object)(nil)
	if err == nil {
		s.log.Info("Successfully exchanged code for token")
		found, err = given.object()
	}
	if err != nil {
		s.log.Error(fmt.Sprintf("Error exchanging code for token: %v", err))
		return nil, nil //nolint:nilerr // said: the code may have been used up
	}
	return found, nil
}

// errUnsent marks what kept a form from leaving: Saxo's login server could not be reached.
var errUnsent = errors.New("nothing was sent")

// unasked is something that Saxo was not asked, for the reason under it.
type unasked struct{ cause error }

func (u *unasked) Kind() string  { return saxo.Kind(u.cause) }
func (u *unasked) Unwrap() error { return u.cause }
func (u *unasked) Error() string { return u.cause.Error() }

// mayAsk says why Saxo may not be given now what it takes once.
func (s *server) mayAsk(ctx context.Context) error {
	if s.sure == nil {
		return nil
	}
	if err := s.sure(ctx); err != nil {
		return &unasked{err}
	}
	return nil
}

// form writes the fields of a form in the order given, those without a value left out.
func form(namesAndValues ...string) string {
	fields := make([]string, 0, len(namesAndValues)/2)
	for i := 0; i < len(namesAndValues); i += 2 {
		if value := namesAndValues[i+1]; value != "" {
			fields = append(fields, namesAndValues[i]+"="+url.QueryEscape(value))
		}
	}
	return strings.Join(fields, "&")
}

// given is an answer of the login server, whole.
type given struct {
	status  int
	headers http.Header
	body    []byte
}

// post sends a form and gives what came back. Its error has the name that requests, the library WATA's Python asked with,
// gave to what went wrong: the operator reads it in the message that says that Saxo renews the login no more.
func (s *server) post(ctx context.Context, form string) (*given, error) {
	if err := s.mayAsk(ctx); err != nil {
		return nil, err
	}
	within := cmp.Or(s.within, answerWithin)
	dial := s.dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: within}).DialContext
	}
	only := new(http.Protocols)
	only.SetHTTP1(true)
	line := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			connection, err := dial(ctx, network, address)
			if err != nil {
				return nil, err
			}
			return patient{connection, within}, nil
		},
		TLSClientConfig:    s.trusted,
		Protocols:          only,
		DisableCompression: true, // saxo.Decoded does it: what is asked for is said below
	}
	defer line.CloseIdleConnections()
	client := http.Client{Transport: line, CheckRedirect: func(_ *http.Request, before []*http.Request) error {
		if len(before) > redirections {
			return errTooMany
		}
		return nil
	}}
	insecure, reached := atomic.Bool{}, atomic.Bool{}
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) { insecure.Store(err != nil) },
		GotConn:          func(httptrace.GotConnInfo) { reached.Store(true) },
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.address, strings.NewReader(form))
	if err != nil {
		return nil, err
	}
	request.Header = http.Header{
		"User-Agent":      {"python-requests/2.33.1"},
		"Accept-Encoding": {"gzip, deflate"},
		"Accept":          {"*/*"},
		"Connection":      {"keep-alive"},
		"Content-Type":    {"application/x-www-form-urlencoded"},
	}
	response, err := client.Do(request)
	if err != nil {
		why := &failure{lost(err, insecure.Load()), err.Error(), err}
		if !reached.Load() {
			why.cause = errors.Join(errUnsent, err)
		}
		return nil, why
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, &failure{cut(err), err.Error(), err}
	}
	if body, err = saxo.Decoded(response.Header, body); err != nil {
		return nil, &failure{"ContentDecodingError", err.Error(), err}
	}
	return &given{response.StatusCode, response.Header, body}, nil
}

// patient is a connection each read and write of which has a time of its own, as a socket's timeout is counted.
type patient struct {
	net.Conn
	within time.Duration
}

func (p patient) Read(into []byte) (int, error) {
	if err := p.SetReadDeadline(time.Now().Add(p.within)); err != nil {
		return 0, err
	}
	return p.Conn.Read(into)
}

func (p patient) Write(from []byte) (int, error) {
	if err := p.SetWriteDeadline(time.Now().Add(p.within)); err != nil {
		return 0, err
	}
	return p.Conn.Write(from)
}

var errTooMany = errors.New("too many redirections")

// lost is the name of what kept an answer from beginning. insecure says that it was TLS.
func lost(err error, insecure bool) string {
	dialled := (*net.OpError)(nil)
	switch {
	case errors.Is(err, errTooMany):
		return "TooManyRedirects"
	case isLate(err) && errors.As(err, &dialled) && dialled.Op == "dial":
		return "ConnectTimeout"
	case isLate(err):
		return "ReadTimeout"
	case insecure:
		return "SSLError"
	}
	return "ConnectionError"
}

// cut is the name of what kept an answer that had begun from ending.
func cut(err error) string {
	if isLate(err) {
		return "ConnectionError"
	}
	return "ChunkedEncodingError"
}

// isLate says whether time ran out. The Timeout of net/http's own error does not say it of all that it holds.
func isLate(err error) bool {
	return errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded)
}

// object reads the tokens of an answer.
func (g *given) object() (*pyjson.Object, error) {
	read, err := g.read()
	if err != nil {
		return nil, &failure{"JSONDecodeError", err.Error(), err}
	}
	object, is := read.(*pyjson.Object)
	if !is && pyjson.Truthy(read) {
		return nil, fmt.Errorf("Saxo's login server gave a %s in the place of tokens", pyjson.TypeName(read))
	}
	return object, nil
}

func (g *given) read() (any, error) { return pyjson.UnmarshalString(g.text()) }

// refusal is what an answer says that gives no token, the one that was sent left out.
func (g *given) refusal(token string) string {
	said := g.text()
	if read, err := g.read(); err == nil {
		if object, is := read.(*pyjson.Object); is {
			parts := []string{}
			for _, name := range [...]string{"error", "error_description"} {
				if value := object.Get(name); pyjson.Truthy(value) {
					parts = append(parts, pytext.Str(value))
				}
			}
			said = cmp.Or(strings.Join(parts, " "), pytext.Str(object))
		}
	}
	const most = 200
	said = pytext.Head(pytext.Strip(said), most)
	if token != "" {
		said = strings.ReplaceAll(said, token, "…")
	}
	if said != "" {
		said = ": " + said
	}
	return fmt.Sprintf("Saxo answered %d%s", g.status, said)
}

// text is the body as a text, in the encoding it says it is in. A page that says none is in Latin-1, as HTTP had it; for
// anything else, UTF-8 where it can be.
func (g *given) text() string {
	kind, parameters, _ := mime.ParseMediaType(g.headers.Get("Content-Type"))
	switch encoding := strings.ToLower(parameters["charset"]); {
	case encoding == "iso-8859-1", encoding == "latin-1", encoding == "latin1", encoding == "" && strings.Contains(kind, "text"),
		kind == "" && !utf8.Valid(g.body):
		runes := make([]rune, len(g.body))
		for i, c := range g.body {
			runes[i] = rune(c)
		}
		return string(runes)
	}
	return pytext.Decode(g.body)
}
