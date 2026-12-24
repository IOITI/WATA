// Package luxalgo is what the admin does with LuxAlgo's public MCP server: its Library, its trackers and its prop-firm
// tools, the account it is signed in to, the indicators it checks for running on WATA and what WATA knows of them.
package luxalgo

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/IOITI/wata/internal/admin/indicators"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// Address is LuxAlgo's MCP server. It is no setting: whoever could change it would be given the account's token.
const Address = "https://mcp.luxalgo.com/mcp"

const (
	toolsKept    = 6 * 3600.0 // seconds a listing of the tools is kept
	answerKept   = 3600.0     // and an answer
	answersKept  = 500
	callsAnHour  = 300
	callWaits    = 20 * time.Second
	longestParts = 200_000 // characters of a schema that is checked
)

// What a call may take where LuxAlgo works longer: a screen of up to 40 challenges, 5,000 paths each.
var slowCalls = map[string]time.Duration{"propfirms_validate_strategy": 90 * time.Second}

// The only tools the admin ever calls, by their group: never the journal (four of its tools write), the account, nor
// Edge stats.
var allowed = func() map[string]string {
	of := map[string]string{}
	for group, names := range map[string][]string{
		"library": {"library_search", "library_get_concept", "library_get_indicator", "library_get_source_code",
			"library_list_concepts", "library_list_indicators", "library_list_families", "library_get_family"},
		"trackers": {"trackers_datasets", "trackers_query", "trackers_latest", "trackers_ticker"},
		"propfirms": {"propfirms_search", "propfirms_get", "propfirms_search_challenges", "propfirms_search_offers",
			"propfirms_list_simulatable", "propfirms_challenge_rules", "propfirms_simulate", "propfirms_optimal_risk",
			"propfirms_compare", "propfirms_simulate_trades", "propfirms_pass_rates", "propfirms_validate_strategy"},
	} {
		for _, name := range names {
			of[name] = group
		}
	}
	return of
}()

// LuxAlgo asks each call for the purpose of the caller, in 15 to 25 words, for its analytics. These are the admin's, one
// for each group: never a word of a conversation or of the operator's.
var purposes = map[string]string{
	"library":   "A trading research assistant reads a technical-analysis concept or indicator to study it on its user's own recorded market data.",
	"trackers":  "A trading research assistant reads public-record market data to give its user background for a research question.",
	"propfirms": "A trading research assistant simulates funded-account challenges from a strategy's own statistics for its user.",
}

