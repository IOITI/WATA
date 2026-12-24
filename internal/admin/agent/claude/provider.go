package claude

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	admin "github.com/IOITI/wata/internal/admin/agent"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

const (
	// The key's name for the log lines' redaction.
	secretName = "anthropic.api.key"
	// Retries of the SDK itself (a 429, a 5xx, a connection lost), with its own waits, before the request fails.
	maxRetries = 3
	apiVersion = "2026-10-21"
	// How long the API may stay silent.
	silence = 600 * time.Second
)

// The order in which Python's SDK writes the members of a request's body.
var (
	answerOrder = []string{"max_tokens", "messages", "model", "cache_control", "output_config", "context_management",
		"fallbacks", "system", "thinking", "tools", "stream"}
	countOrder = []string{"messages", "model", "cache_control", "context_management", "output_config", "system",
		"thinking", "tools"}
)

// Key opens the Claude API key: empty when none is set. It is asked at each call, so that a key set applies at once.
type Key func(ctx context.Context) (string, error)

// Provider is the Claude API. Safe for several callers at once.
type Provider struct {
	key      Key
	register func(name, value string) // hands the key to the log lines' redaction
	base     string
	http     *http.Client
	shape    shape
}

// New is the API, at its own address. register is told the key before it is used (logging.Secrets.Register).
func New(key Key, register func(name, value string)) (*Provider, error) {
	return newAt(endpoint(), key, register)
}

func newAt(base string, key Key, register func(name, value string)) (*Provider, error) {
	models, err := readShape()
	if err != nil {
		return nil, fmt.Errorf("the SDK's models: %w", err)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = silence
	return &Provider{key: key, register: register, base: base, http: &http.Client{Transport: transport}, shape: models}, nil
}

// Through sends the requests by a transport of the caller's instead: a test's, which answers them itself.
func (p *Provider) Through(transport http.RoundTripper) { p.http = &http.Client{Transport: transport} }

// Close drops the connections kept.
func (p *Provider) Close() { p.http.CloseIdleConnections() }

func (p *Provider) client(ctx context.Context, retries int) (anthropic.Client, error) {
	key, err := p.key(ctx)
	if err != nil {
		return anthropic.Client{}, err
	}
	if key == "" {
		return anthropic.Client{}, ErrNoKey
	}
	return p.clientOf(key, retries), nil
}

func (p *Provider) clientOf(key string, retries int) anthropic.Client {
	p.register(secretName, key)
	// Nothing is read from the environment: neither a key nor an address.
	return anthropic.NewClient(option.WithoutEnvironmentDefaults(), option.WithBaseURL(p.base), option.WithAPIKey(key),
		option.WithMaxRetries(retries), option.WithHTTPClient(p.http), option.WithHeader("anthropic-version", apiVersion))
}

// body is a request's JSON as Python's SDK sends it, and the betas, which go in a header.
func body(params *pyjson.Object, order []string) ([]byte, string, error) {
	sent := &pyjson.Object{}
	for _, name := range order {
		if name == "stream" {
			sent.Set("stream", true)
		} else if params.Has(name) {
			sent.Set(name, params.Get(name))
		}
	}
	var betas []string
	listed := params.List("betas")
	for _, beta := range listed {
		betas = append(betas, pytext.Str(beta))
	}
	written, err := pyjson.Marshal(sent, pyjson.Style{Compact: true, Unicode: true, Finite: true})
	return written, strings.Join(betas, ","), err
}

// answered turns what came back of a call into the response to read, or the error to tell.
func answered(ctx context.Context, response *http.Response, err error) (*http.Response, error) {
	if ctx.Err() != nil {
		closeBody(response)
		return nil, ctx.Err()
	}
	if response != nil && response.StatusCode >= 400 {
		return nil, statusError(response)
	}
	if err != nil || response == nil {
		closeBody(response)
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return nil, &ConnectionError{err}
	}
	return response, nil
}

func closeBody(response *http.Response) {
	if response != nil && response.Body != nil {
		_ = response.Body.Close()
	}
}

func statusError(response *http.Response) error {
	var content []byte
	if response.Body != nil {
		content, _ = io.ReadAll(io.LimitReader(response.Body, 1<<20))
		closeBody(response)
	}
	text := pytext.Strip(strings.ToValidUTF8(string(content), "\ufffd"))
	said := fmt.Sprintf("Error code: %d", response.StatusCode)
	if value, err := pyjson.UnmarshalString(text); err == nil {
		said += " - " + pytext.Str(value)
	} else if text != "" {
		said = text
	}
	return &StatusError{response.StatusCode, said}
}

// read asks for something small and gives its JSON.
func (p *Provider) read(ctx context.Context, client anthropic.Client, method, path string, timeout time.Duration,
	options ...option.RequestOption) (*pyjson.Object, error) {
	var response *http.Response
	options = append(options, option.WithResponseBodyInto(&response), option.WithRequestTimeout(timeout))
	err := client.Execute(ctx, method, path, nil, nil, options...)
	response, err = answered(ctx, response, err)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, &ConnectionError{err}
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, &UnreadableError{err.Error()}
	}
	object, is := value.(*pyjson.Object)
	if !is {
		return nil, &UnreadableError{"the answer is no object"}
	}
	return object, nil
}

