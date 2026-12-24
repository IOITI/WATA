// Package toolbox is the list of the tools of Claude's MCP endpoint, which the AI agent is given too.
//
// The list is Python's to the letter (tools.json, written by python -m conformance.reference build and held to the Python
// endpoint by a test): the agent's list of tools hashes, with its prompt, into each conversation, and a letter that
// differs would lose a conversation's earlier thinking.
package toolbox

import (
	_ "embed" // the list is a file

	"github.com/IOITI/wata/internal/pyjson"
)

//go:embed tools.json
var listed []byte

// Listed are the tools as the endpoint lists them, in its order: each its name, title, description, inputSchema and
// annotations. Each call gives its own, which may be changed.
func Listed() ([]*pyjson.Object, error) {
	read, err := pyjson.Unmarshal(listed)
	if err != nil {
		return nil, err
	}
	list, _ := read.([]any)
	tools := make([]*pyjson.Object, len(list))
	for i, one := range list {
		tools[i], _ = one.(*pyjson.Object)
	}
	return tools, nil
}
