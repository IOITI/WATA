package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/admin/operator"
	"github.com/IOITI/wata/internal/admin/refuse"
	"github.com/IOITI/wata/internal/cluster"
	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/web"
)

// Pages are the Cluster page's. Whoever is signed in may look; what changes something is an action of the operator's, written
// in the audit trail.
type Pages struct {
	Agent     Agent
	Desk      *operator.Desk
	ActionsOn bool
	// Situation is what holds back a move of the lead now; nil on a server that waits, which moves none.
	Situation func(ctx context.Context) (*deploy.Situation, error)
	Now       func() time.Time
}

// Routes puts them behind the doors.
func (p *Pages) Routes(doors operator.Doors) {
	const at = "/api/system/cluster"
	doors.SignedIn.Get(at, p.page)
	doors.Acting.Post(at+"/create", p.create)
	doors.Acting.Post(at+"/start", p.start)
	doors.Acting.Post(at+"/invite", p.invite)
	doors.Acting.Post(at+"/let-in", p.letIn)
	doors.Acting.Post(at+"/turn-away", p.turnAway)
	doors.Acting.Post(at+"/lead", p.lead)
	doors.Acting.Post(at+"/takeover", p.takeover)
	doors.Acting.Post(at+"/remove", p.remove)
}

type none struct{}

func (p *Pages) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Pages) page(r *http.Request, _ *none) (any, error) {
	s, err := p.Agent.State(r.Context())
	if refuse.Is(err, refuse.Unavailable) {
		// A server on which the agent was never installed, or an agent that is being made again.
		return pyjson.Obj("available", false, "error", err.Error(), "actions_enabled", p.ActionsOn, "state", nil, "judged", nil, "holds", nil), nil
	}
	if err != nil {
		return nil, err
	}
	state, err := asJSON(s)
	if err != nil {
		return nil, err
	}
	var judged, holds any
	if !s.Alone {
		if judged, err = asJSON(Judge(s, p.now())); err != nil {
			return nil, err
		}
		if why := p.holds(r.Context()); why != "" {
			holds = why
		}
	}
	return pyjson.Obj("available", true, "error", nil, "actions_enabled", p.ActionsOn, "state", state, "judged", judged, "holds", holds), nil
}

func asJSON(value any) (any, error) {
	text, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return pyjson.Unmarshal(text)
}

// holds is why the lead had better not be moved now, "" for no reason: for about half a minute nothing watches a position.
func (p *Pages) holds(ctx context.Context) string {
	if p.Situation == nil {
		return ""
	}
	now, err := p.Situation(ctx)
	switch {
	case err != nil || now.PositionsOpen == nil:
		return "whether a position is open cannot be read"
	case max(*now.PositionsOpen, now.PositionsListed) > 0:
		return "a position is open, and nothing would watch it while the lead moves"
	case len(now.CloseIntents) > 0:
		return "a sale is still being tried"
	}
	return ""
}

// does asks something of the agent and writes it down once it took it, or may have: it goes on whatever becomes of the page.
func (p *Pages) does(r *http.Request, path string, asked, into any, action, detail string) error {
	ctx, end := context.WithTimeout(context.WithoutCancel(r.Context()), askWithin)
	defer end()
	err := p.Agent.Ask(ctx, path, asked, into)
	if nobody := (*unsure)(nil); errors.As(err, &nobody) {
		detail = strings.TrimSpace(detail + " (whether it was done is not known)")
	} else if err != nil {
		return err
	}
	p.Desk.Record(r, action, detail)
	return err
}

var done = pyjson.Obj("done", true)

type name struct {
	Name string `json:"name" min_length:"1" max_length:"32"`
}

func (p *Pages) create(r *http.Request, in *struct {
	Body struct {
		Name      string `json:"name" min_length:"1" max_length:"32"`
		Address   string `json:"address" min_length:"1" max_length:"260"`
		VoteBy    string `json:"vote_by" pattern:"^(bucket|servers)$"`
		Endpoint  string `json:"endpoint" default:"" max_length:"300"`
		Region    string `json:"region" default:"auto" max_length:"60"`
		Bucket    string `json:"bucket" default:"" max_length:"100"`
		Folder    string `json:"folder" default:"" max_length:"200"`
		KeyID     string `json:"key_id" default:"" max_length:"200"`
		SecretKey string `json:"secret_key" default:"" max_length:"400"`
	} `body:"json"`
},
) (any, error) {
	b := in.Body
	// The containers are all made again: what holds a move of the lead back holds this back.
	if why := p.holds(r.Context()); why != "" {
		return nil, web.Refuse(http.StatusConflict, "Not now: "+why+". WATA's containers are all made again when a cluster is set up")
	}
	made := cluster.Creating{Name: b.Name, Address: b.Address, VoteBy: cluster.VoteBy(b.VoteBy)}
	where := "its servers"
	if made.VoteBy == cluster.ByBucket {
		made.Endpoint, made.Region, made.Bucket, made.Folder, made.KeyID, made.SecretKey = b.Endpoint, b.Region, b.Bucket, b.Folder, b.KeyID, b.SecretKey
		where = "the bucket " + b.Bucket
	}
	return done, p.does(r, "/create", made, nil, "set up a cluster", fmt.Sprintf("%s at %s, which votes by %s", b.Name, b.Address, where))
}

