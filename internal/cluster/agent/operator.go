package agent

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/cluster/replica"
)

// What the operator asks of this server's agent, through a socket that root alone opens.

const socketFile = "agent.sock"

// changeWithin is how long a change may take to be written before the operator is told that nobody knows.
const changeWithin = 20 * time.Second

type (
	named struct {
		Name string `json:"name"`
	}
	keyed struct {
		Key string `json:"key"`
	}
	switched struct {
		On bool `json:"on"`
	}
	coded struct {
		Code string `json:"code"`
	}
)

func (a *Agent) orders() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /state", func(w http.ResponseWriter, r *http.Request) {
		s, err := a.State(r.Context())
		if err != nil {
			refuse(w, http.StatusServiceUnavailable, err)
			return
		}
		reply(w, s)
	})
	mux.HandleFunc("POST /invite", func(w http.ResponseWriter, r *http.Request) {
		err := a.fits(r.Context())
		code := ""
		if err == nil {
			code, err = a.Invite()
		}
		if err == nil && a.Host != nil {
			err = a.admits(r.Context()) // before the code is shown: it is good at once
		}
		answer(w, coded{code}, err)
	})
	mux.HandleFunc("POST /let-in", func(w http.ResponseWriter, r *http.Request) {
		var asked keyed
		if read(w, r, &asked) {
			answer(w, nil, a.LetIn(r.Context(), asked.Key))
		}
	})
	mux.HandleFunc("POST /copy", func(w http.ResponseWriter, r *http.Request) {
		var asked named
		if read(w, r, &asked) {
			ordered := struct {
				At time.Time `json:"at"`
			}{time.Now().UTC()} // before the order: a copy that began since holds what there was
			answer(w, ordered, a.hurry(asked.Name))
		}
	})
	mux.HandleFunc("POST /turn-away", func(w http.ResponseWriter, _ *http.Request) {
		a.door.close()
		answer(w, nil, nil)
	})
	mux.HandleFunc("POST /give", func(w http.ResponseWriter, r *http.Request) {
		var asked named
		if read(w, r, &asked) {
			answer(w, nil, a.gives(r.Context(), asked.Name))
		}
	})
	mux.HandleFunc("POST /lead", func(w http.ResponseWriter, r *http.Request) {
		var asked switched // by force
		if !read(w, r, &asked) {
			return
		}
		if asked.On {
			answer(w, nil, a.forces(r.Context()))
		} else {
			answer(w, nil, a.asksTheLead(r.Context()))
		}
	})
	mux.HandleFunc("POST /hold", func(w http.ResponseWriter, r *http.Request) {
		var asked switched
		if read(w, r, &asked) {
			answer(w, nil, a.change(r.Context(), func(d *cluster.Document) error { d.Hold = asked.On; return nil }))
		}
	})
	mux.HandleFunc("POST /start", func(w http.ResponseWriter, r *http.Request) {
		var asked switched // by force
		switch {
		case !read(w, r, &asked):
		case a.Begins == nil:
			answer(w, nil, errors.New("This agent brings no server to its place."))
		default:
			answer(w, nil, a.Begins.start(a.during, asked.On))
		}
	})
	mux.HandleFunc("POST /remove", func(w http.ResponseWriter, r *http.Request) {
		var asked named
		if read(w, r, &asked) {
			answer(w, nil, a.removes(r.Context(), asked.Name))
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, end := context.WithTimeout(r.Context(), changeWithin)
		defer end()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

// unsure is an error after which nobody knows whether what was asked is done, or will be. The console, which writes down what was
// asked, tells it from a refusal by its status.
type unsure struct{ error }

func answer(w http.ResponseWriter, value any, err error) {
	if _, is := errors.AsType[unsure](err); is {
		refuse(w, http.StatusGatewayTimeout, err)
		return
	}
	if err != nil {
		refuse(w, http.StatusConflict, err)
		return
	}
	if value == nil {
		value = struct{}{}
	}
	reply(w, value)
}

// listens opens the socket in the agent's folder, over the one of an agent that ended.
func listens(ctx context.Context, folder string) (net.Listener, error) {
	return replica.Listen(ctx, filepath.Join(folder, socketFile))
}

// Tell asks something of the agent that runs on this server.
func Tell(ctx context.Context, folder, path string, asked, into any) error {
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", filepath.Join(folder, socketFile))
	}}}
	if asked == nil {
		asked = struct{}{}
	}
	err := call(ctx, client, path, asked, into)
	if wrong := (*net.OpError)(nil); errors.As(err, &wrong) {
		if _, none := Load(folder); none != nil {
			return none
		}
		return errors.New("The agent of this server does not run: systemctl status watacluster says why.")
	}
	return err
}
