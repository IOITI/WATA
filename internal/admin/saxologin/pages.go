package saxologin

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo/login"
	"github.com/IOITI/wata/internal/web"
)

// How much of a reason goes in the address the browser is sent to, and in the log: of Saxo's, and of ours.
const (
	longestSaid = 100
	longestWhy  = 200
)

// Pages show the login's state, and take the browser back from Saxo.
type Pages struct {
	Desk  *operator.Desk
	Login *Login
	Log   *slog.Logger
}

// Routes puts them behind the doors.
func (p *Pages) Routes(doors operator.Doors) {
	doors.Open.Get(login.CallbackPath, p.back)
	doors.SignedIn.Get("/api/system/saxo", func(r *http.Request, _ *struct{}) (any, error) { return p.Login.Status(r.Context()) })
}

// back is where Saxo sends the browser to after a login. It asks no session: the browser comes from Saxo's site, which the
// session's cookie is never sent from. What admits it is the state, made for a signed-in operator and used once.
func (p *Pages) back(r *http.Request, in *struct {
	Code  *string `query:"code"`
	State *string `query:"state"`
	Error *string `query:"error"`
},
) (any, error) {
	refused := func(why string, most int) (any, error) {
		return web.Redirect("/system?saxo=refused&why=" + pytext.Quote(pytext.Head(why, most))), nil
	}
	said := func(text *string) string {
		if text == nil {
			return ""
		}
		return *text
	}
	if said(in.Error) != "" || said(in.Code) == "" || said(in.State) == "" {
		why := said(in.Error)
		if why == "" {
			why = "no code"
		}
		// On one line: anyone can call this address, and a line break would write a line of its own in the log.
		p.Log.Warn("Saxo sent the browser back without a code (" + pytext.Head(strings.Join(pytext.Fields(why), " "), longestSaid) + ")")
		return refused(why, longestSaid)
	}
	environment, err := p.Login.HandOver(r.Context(), *in.Code, in.State, p.Desk.Address(r))
	if refuse.Is(err, refuse.Invalid) || refuse.Is(err, refuse.NotPossible) {
		return refused(err.Error(), longestWhy)
	}
	if err != nil {
		return nil, err
	}
	p.Desk.Record(r, "Saxo authorization code received", environment+" account, through the admin's callback")
	return web.Redirect("/system?saxo=handed-over"), nil
}
