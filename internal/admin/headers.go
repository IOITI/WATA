package admin

import (
	"net/http"
	"regexp"
	"strings"
)

// luxAlgoImages is where LuxAlgo keeps the pictures of its indicators, which the browser loads: the one thing of another
// origin that the console shows (the operator's choice, 2026-10-31).
const luxAlgoImages = "https://luxalgo-production.s3.amazonaws.com"

// What a page may load and do. The library that moves its elements sets styles on them.
var pagePolicy = strings.Join([]string{
	"default-src 'self'",
	"script-src 'self'",
	"style-src 'self' 'unsafe-inline'",
	"img-src 'self' data: " + luxAlgoImages,
	"font-src 'self'",
	"connect-src 'self'",
	"frame-ancestors 'none'",
	"base-uri 'self'",
	"form-action 'self'",
}, "; ")

// workerPolicy is that of the two workers that run Pine scripts, which PineTS makes JavaScript of: they alone may, and
// they can open no connection, so that a script can neither ask the API with the session's cookie nor send anything out.
// A worker loaded from its own address keeps to the policy of its own answer.
const workerPolicy = "default-src 'none'; script-src 'self' 'unsafe-eval'"

var (
	worker = regexp.MustCompile(`^/assets/(?:vela-)?pine-worker-[A-Za-z0-9_-]+\.js$`)
	// keptPicture is a script's or one of the documentation's, asked by its version: the one answer of the API that a browser
	// may keep.
	keptPicture = regexp.MustCompile(`^/api/(?:ta/scripts/[0-9a-f]{12}/picture|docs/pictures/[a-z0-9.-]+)$`)
)

// guarded gives every answer the headers that keep the console's pages to themselves. Nothing of the API is kept by a
// browser.
func guarded(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(&headed{ResponseWriter: w, path: r.URL.Path}, r)
	})
}

// headed is an answer whose headers are completed as they are sent.
type headed struct {
	http.ResponseWriter
	path string
	sent bool
}

func (h *headed) WriteHeader(status int) {
	if !h.sent {
		h.sent = true
		h.complete()
	}
	h.ResponseWriter.WriteHeader(status)
}

func (h *headed) Write(content []byte) (int, error) {
	if !h.sent {
		h.WriteHeader(http.StatusOK)
	}
	return h.ResponseWriter.Write(content)
}

// Unwrap lets a stream be sent as it goes.
func (h *headed) Unwrap() http.ResponseWriter { return h.ResponseWriter }

func (h *headed) complete() {
	header := h.Header()
	header.Set("Content-Security-Policy", pagePolicy)
	if worker.MatchString(h.path) {
		header.Set("Content-Security-Policy", workerPolicy)
	}
	header.Set("X-Frame-Options", "DENY")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	kept := keptPicture.MatchString(h.path) && strings.Contains(header.Get("Cache-Control"), "immutable")
	if (strings.HasPrefix(h.path, "/api/") || h.path == "/mcp" || h.path == "/mcp/") && !kept {
		header.Set("Cache-Control", "no-store")
	}
}
