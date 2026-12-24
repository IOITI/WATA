// Package protocol speaks the Model Context Protocol as the Python's server did (the SDK mcp 2.3.0, stateless streamable
// HTTP answering in JSON): the two shapes of a request, the handshake's (2024-11-05 to 2025-11-25) and the one that
// carries itself (2026-07-28), the same answers byte for byte and the same refusals with their statuses.
//
// It knows nothing of the tools: it is given their list and a way to call one.
package protocol

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/IOITI/wata/internal/pyjson"
)

const (
	// The revisions that begin with initialize, and the one whose every request carries itself.
	latestHandshake = "2025-11-25"
	modern          = "2026-07-28"
	unsaid          = "2025-03-26" // of a request whose header names none

	largest = 4 * 1024 * 1024 // of a request's body

	parseError         = -32700
	invalidRequest     = -32600
	methodNotFound     = -32601
	invalidParams      = -32602
	internalError      = -32603
	headerMismatch     = -32020
	unsupportedVersion = -32022

	versionKey      = "io.modelcontextprotocol/protocolVersion"
	capabilitiesKey = "io.modelcontextprotocol/clientCapabilities"
	serverInfoKey   = "io.modelcontextprotocol/serverInfo"
)

var handshakes = []string{"2024-11-05", "2025-03-26", "2025-06-18", latestHandshake}

// Block is one thing of a tool's answer: a text, or a picture.
type Block struct {
	Text string
	PNG  []byte // a picture, when set; Text is then empty
}

// Answer is what a call of a tool gives: its blocks, and whether they say why it failed.
type Answer struct {
	Content []Block
	IsError bool
}

// Refusal is the answer of a tool that did not do what was asked, in words.
func Refusal(said string) Answer { return Answer{Content: []Block{{Text: said}}, IsError: true} }

// Prompt is one of the server's prompts, which takes no argument.
type Prompt struct{ Name, Title, Description, Text string }

// Offer is what a server offers.
type Offer struct {
	Name, Title, Version string
	Instructions         string
	// The list of its tools, each as the server holds it.
	Tools   []any
	Prompts []Prompt
	// Call runs a tool: a name it has not is answered too.
	Call func(ctx context.Context, name string, arguments *pyjson.Object) Answer
}

// Handler serves the offer to POST requests. Who may ask, and with what method, is the business of whoever stands before it.
func Handler(offer Offer) http.Handler { return &server{offer} }

type server struct{ offer Offer }

// failure is an error of JSON-RPC.
type failure struct {
	code    int
	message string
	data    any // left out when nil
}

func (f *failure) object() *pyjson.Object {
	o := pyjson.Obj("code", f.code, "message", f.message)
	if f.data != nil {
		o.Set("data", f.data)
	}
	return o
}

func unknownMethod(method string) *failure {
	return &failure{methodNotFound, "Method not found", method}
}

func wrongParams() *failure { return &failure{invalidParams, "Invalid request parameters", ""} }

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if length, err := strconv.ParseInt(r.Header.Get("Content-Length"), 10, 64); err == nil && length > largest || r.ContentLength > largest {
		tooLarge(w)
		return
	}
	version, said := first(r.Header, "Mcp-Protocol-Version")
	body, err := io.ReadAll(io.LimitReader(r.Body, largest+1))
	switch {
	case err != nil:
		return // the client left: there is nobody to answer
	case len(body) > largest:
		tooLarge(w)
		return
	}
	// The SDK looks at the content's type before anything else, whatever the revision.
	if kind, sent := first(r.Header, "Content-Type"); !sent || !strings.HasPrefix(strings.ToLower(kind), "application/json") {
		w.Header().Set("Content-Length", "27")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "Invalid Content-Type header")
		return
	}
	if said && !slices.Contains(handshakes, version) {
		s.alone(w, r, body)
		return
	}
	if !said {
		version = unsaid
	}
	s.handshaken(w, r, body, version)
}

func tooLarge(w http.ResponseWriter) {
	w.WriteHeader(http.StatusRequestEntityTooLarge)
	_, _ = io.WriteString(w, "Request body too large")
}

func first(header http.Header, name string) (string, bool) {
	values := header.Values(name)
	if len(values) == 0 {
		return "", false
	}
	return values[0], true
}

