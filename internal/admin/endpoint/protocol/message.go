package protocol

// What a message must look like, said as the SDK's models say it (pydantic's words).

import (
	"strconv"

	"github.com/IOITI/wata/internal/admin/endpoint/pydantic"
	"github.com/IOITI/wata/internal/pyjson"
)

// message is a request or a notification: id is nil for the second.
type message struct {
	id     any
	method string
	params *pyjson.Object // nil when none were given
}

func (m message) paramsOrNone() *pyjson.Object {
	if m.params == nil {
		return pyjson.Obj()
	}
	return m.params
}

// shaped says whether an object holds what a request and a notification both do.
func shaped(o *pyjson.Object) bool {
	if said, _ := o.Get("jsonrpc").(string); said != "2.0" {
		return false
	}
	if _, is := o.Get("method").(string); !is {
		return false
	}
	params := o.Get("params")
	_, is := params.(*pyjson.Object)
	return params == nil || is
}

// isID says whether a value may name a request: a text, or a whole number.
func isID(value any) bool {
	switch value.(type) {
	case string:
		return true
	case bool, nil:
		return false
	}
	return pydantic.Whole(value)
}

func parts(o *pyjson.Object) message {
	params, _ := o.Get("params").(*pyjson.Object)
	return message{id: o.Get("id"), method: o.Text("method"), params: params}
}

// read is the JSON of a body, or why it is none.
func read(body []byte) (any, string) {
	if why := unreadable(body); why != "" {
		return nil, why
	}
	value, err := pyjson.Unmarshal(body)
	if err != nil { // which the SDK's reader takes
		return nil, err.Error()
	}
	return value, ""
}

func at(said string, line, column int) string {
	return said + " at line " + strconv.Itoa(line) + " column " + strconv.Itoa(column)
}

// envelope reads a message of the handshake's revisions, which is a request, a notification, or an answer to a request of the
// server's (which it never makes: such a one is taken and forgotten, as a notification is).
func envelope(value any) (message, string) {
	o, is := value.(*pyjson.Object)
	if is {
		if failed(o) { // before a request, when it could be both: of two that fit, it is the one that says more
			return message{}, ""
		}
		if shaped(o) {
			if isID(o.Get("id")) {
				return parts(o), ""
			}
			m := parts(o)
			m.id = nil
			return m, ""
		}
		if said, _ := o.Get("jsonrpc").(string); said == "2.0" {
			if result, is := o.Get("result").(*pyjson.Object); is && result != nil && isID(o.Get("id")) {
				return message{}, ""
			}
		}
	}
	return message{}, pydantic.Union(value)
}

// failed says whether an object is the answer to a request that failed.
func failed(o *pyjson.Object) bool {
	said, _ := o.Get("jsonrpc").(string)
	why, is := o.Get("error").(*pyjson.Object)
	if said != "2.0" || !is || !pydantic.Whole(why.Get("code")) || !o.Has("id") || o.Get("id") != nil && !isID(o.Get("id")) {
		return false
	}
	_, is = why.Get("message").(string)
	return is
}

// surface is what a method's parameters must be for the revision, before anything is done with them.
func surface(m message, version string) *failure {
	params := m.paramsOrNone()
	alone := version == modern
	switch m.method {
	case "ping", "initialize", "logging/setLevel", "resources/subscribe", "resources/unsubscribe":
		if alone {
			return unknownMethod(m.method)
		}
	case "server/discover", "subscriptions/listen":
		if !alone {
			return unknownMethod(m.method)
		}
	case "completion/complete", "prompts/get", "prompts/list", "resources/list", "resources/templates/list", "resources/read", "tools/call", "tools/list":
	default:
		return unknownMethod(m.method)
	}
	if meta, sent := params.Get("_meta"), params.Has("_meta"); sent && meta != nil {
		of, is := meta.(*pyjson.Object)
		if !is {
			return wrongParams()
		}
		if token := of.Get("progressToken"); token != nil {
			if _, is := token.(string); !is && (!pydantic.Whole(token) || isBool(token)) {
				return wrongParams()
			}
		}
	}
	text := func(o *pyjson.Object, key string) bool {
		_, is := o.Get(key).(string)
		return is
	}
	object := func(key string) bool {
		_, is := params.Get(key).(*pyjson.Object)
		return is
	}
	absentOr := func(key string, is func(string) bool) bool { return params.Get(key) == nil || is(key) }
	good := true
	switch m.method {
	case "initialize":
		info, is := params.Get("clientInfo").(*pyjson.Object)
		good = is && text(params, "protocolVersion") && object("capabilities") && text(info, "name") && text(info, "version")
	case "tools/call":
		good = text(params, "name") && absentOr("arguments", object)
	case "prompts/get":
		given, _ := params.Get("arguments").(*pyjson.Object)
		good = text(params, "name") && absentOr("arguments", object)
		if good && given != nil {
			for _, value := range given.All() {
				if _, is := value.(string); !is {
					good = false
				}
			}
		}
	case "resources/read", "resources/subscribe", "resources/unsubscribe":
		good = text(params, "uri")
	case "tools/list", "prompts/list", "resources/list", "resources/templates/list":
		good = absentOr("cursor", func(key string) bool { return text(params, key) })
	case "completion/complete":
		good = object("ref") && object("argument")
	case "logging/setLevel":
		level, _ := params.Get("level").(string)
		switch level {
		case "debug", "info", "notice", "warning", "error", "critical", "alert", "emergency":
		default:
			good = false
		}
	case "subscriptions/listen":
		good = object("notifications")
	}
	if !good {
		return wrongParams()
	}
	return nil
}

func isBool(value any) bool {
	_, is := value.(bool)
	return is
}
