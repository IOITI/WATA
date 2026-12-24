package operator

import (
	"net/http"

	"github.com/IOITI/wata/internal/web"
)

// openMost is what anyone may send, in bytes: a sign-in is an address, a password and a code. Python read whatever came.
const openMost = 16 << 10

// Doors are the ways into the console's API, by who may come through each.
type Doors struct {
	Open     web.Group // anyone
	SignedIn web.Group // the operator
	Acting   web.Group // the operator, while they may act on WATA
	Editing  web.Group // the operator, while they may change its configuration
}

// Doors puts them on a server.
func (d *Desk) Doors(server *web.Server) Doors {
	signedIn := server.Behind(d.SignedIn)
	short := func(r *http.Request) error { r.Body = http.MaxBytesReader(nil, r.Body, openMost); return nil }
	return Doors{Open: server.Behind(short), SignedIn: signedIn, Acting: signedIn.Behind(d.MayAct), Editing: signedIn.Behind(d.MayEdit)}
}