// accepts says whether the client takes JSON, and a stream of events.
func accepts(r *http.Request) (asJSON, asEvents bool) {
	accept, _ := first(r.Header, "Accept")
	for _, one := range strings.Split(accept, ",") {
		kind, _, _ := strings.Cut(strings.TrimSpace(one), ";")
		switch strings.ToLower(strings.TrimSpace(kind)) {
		case "*/*":
			return true, true
		case "application/json", "application/*":
			asJSON = true
		case "text/event-stream", "text/*":
			asEvents = true
		}
	}
	return asJSON, asEvents
}

// write sends a message: in the handshake's revisions é stays é, in the other it is escaped.
func write(w http.ResponseWriter, status int, message *pyjson.Object, escaped bool) {
	body, err := pyjson.Marshal(message, pyjson.Style{Compact: true, Unicode: !escaped})
	if err != nil {
		status = http.StatusInternalServerError
		body = []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"Error handling POST request"}}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func errorMessage(id any, f *failure) *pyjson.Object {
	return pyjson.Obj("jsonrpc", "2.0", "id", id, "error", f.object())
}

func resultMessage(id any, result *pyjson.Object) *pyjson.Object {
	return pyjson.Obj("jsonrpc", "2.0", "id", id, "result", result)
}

// handshaken answers a request of the revisions that begin with initialize.
func (s *server) handshaken(w http.ResponseWriter, r *http.Request, body []byte, version string) {
	refuse := func(status, code int, message string) {
		write(w, status, errorMessage(nil, &failure{code: code, message: message}), false)
	}
	if asJSON, _ := accepts(r); !asJSON {
		refuse(http.StatusNotAcceptable, invalidRequest, "Not Acceptable: Client must accept application/json")
		return
	}
	kind, _ := first(r.Header, "Content-Type")
	media, _, _ := strings.Cut(kind, ";")
	if !slices.ContainsFunc(strings.Split(media, ","), func(part string) bool { return strings.TrimSpace(part) == "application/json" }) {
		refuse(http.StatusUnsupportedMediaType, invalidRequest, "Unsupported Media Type: Content-Type must be application/json")
		return
	}
	value, parsed := read(body)
	if parsed != "" {
		refuse(http.StatusBadRequest, parseError, "Parse error: "+parsed)
		return
	}
	message, wrong := envelope(value)
	if wrong != "" {
		refuse(http.StatusBadRequest, invalidParams, "Validation error: "+wrong)
		return
	}
	if message.id == nil {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result, failed := s.answer(r.Context(), message, version)
	if failed != nil {
		write(w, http.StatusOK, errorMessage(message.id, failed), false)
		return
	}
	write(w, http.StatusOK, resultMessage(message.id, result), false)
}

// alone answers a request that carries itself (2026-07-28).
func (s *server) alone(w http.ResponseWriter, r *http.Request, body []byte) {
	asJSON, asEvents := accepts(r)
	if !asJSON {
		w.WriteHeader(http.StatusNotAcceptable)
		return
	}
	refuse := func(id any, f *failure) {
		status := http.StatusOK
		switch f.code {
		case parseError, invalidRequest, invalidParams, headerMismatch, unsupportedVersion:
			status = http.StatusBadRequest
		case methodNotFound:
			status = http.StatusNotFound
		}
		refusal := errorMessage(id, f)
		if id == nil { // written last, after what names no one
			refusal.Delete("id")
			refusal.Set("id", nil)
		}
		write(w, status, refusal, true)
	}
	value, err := pyjson.Unmarshal(body)
	if err != nil || !utf8.Valid(body) {
		refuse(nil, &failure{code: parseError, message: "Parse error"})
		return
	}
	notMessage := &failure{code: invalidRequest, message: "Body must be a single JSON-RPC request or notification object"}
	object, is := value.(*pyjson.Object)
	if is && !object.Has("id") {
		if !shaped(object) {
			refuse(nil, notMessage)
			return
		}
		requested, _ := first(r.Header, "Mcp-Protocol-Version")
		if requested != modern {
			refuse(nil, unsupported(requested))
			return
		}
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if !is || !shaped(object) || !isID(object.Get("id")) {
		refuse(nil, notMessage)
		return
	}
	message := parts(object)
	if message.method == "subscriptions/listen" && !asEvents {
		w.WriteHeader(http.StatusNotAcceptable)
		return
	}
	for _, name := range []string{"mcp-protocol-version", "mcp-method", "mcp-name"} {
		if len(r.Header.Values(name)) > 1 {
			refuse(message.id, &failure{code: headerMismatch, message: name + " header appears more than once"})
			return
		}
	}
	if wrong := classify(r, message); wrong != nil {
		refuse(message.id, wrong)
		return
	}
	result, failed := s.answer(r.Context(), message, modern)
	if failed != nil {
		refuse(message.id, failed)
		return
	}
	write(w, http.StatusOK, resultMessage(message.id, result), true)
}

func unsupported(requested string) *failure {
	return &failure{unsupportedVersion, "Unsupported protocol version", pyjson.Obj("supported", []string{modern}, "requested", requested)}
}

// classify is what a request that carries itself must say of itself, and in its headers.
func classify(r *http.Request, message message) *failure {
	meta, is := message.paramsOrNone().Get("_meta").(*pyjson.Object)
	if !is {
		return &failure{code: invalidParams, message: "params._meta must be an object carrying the required '" + versionKey + "' and '" + capabilitiesKey + "' envelope keys"}
	}
	var missing []string
	for _, key := range []string{versionKey, capabilitiesKey} {
		if !meta.Has(key) {
			missing = append(missing, key)
		}
	}
	if missing != nil {
		return &failure{code: invalidParams, message: "params._meta is missing the required envelope key(s): " + strings.Join(missing, ", ")}
	}
	version := meta.Get(versionKey)
	mismatch := func(said string) *failure { return &failure{code: headerMismatch, message: said} }
	if header, sent := first(r.Header, "Mcp-Protocol-Version"); !sent || any(header) != version {
		return mismatch("mcp-protocol-version header does not match the request envelope's protocol version")
	}
	if header, sent := first(r.Header, "Mcp-Method"); !sent || header != message.method {
		return mismatch("mcp-method header does not match the request body's method")
	}
	key := map[string]string{"tools/call": "name", "prompts/get": "name", "resources/read": "uri"}[message.method]
	if key != "" {
		if named := message.paramsOrNone().Get(key); named != nil {
			header, sent := first(r.Header, "Mcp-Name")
			decoded, ok := headerValue(header)
			if !sent || !ok || any(decoded) != named {
				return mismatch("mcp-name header does not match the request body's '" + key + "' parameter")
			}
		}
	}
	said, is := version.(string)
	if !is {
		return &failure{code: invalidParams, message: "the protocol-version envelope value must be a string"}
	}
	if said != modern {
		return unsupported(said)
	}
	return nil
}

// headerValue reads a header's value, which may be wrapped to carry any text: =?base64?…?=
func headerValue(header string) (string, bool) {
	payload, wrapped := strings.CutPrefix(header, "=?base64?")
	if wrapped {
		payload, wrapped = strings.CutSuffix(payload, "?=")
	}
	if !wrapped {
		return header, true
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(payload)
	if err != nil || !utf8.Valid(decoded) {
		return "", false
	}
	return string(decoded), true
}

// answer carries out a request: its result, or why there is none.
func (s *server) answer(ctx context.Context, message message, version string) (*pyjson.Object, *failure) {
	method, alone := message.method, version == modern
	if failed := surface(message, version); failed != nil {
		return nil, failed
	}
	params := message.paramsOrNone()
	var result *pyjson.Object
	switch method {
	case "initialize":
		negotiated := params.Text("protocolVersion")
		if !slices.Contains(handshakes, negotiated) {
			negotiated = latestHandshake
		}
		return pyjson.Obj("capabilities", capabilities(), "instructions", s.offer.Instructions,
			"protocolVersion", negotiated, "serverInfo", s.about()), nil
	case "server/discover":
		return s.complete(pyjson.Obj("cacheScope", "private", "capabilities", capabilities(), "instructions", s.offer.Instructions,
			"resultType", "complete", "supportedVersions", []string{modern}, "ttlMs", 0)), nil
	case "ping":
		return pyjson.Obj(), nil
	case "tools/list":
		tools := s.offer.Tools
		if !alone {
			tools = sorted(tools)
		}
		result = pyjson.Obj("tools", tools)
	case "prompts/list":
		listed := []any{}
		for _, one := range s.offer.Prompts {
			listed = append(listed, pyjson.Obj("arguments", []any{}, "description", one.Description, "name", one.Name, "title", one.Title))
		}
		result = pyjson.Obj("prompts", listed)
	case "resources/list":
		result = pyjson.Obj("resources", []any{})
	case "resources/templates/list":
		result = pyjson.Obj("resourceTemplates", []any{})
	case "prompts/get":
		return s.prompt(params, alone)
	case "tools/call":
		arguments, _ := params.Get("arguments").(*pyjson.Object)
		if arguments == nil {
			arguments = pyjson.Obj()
		}
		answered := s.offer.Call(ctx, params.Text("name"), arguments)
		result = pyjson.Obj("content", blocks(answered.Content), "isError", answered.IsError)
		if alone {
			result.Set("resultType", "complete")
			return s.complete(result), nil
		}
		return result, nil
	case "resources/read":
		uri := params.Text("uri")
		if alone {
			return nil, &failure{invalidParams, "Unknown resource: " + uri, pyjson.Obj("uri", uri)}
		}
		return nil, &failure{invalidParams, "Unknown resource: " + uri, pyjson.Obj("uri", uri)}
	default:
		return nil, unknownMethod(method)
	}
	if !alone {
		return result, nil
	}
	// The lists say how long they may be kept, their keys in the order of their names.
	listed := pyjson.Obj("cacheScope", "private")
	keys := append(slices.Collect(result.Keys()), "resultType")
	slices.Sort(keys)
	for _, key := range keys {
		if key == "resultType" {
			listed.Set(key, "complete")
		} else {
			listed.Set(key, result.Get(key))
		}
	}
	return s.complete(listed.Set("ttlMs", 0)), nil
}

// sorted is the list of tools as the handshake's revisions write it: a schema's properties, what it requires and its type
// first, in that order, then what else it says (the SDK's models name the first three).
func sorted(tools []any) []any {
	written := make([]any, len(tools))
	for i, one := range tools {
		tool, is := one.(*pyjson.Object)
		if !is {
			written[i] = one
			continue
		}
		schema, ordered := tool.In("inputSchema"), pyjson.Obj()
		for _, key := range []string{"properties", "required", "type"} {
			if schema.Has(key) {
				ordered.Set(key, schema.Get(key))
			}
		}
		for key, value := range schema.All() {
			ordered.Set(key, value)
		}
		written[i] = tool.Clone().Set("inputSchema", ordered)
	}
	return written
}

func capabilities() *pyjson.Object {
	return pyjson.Obj("prompts", pyjson.Obj("listChanged", false), "resources", pyjson.Obj("listChanged", false, "subscribe", false),
		"tools", pyjson.Obj("listChanged", false))
}

func (s *server) about() *pyjson.Object {
	return pyjson.Obj("name", s.offer.Name, "title", s.offer.Title, "version", s.offer.Version)
}

// complete says who answered, at the end of a result that carries itself.
func (s *server) complete(result *pyjson.Object) *pyjson.Object {
	return result.Set("_meta", pyjson.Obj(serverInfoKey, s.about()))
}

func (s *server) prompt(params *pyjson.Object, alone bool) (*pyjson.Object, *failure) {
	name := params.Text("name")
	refused := func(said string) *failure {
		if alone {
			return &failure{code: internalError, message: "Internal server error"}
		}
		return &failure{code: 0, message: said}
	}
	at := slices.IndexFunc(s.offer.Prompts, func(one Prompt) bool { return one.Name == name })
	if at < 0 {
		return nil, refused("Unknown prompt: " + name)
	}
	if given, _ := params.Get("arguments").(*pyjson.Object); given != nil && given.Len() > 0 {
		return nil, refused("Error rendering prompt " + name)
	}
	one := s.offer.Prompts[at]
	result := pyjson.Obj("description", one.Description,
		"messages", []any{pyjson.Obj("content", pyjson.Obj("text", one.Text, "type", "text"), "role", "user")})
	if alone {
		result.Set("resultType", "complete")
		return s.complete(result), nil
	}
	return result, nil
}

func blocks(content []Block) []any {
	written := []any{}
	for _, block := range content {
		if block.PNG != nil {
			written = append(written, pyjson.Obj("data", base64.StdEncoding.EncodeToString(block.PNG), "mimeType", "image/png", "type", "image"))
			continue
		}
		written = append(written, pyjson.Obj("text", block.Text, "type", "text"))
	}
	return written
}
