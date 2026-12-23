package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// requestTimeout is how long the server may stay silent: before it answers, and between two pieces of its answer.
const requestTimeout = 15 * time.Second

// HTTP asks the server over the network. An answer is read as it comes, and given up past what an hour's file can be:
// never a whole answer of any size. Over HTTPS only.
func HTTP(client *http.Client) Fetch { return fetchOver(client, mostHourBytes, requestTimeout) }

// Client is the one the command asks with. It follows redirects, as far as Python's does.
func Client() *http.Client {
	return &http.Client{CheckRedirect: func(_ *http.Request, via []*http.Request) error {
		if len(via) > 20 {
			return errors.New("Exceeded maximum allowed redirects.") //nolint:staticcheck // httpx's words
		}
		return nil
	}}
}

func fetchOver(client *http.Client, most int, silence time.Duration) Fetch {
	return func(ctx context.Context, url string) ([]byte, bool, error) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		quiet := time.AfterFunc(silence, cancel)
		defer quiet.Stop()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
		if err != nil {
			return nil, false, err
		}
		request.Header.Set("User-Agent", "Mozilla/5.0")
		response, err := client.Do(request)
		if err != nil {
			return nil, false, err
		}
		defer func() { _ = response.Body.Close() }()
		if response.StatusCode == http.StatusNotFound {
			return nil, false, nil
		}
		if response.StatusCode < 200 || response.StatusCode > 299 {
			return nil, false, fmt.Errorf("the server answered %s", response.Status)
		}
		if response.Request.URL.Scheme != scheme() {
			return nil, false, fmt.Errorf("sent elsewhere than over HTTPS: %s", response.Request.URL.Hostname())
		}
		var body []byte
		piece := make([]byte, 32<<10)
		for {
			quiet.Reset(silence)
			n, err := response.Body.Read(piece)
			body = append(body, piece[:n]...)
			if len(body) > most {
				return nil, false, fmt.Errorf("an answer of more than %d MB", most>>20)
			}
			if errors.Is(err, io.EOF) {
				// A server given up on may end its answer as it sees the connection go: what came is not whole.
				if ctx.Err() != nil {
					return nil, false, ctx.Err()
				}
				return body, true, nil
			}
			if err != nil {
				return nil, false, err
			}
		}
	}
}