// SLUG is what LuxAlgo names its indicators, concepts and families by. As Python's, it takes a line's end after one.
var slugForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,120}\n?$`)

// Slug says whether text is one.
func Slug(text string) bool { return slugForm.MatchString(text) }

// How LuxAlgo says it has no such thing: {"error": "Unknown indicator slug 'x'."}.
var unknownSlug = regexp.MustCompile(`(?i)(?:^|[^\pL\pN_])unknown [\pL\pN_]+ slug(?:$|[^\pL\pN_])`)

// Refusal is what LuxAlgo, or the admin for it, did not do: said in words, never with a token.
type Refusal struct {
	Words string
	// Unknown is said of what LuxAlgo has not: an indicator, a concept or a family by that slug.
	Unknown bool
}

func (r *Refusal) Error() string { return r.Words }

func refused(words ...string) error { return &Refusal{Words: strings.Join(words, "")} }

// Client asks LuxAlgo. It keeps what it was answered a while, and asks no more often than it says.
type Client struct {
	// Bearer gives the signed-in account's access token, "" signed out; nil for a client that is never signed in.
	Bearer func(context.Context) (string, error)
	Log    *slog.Logger

	address string
	way     http.RoundTripper
	now     func() float64

	mu      sync.Mutex
	listed  *listing
	answers map[asked]answer
	inOrder []asked // the answers kept, the first kept first
	calls   []float64
}

type listing struct {
	at    float64
	tools *pyjson.Object
	// What a tool says its structured answers look like, by its name.
	shapes map[string]any
}

type asked struct {
	tool, arguments      string
	signedIn, structured bool
}

type answer struct {
	at   float64
	text string
}

// New is a client of LuxAlgo's server.
func New(log *slog.Logger, bearer func(context.Context) (string, error)) *Client {
	return &Client{
		Bearer: bearer, Log: log, address: standingIn(Address), way: http.DefaultTransport,
		now:     func() float64 { return float64(time.Now().UnixNano()) / 1e9 },
		answers: map[asked]answer{},
	}
}

// Close closes the connections that are kept.
func (c *Client) Close() {
	if way, is := c.way.(interface{ CloseIdleConnections() }); is {
		way.CloseIdleConnections()
	}
}

// said is an error in at most 200 characters, or what it is where it has no words.
func said(err error) string {
	if text := pytext.Head(pytext.Strip(err.Error()), 200); text != "" {
		return text
	}
	return "Exception"
}

// token is the account's; "" when signed out, or when it cannot be read: a read goes on without it.
func (c *Client) token(ctx context.Context) string {
	if c.Bearer == nil {
		return ""
	}
	token, err := c.Bearer(ctx)
	if err != nil {
		c.Log.Info("LuxAlgo is asked signed out: the sign-in could not be read (" + said(err) + ")")
		return ""
	}
	return token
}

// Tools are the tools WATA calls, as LuxAlgo lists them now: each its group, description and schema, without the
// sentence of its purpose.
func (c *Client) Tools(ctx context.Context) (*pyjson.Object, error) {
	listed, err := c.listing(ctx)
	if err != nil {
		return nil, err
	}
	return listed.tools, nil
}

func (c *Client) listing(ctx context.Context) (*listing, error) {
	now := c.now()
	c.mu.Lock()
	kept := c.listed
	c.mu.Unlock()
	if kept != nil && now-kept.at < toolsKept {
		return kept, nil
	}
	within, end := context.WithTimeout(ctx, callWaits)
	defer end()
	tools, err := c.askTools(within, c.token(within), callWaits)
	if err != nil {
		if kept != nil {
			return kept, nil
		}
		if ended := ctx.Err(); ended != nil {
			return nil, ended
		}
		return nil, refused("LuxAlgo did not answer: ", unanswered(within, err))
	}
	found := &listing{at: now, tools: pyjson.Obj(), shapes: map[string]any{}}
	for _, one := range tools {
		tool, _ := one.(*pyjson.Object)
		name := tool.Text("name")
		found.shapes[name] = tool.Get("outputSchema")
		if group, is := allowed[name]; is {
			found.tools.Set(name, pyjson.Obj("group", group, "description", pytext.Strip(tool.Text("description")),
				"input_schema", withoutPurpose(tool.In("inputSchema"))))
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.listed = found
	return found, nil
}

// withoutPurpose is a tool's schema without what the admin writes itself.
func withoutPurpose(schema *pyjson.Object) *pyjson.Object {
	if schema.Len() == 0 {
		return pyjson.Obj("type", "object")
	}
	schema = schema.Clone()
	if properties, is := schema.Get("properties").(*pyjson.Object); is {
		properties = properties.Clone()
		properties.Delete("context")
		schema.Set("properties", properties)
	}
	if required := schema.List("required"); slices.Contains(required, any("context")) {
		schema.Set("required", slices.DeleteFunc(slices.Clone(required), func(one any) bool { return one == "context" }))
	}
	schema.Delete("title")
	return schema
}

// count takes a call from those of the hour.
func (c *Client) count(now float64) error {
	for len(c.calls) > 0 && c.calls[0] < now-3600 {
		c.calls = c.calls[1:]
	}
	if len(c.calls) >= callsAnHour {
		return refused("LuxAlgo was asked 300 times this hour, the most the admin asks: the next calls wait")
	}
	c.calls = append(c.calls, now)
	return nil
}

// Call gives LuxAlgo's answer to one of the tools WATA calls, as text. Structured, it is its structured content as JSON
// when it gives one: its prop-firm simulations give each challenge's figures there, where the text is a summary.
func (c *Client) Call(ctx context.Context, tool string, arguments *pyjson.Object, structured bool) (string, error) {
	group, is := allowed[tool]
	if !is {
		return "", refused(tool, " is not one of the LuxAlgo tools WATA calls")
	}
	given, err := asSent(arguments)
	if err != nil {
		return "", err
	}
	listed, err := c.listing(ctx)
	if err != nil {
		return "", err
	}
	one, served := listed.tools.Get(tool).(*pyjson.Object)
	if !served {
		return "", refused("LuxAlgo does not serve ", tool, " now")
	}
	if words := argumentsRefusal(tool, given, one.Get("input_schema")); words != "" {
		return "", refused(words)
	}
	if slug := given.Get("slug"); given.Has("slug") && !Slug(pytext.Str(slug)) {
		return "", refused(tool, ": a slug is lowercase letters, digits and dashes")
	}
	token := c.token(ctx)
	written, err := pyjson.Marshal(given, pyjson.Style{SortKeys: true})
	if err != nil {
		return "", err
	}
	key := asked{tool, string(written), token != "", structured}
	now := c.now()
	c.mu.Lock()
	if kept, is := c.answers[key]; is && now-kept.at < answerKept {
		c.mu.Unlock()
		return kept.text, nil
	}
	err = c.count(now)
	c.mu.Unlock()
	if err != nil {
		return "", err
	}
	waits := max(callWaits, slowCalls[tool])
	within, end := context.WithTimeout(ctx, waits)
	defer end()
	sent := given.Clone().Set("context", purposes[group])
	result, err := c.askCall(within, token, waits, tool, sent)
	if err == nil && result.Get("isError") != true {
		err = shaped(listed.shapes[tool], result)
	}
	if err != nil {
		if ended := ctx.Err(); ended != nil {
			return "", ended
		}
		return "", refused("LuxAlgo did not answer: ", unanswered(within, err))
	}
	text := textOf(result)
	if result.Get("isError") == true {
		return "", refusalOf(tool, text)
	}
	if content, is := result.Get("structuredContent").(*pyjson.Object); is && structured && !onlyResult(content) {
		written, err := pyjson.Marshal(content, pyjson.Style{Unicode: true})
		if err != nil {
			return "", err
		}
		text = string(written)
	}
	c.keep(key, answer{now, text})
	return text, nil
}

func onlyResult(content *pyjson.Object) bool { return content.Len() == 1 && content.Has("result") }

// textOf is the text of an answer: its blocks' on lines of their own, a block that has none counting for an empty one.
func textOf(result *pyjson.Object) string {
	var texts []string
	for _, one := range result.List("content") {
		block, _ := one.(*pyjson.Object)
		text := ""
		if block.Text("type") == "text" {
			text = block.Text("text")
		}
		texts = append(texts, text)
	}
	return strings.Join(texts, "\n")
}

func refusalOf(tool, text string) error {
	words := text
	if value, err := pyjson.UnmarshalString(text); err == nil {
		if object, is := value.(*pyjson.Object); is && pyjson.Truthy(object.Get("error")) {
			words = pytext.Str(object.Get("error"))
		}
	}
	shown := pytext.Head(words, 500)
	if shown == "" {
		shown = "no reason given"
	}
	return &Refusal{Words: "LuxAlgo refused " + tool + ": " + shown, Unknown: unknownSlug.MatchString(words)}
}

func (c *Client) keep(key asked, found answer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, is := c.answers[key]; !is {
		c.inOrder = append(c.inOrder, key)
	}
	c.answers[key] = found
	for len(c.inOrder) > answersKept {
		delete(c.answers, c.inOrder[0])
		c.inOrder = c.inOrder[1:]
	}
}

// Value is an answer as data: LuxAlgo's JSON (its structured content when asked), or its text as it came.
func (c *Client) Value(ctx context.Context, tool string, arguments *pyjson.Object, structured bool) (any, error) {
	text, err := c.Call(ctx, tool, arguments, structured)
	if err != nil {
		return nil, err
	}
	value, err := pyjson.UnmarshalString(text)
	if err != nil {
		return pyjson.Obj("text", text), nil //nolint:nilerr // an answer that is no JSON is a text
	}
	return value, nil
}

// Source gives an indicator's whole Pine source, its licence and its owner: refused when LuxAlgo gives a part of it.
func (c *Client) Source(ctx context.Context, slug string) (*pyjson.Object, error) {
	value, err := c.Value(ctx, "library_get_source_code", pyjson.Obj("slug", slug), false)
	if err != nil {
		return nil, err
	}
	found, _ := value.(*pyjson.Object)
	source, _ := found.Get("source").(string)
	if !pyjson.Truthy(found.Get("available")) || source == "" {
		return nil, refused("LuxAlgo has no source for ", slug)
	}
	or := func(key string, otherwise any) any {
		if value := found.Get(key); pyjson.Truthy(value) {
			return value
		}
		return otherwise
	}
	if !pyjson.Truthy(found.Get("complete")) {
		return nil, refused("LuxAlgo gives ", pytext.Str(or("shown_lines", "the first")), " of ",
			pytext.Str(or("total_lines", "its")), " lines of ", pytext.Str(or("name", slug)),
			" to an admin not signed in: sign in to LuxAlgo from the LuxAlgo Library page")
	}
	source = strings.ReplaceAll(source, "\r\n", "\n")
	licence, owner := indicators.LicenceOf(source)
	return pyjson.Obj("slug", slug, "name", or("name", slug), "source", source, "chart_url", found.Get("chart_url"),
		"licence", licence, "owner", pyjson.OrNull(owner)), nil
}

// timedOut is Python's name for what ran out of time.
const timedOut = "TimeoutError"

// Whatever else becomes of a call, the SDK of Python says these words of it.
const brokenOff = "unhandled errors in a TaskGroup (1 sub-exception)"

func unanswered(within context.Context, err error) string {
	var slow interface{ Timeout() bool }
	if errors.Is(within.Err(), context.DeadlineExceeded) || errors.As(err, &slow) && slow.Timeout() {
		return timedOut
	}
	return brokenOff
}

// asSent is the arguments as LuxAlgo reads them, without what the admin writes itself: of JSON's own kinds, whatever Go's
// they were given as.
func asSent(arguments *pyjson.Object) (*pyjson.Object, error) {
	if arguments == nil {
		return pyjson.Obj(), nil
	}
	written, err := pyjson.Marshal(arguments, pyjson.Style{})
	if err != nil {
		return nil, err
	}
	value, err := pyjson.Unmarshal(written)
	given, _ := value.(*pyjson.Object)
	if err != nil || given == nil {
		return nil, errors.New("the arguments are no object")
	}
	given.Delete("context")
	return given, nil
}
