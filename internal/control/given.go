package control

import (
	"context"

	"github.com/IOITI/wata/internal/pyjson"
)

// States is what the console would be told of each container of WATA's, read from Docker at a socket, for a program that
// sets it beside what the live service says. It looks at containers and can do nothing to them.
func States(ctx context.Context, socket string) (*pyjson.Object, error) {
	d := &desk{docker: dockerAt(socket), last: map[string]*pyjson.Object{}}
	return d.states(ctx), nil
}
