package luxalgo

import (
	"net/http"
	"time"

	"github.com/IOITI/wata/internal/ask"
)

// over has a sign-in ask over a test's own transport.
func (s *SignIn) over(way http.RoundTripper) { s.http = ask.New(httpWaits, time.Minute, ask.Over(way)) }
