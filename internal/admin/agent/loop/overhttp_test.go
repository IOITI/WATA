//go:build conformance

package loop

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/IOITI/wata/internal/admin/agent/claude"
	"github.com/IOITI/wata/internal/reference"
)

// overHTTP is a provider whose requests go to a server on this machine as they go to Anthropic's, by its own transport.
func overHTTP(t *testing.T, answers answered) *claude.Provider {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		answer, err := answers(request)
		if err != nil {
			t.Error(err)
			return
		}
		maps.Copy(w.Header(), answer.Header)
		w.WriteHeader(answer.StatusCode)
		if _, err := io.Copy(w, answer.Body); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv(claude.StandIn, server.URL)
	return aProvider(t)
}

func TestConversationsAreTheSameOverHTTP(t *testing.T) {
	reference.Each(t, "conversations", func(q playedConversation) error { return compare(t, q, overHTTP) })
}
