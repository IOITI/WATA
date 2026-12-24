package front

import (
	"bytes"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// passing hands every request to the Python console at address as it came, and every answer back as it is.
//
// The one thing changed is who it says it is: the Python believes a proxy's X-Forwarded-For alone, and uvicorn takes the
// front for the caller's proxy, on this machine. So the front says, in that header and nothing else, the address that the
// Python would have found itself: a caller cannot pass for another. uvicorn would also believe the front's
// X-Forwarded-Proto, which it never believed of Traefik: it is left out.
func passing(address string, caller func(*http.Request) string, log *slog.Logger) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			in, out := r.In, r.Out
			to := &url.URL{Scheme: "http", Host: address, Path: in.URL.Path, RawPath: in.URL.RawPath, RawQuery: in.URL.RawQuery, ForceQuery: in.URL.ForceQuery}
			// The path's bytes as they were sent, where Go would write some of them another way.
			if sent, _, _ := strings.Cut(in.RequestURI, "?"); strings.HasPrefix(sent, "/") && !strings.HasPrefix(sent, "//") {
				to.Opaque = sent
			}
			out.URL, out.Host = to, in.Host
			for _, kept := range []string{"Forwarded", "X-Forwarded-Host"} {
				if said, is := in.Header[kept]; is {
					out.Header[kept] = said
				}
			}
			out.Header.Set("X-Forwarded-For", caller(in))
		},
		Transport: &http.Transport{
			// A connection for each request: one that is kept may be closed by the Python as a request goes on it.
			DisableKeepAlives:  true,
			DisableCompression: true,
		},
		FlushInterval: -1, // every part of an answer goes on as it comes: a stream's
		ErrorLog:      slog.NewLogLogger(log.Handler(), slog.LevelDebug),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			log.Warn("The Python console could not be asked: " + err.Error())
			w.WriteHeader(http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The body of a request goes on being read while its answer is written.
		_ = http.NewResponseController(w).EnableFullDuplex()
		proxy.ServeHTTP(w, r)
	})
}

// answer is what the Python answered, kept as it goes by.
type answer struct {
	http.ResponseWriter

	started time.Time
	took    time.Duration
	status  int
	keep    bool // the body is kept
	body    bytes.Buffer
}

// Unwrap lets the proxy flush, and read the request while it writes.
func (a *answer) Unwrap() http.ResponseWriter { return a.ResponseWriter }

func (a *answer) WriteHeader(status int) {
	if status >= http.StatusOK && a.status == 0 {
		a.status = status
		header := a.Header()
		// Go would add the kind of a body that says none.
		if _, said := header["Content-Type"]; !said {
			header["Content-Type"] = nil
		}
		a.keep = a.keep && status == http.StatusOK && strings.HasPrefix(header.Get("Content-Type"), "application/json")
	}
	a.ResponseWriter.WriteHeader(status)
}

func (a *answer) Write(content []byte) (int, error) {
	if a.status == 0 {
		a.WriteHeader(http.StatusOK)
	}
	if a.keep {
		if a.body.Len()+len(content) > largest {
			a.keep, a.body = false, bytes.Buffer{}
		} else {
			a.body.Write(content)
		}
	}
	n, err := a.ResponseWriter.Write(content)
	if err != nil {
		a.keep = false // not all of it was read
	}
	return n, err
}

// remoteOf is the address a request comes from, when nothing says which proxies are believed.
func remoteOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
