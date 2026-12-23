package operator

import "github.com/IOITI/wata/internal/web"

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
	return Doors{Open: server.Group, SignedIn: signedIn, Acting: signedIn.Behind(d.MayAct), Editing: signedIn.Behind(d.MayEdit)}
}