type forced struct {
	Body struct {
		Force bool `json:"force" default:"false"`
	} `body:"json"`
}

// start goes on with a set-up that was cut short, or held back.
func (p *Pages) start(r *http.Request, in *forced) (any, error) {
	action := "go on with setting up the cluster"
	if in.Body.Force {
		action += " ANYWAY"
	}
	return done, p.does(r, "/start", switched{in.Body.Force}, nil, action, "")
}

type switched struct {
	On bool `json:"on"`
}

func (p *Pages) invite(r *http.Request, _ *none) (any, error) {
	var code struct {
		Code string `json:"code"`
	}
	if err := p.does(r, "/invite", none{}, &code, "invite a server into the cluster", "The code is good once, for 15 minutes"); err != nil {
		return nil, err
	}
	return pyjson.Obj("code", code.Code), nil
}

func (p *Pages) letIn(r *http.Request, in *struct {
	Body struct {
		Name string `json:"name" min_length:"1" max_length:"32"`
		Key  string `json:"key" min_length:"64" max_length:"64"`
	} `body:"json"`
},
) (any, error) {
	asked := struct {
		Key string `json:"key"`
	}{in.Body.Key}
	return done, p.does(r, "/let-in", asked, nil, "let "+in.Body.Name+" into the cluster", "Its key: "+in.Body.Key)
}

func (p *Pages) turnAway(r *http.Request, _ *none) (any, error) {
	return done, p.does(r, "/turn-away", none{}, nil, "end the invitation into the cluster", "")
}

// lead moves the lead to a server, or has this one take it whatever the others say, when it does not lead.
func (p *Pages) lead(r *http.Request, in *struct {
	Body struct {
		To    string  `json:"to" min_length:"1" max_length:"32"`
		Force bool    `json:"force" default:"false"`
		Off   *string `json:"off" max_length:"32"` // by force: the server that the operator said to be off, "" for all the others
	} `body:"json"`
},
) (any, error) {
	s, err := p.Agent.State(r.Context())
	if err != nil {
		return nil, err
	}
	to := in.Body.To
	switch {
	case to == s.Server && s.Leads:
		return nil, web.Refuse(http.StatusConflict, "This server leads already")
	case to == s.Server && in.Body.Force: // the one that led last too, once the others that vote are gone
		leads, off := s.Leader, s.Leader+" is off and stays off"
		if s.Leader == "" || s.Leader == s.Server {
			leads, off = "", "the other servers are off and stay off"
		}
		if said := in.Body.Off; said != nil && *said != leads { // another leads by now, of which nobody said so
			return nil, web.Refuse(http.StatusConflict, "Who leads changed meanwhile. Look at the page again, and say which server is off")
		}
		return done, p.does(r, "/lead", switched{true}, nil, "have "+to+" lead BY FORCE", "The operator said that "+off)
	case to == s.Server || s.Leader != s.Server:
		return nil, web.Refuse(http.StatusConflict, "This server does not lead: it can only be made to lead itself, by force")
	}
	action := "give the lead to " + to
	if why := p.holds(r.Context()); why != "" {
		if !in.Body.Force {
			return nil, web.Refuse(http.StatusConflict, "Held back: "+why+". Move the lead anyway to go ahead all the same: that is recorded")
		}
		action += " ANYWAY (" + why + ")"
	}
	return done, p.does(r, "/give", name{to}, nil, action, "")
}

func (p *Pages) takeover(r *http.Request, in *struct {
	Body struct {
		On bool `json:"on"`
	} `body:"json"`
},
) (any, error) {
	action, detail := "switch automatic takeover on", ""
	if !in.Body.On {
		action, detail = "switch automatic takeover off", "No server takes over by itself until it is on again"
	}
	return done, p.does(r, "/hold", switched{!in.Body.On}, nil, action, detail)
}

func (p *Pages) remove(r *http.Request, in *struct {
	Body name `body:"json"`
},
) (any, error) {
	return done, p.does(r, "/remove", in.Body, nil, "remove "+in.Body.Name+" from the cluster", "It held a copy of every credential")
}
