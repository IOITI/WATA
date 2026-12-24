package release

import (
	"context"
	"slices"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
)

// The console makes its backtests and studies in a language of their own, which it reads as it starts, and a third one is
// there for them: the Python's, each made again by the Go to be compared.
const (
	backtestsName = "backtests"
	both          = "both"
)

// switchBacktests has the console made again, alone and on the image it runs, to make its backtests in another language.
func (h *host) switchBacktests(ctx context.Context, language string, e errand) (*pyjson.Object, error) {
	if !slices.Contains([]string{deploy.Python, deploy.Go, both}, language) {
		return nil, refusef("Not a language of the backtests: %s (%s, %s or %s)", language, deploy.Python, deploy.Go, both)
	}
	end, err := h.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer end()
	found, err := h.look(ctx)
	if err != nil {
		return nil, err
	}
	c := found.container(console)
	if c == nil || c.Image == "" || !c.Running {
		return nil, refusef("%s, which makes the backtests, does not run here", console)
	}
	pinned, err := readPins(h.at.pins())
	if err != nil {
		return nil, err
	}
	before := pinned.language(backtestsName)
	if language == before {
		h.say("The backtests are made in " + language + " already")
		return pyjson.Obj("steps", []any{}), nil
	}
	if language != deploy.Python {
		able, err := h.makesBacktestsInGo(ctx, c.Image)
		if err != nil {
			return nil, err
		}
		if !able {
			return nil, refusef("%s holds no Go program to make backtests with", c.Image)
		}
	}
	if !e.force {
		if why := holding(console, c.Role, found.situation, found.holds); why != "" {
			return nil, refusef("%s is held back: %s", console, why)
		}
	}
	e.kind, e.version = "runtime", found.newest
	record, err := h.move(ctx, []*move{{
		container: console, role: c.Role, state: waiting, before: c.Image, after: c.Image, backtestsFrom: before, backtestsTo: language,
	}}, e)
	if err != nil {
		return nil, err
	}
	return record, h.refresh(ctx)
}

// makesBacktestsInGo says whether an image holds the program for it.
func (h *host) makesBacktestsInGo(ctx context.Context, name string) (bool, error) {
	image, err := h.docker.image(ctx, name)
	if err != nil || image == nil {
		return false, err
	}
	manifest, err := h.manifest(ctx, image.Text("Id"))
	return slices.Contains(manifest.In("containers").In(console).List("files"), any("cmd/wata-backtest/main.go")), err
}