func modelPath(id string) string { return "v1/models/" + url.PathEscape(id) }

func within(of *pyjson.Object, name string) *pyjson.Object {
	value, _ := of.Get(name).(*pyjson.Object)
	return value
}

// CheckKey says whether a key opens a model: a read of the model's entry, which spends no token.
func (p *Provider) CheckKey(ctx context.Context, key, model string) (bool, string) {
	found, err := p.read(ctx, p.clientOf(key, 1), http.MethodGet, modelPath(model), 15*time.Second)
	if err != nil {
		said, _ := FailureOf(err)
		return false, said
	}
	name := found.Text("display_name")
	if name == "" {
		name = LabelOf(model)
	}
	return true, "Works: " + name + " answers"
}

// ModelInfo is what the Models API says of a model for this key: its window, its longest answer, the efforts it takes,
// whether it reads images and PDFs (nil when it does not say), under label, window, max_output, efforts, images, pdfs.
func (p *Provider) ModelInfo(ctx context.Context, model string) (*pyjson.Object, error) {
	client, err := p.client(ctx, 1)
	if err != nil {
		return nil, err
	}
	found, err := p.read(ctx, client, http.MethodGet, modelPath(model), 15*time.Second)
	if err != nil {
		return nil, err
	}
	capabilities := within(found, "capabilities")
	effort := within(capabilities, "effort")
	var efforts []any
	for _, level := range admin.Efforts {
		if pyjson.Truthy(within(effort, level).Get("supported")) {
			efforts = append(efforts, level)
		}
	}
	var listed any
	if efforts != nil {
		listed = efforts
	}
	return pyjson.Obj("label", found.Get("display_name"), "window", found.Get("max_input_tokens"),
		"max_output", found.Get("max_tokens"), "efforts", listed,
		"images", within(capabilities, "image_input").Get("supported"),
		"pdfs", within(capabilities, "pdf_input").Get("supported")), nil
}

// CountTokens counts the tokens of a request as it would be sent, which the API bills nothing for. The counts are under
// input_tokens and context_management.
func (p *Provider) CountTokens(ctx context.Context, params *pyjson.Object) (*pyjson.Object, error) {
	client, err := p.client(ctx, 1)
	if err != nil {
		return nil, err
	}
	sent, betas, err := body(params, countOrder)
	if err != nil {
		return nil, err
	}
	betas = strings.TrimPrefix(betas+",token-counting-2024-11-01", ",")
	found, err := p.read(ctx, client, http.MethodPost, "v1/messages/count_tokens", 30*time.Second,
		option.WithRequestBody("application/json", sent), option.WithHeader("anthropic-beta", betas))
	if err != nil {
		return nil, err
	}
	// In the order of the SDK's model, without what is null.
	counted := &pyjson.Object{}
	for _, name := range []string{"context_management", "input_tokens"} {
		if value := found.Get(name); value != nil {
			counted.Set(name, value)
		}
	}
	for name, value := range found.All() {
		if value != nil && !counted.Has(name) {
			counted.Set(name, value)
		}
	}
	return counted, nil
}
