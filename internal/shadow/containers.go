package shadow

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// The control service has nothing to compare it with but its answers: the live one is asked what each container does,
// as the console asks it, and Docker is looked at by the shadow. Neither restarts anything.

// Containers compares the two.
type Containers struct {
	Live  string // the live control service
	Token string // its token
	// Look reads Docker as the control service does.
	Look     func(ctx context.Context) (*pyjson.Object, error)
	Compared func(ctx context.Context, what string, same bool, live, shadow, not string)
}

const lookedEvery = 5 * time.Minute

// ofTheLiveOne are what the live service alone can say: the restarts it was asked for.
var ofTheLiveOne = []string{"restarting", "last_restart"}

// Run compares now, then every five minutes, until ctx ends.
func (c *Containers) Run(ctx context.Context) {
	client := outward(askedAt)
	for wait := time.Duration(0); ; wait = lookedEvery {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		c.once(ctx, &client)
	}
}

func (c *Containers) once(ctx context.Context, client *http.Client) {
	mine, errMine := c.Look(ctx)
	if errMine == nil { // as it would be sent
		var value any
		if value, errMine = pyjson.Unmarshal(pyjson.MustMarshal(mine, pyjson.Style{})); errMine == nil {
			mine, _ = value.(*pyjson.Object)
		}
	}
	live, errLive := c.ask(ctx, client)
	switch {
	case ctx.Err() != nil:
		return
	case errLive != nil:
		c.Compared(ctx, "containers", false, "", "", "the live control service gave no answer")
		return
	case errMine != nil:
		c.Compared(ctx, "containers", false, "", "", "Docker gave the shadow no answer")
		return
	}
	said := func(of *pyjson.Object) map[string]string {
		found := map[string]string{}
		list, _ := of.Get("services").([]any)
		for _, one := range list {
			container, is := one.(*pyjson.Object)
			if !is {
				continue
			}
			var parts []string
			for name := range container.Keys() {
				if name != "service" && name != ofTheLiveOne[0] && name != ofTheLiveOne[1] {
					parts = append(parts, name+"="+pytext.Str(container.Get(name)))
				}
			}
			found[container.Text("service")] = strings.Join(parts, " ")
		}
		return found
	}
	a, b := said(live), said(mine)
	for name, one := range a {
		c.Compared(ctx, "container of "+name, one == b[name], one, b[name], "")
	}
	for name, one := range b {
		if _, is := a[name]; !is {
			c.Compared(ctx, "container of "+name, false, "nothing", one, "")
		}
	}
}

func (c *Containers) ask(ctx context.Context, client *http.Client) (*pyjson.Object, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.Live, "/")+"/services", nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)
	answer, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("it answered %d", answer.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(answer.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, err
	}
	object, is := value.(*pyjson.Object)
	if !is {
		return nil, fmt.Errorf("it answered no object")
	}
	return object, nil
}
