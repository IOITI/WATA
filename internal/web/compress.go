package web

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
)

const (
	compressFrom = 4096 // bytes: a smaller answer gains nothing
	compressHard = 5    // of 9
)

// Compressed gives the answers of a handler compressed, those that are big enough, to whoever takes gzip. A stream is
// never held back: streamed says which requests are answered by one.
func Compressed(handler http.Handler, streamed func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if streamed(r) {
			handler.ServeHTTP(w, r)
			return
		}
		c := &compressor{ResponseWriter: w, taken: strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")}
		handler.ServeHTTP(c, r)
		c.end()
	})
}

// compressor holds the start of an answer until it knows how big it is.
type compressor struct {
	http.ResponseWriter

	taken  bool // the browser takes gzip
	status int
	held   bytes.Buffer
	sent   bool         // the headers are, and what was held
	zipped *gzip.Writer // of an answer that is compressed as it comes
}

func (c *compressor) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *compressor) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
}

func (c *compressor) Write(data []byte) (int, error) {
	header := c.Header()
	switch {
	case c.zipped != nil:
		return c.zipped.Write(data)
	case c.sent:
		return c.ResponseWriter.Write(data)
	case header.Get("Content-Encoding") != "" || strings.HasPrefix(header.Get("Content-Type"), "text/event-stream"):
		if err := c.send(); err != nil {
			return 0, err
		}
		return c.ResponseWriter.Write(data)
	}
	c.held.Write(data)
	if c.held.Len() < compressFrom {
		return len(data), nil
	}
	header.Add("Vary", "Accept-Encoding")
	if !c.taken {
		return len(data), c.send()
	}
	header.Set("Content-Encoding", "gzip")
	if header.Get("Content-Length") != strconv.Itoa(c.held.Len()) {
		header.Del("Content-Length")
		c.start()
		c.zipped, _ = gzip.NewWriterLevel(c.ResponseWriter, compressHard)
		_, err := c.held.WriteTo(c.zipped)
		return len(data), err
	}
	// All of it is there: its size is known, compressed too.
	var whole bytes.Buffer
	zipped, _ := gzip.NewWriterLevel(&whole, compressHard)
	_, _ = c.held.WriteTo(zipped)
	_ = zipped.Close()
	header.Set("Content-Length", strconv.Itoa(whole.Len()))
	c.held = whole
	return len(data), c.send()
}

// FlushError sends what is held: an answer that asks for it is one that goes on.
func (c *compressor) FlushError() error {
	if !c.sent {
		if err := c.send(); err != nil {
			return err
		}
	}
	return http.NewResponseController(c.ResponseWriter).Flush()
}

func (c *compressor) start() {
	c.sent = true
	if c.status != 0 {
		c.ResponseWriter.WriteHeader(c.status)
	}
}

func (c *compressor) send() error {
	c.start()
	_, err := c.held.WriteTo(c.ResponseWriter)
	return err
}

func (c *compressor) end() {
	if c.zipped != nil {
		_ = c.zipped.Close()
	} else if !c.sent {
		_ = c.send()
	}
}
