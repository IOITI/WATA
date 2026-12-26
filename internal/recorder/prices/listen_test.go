package prices

import (
	"context"
	"slices"
	"testing"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/saxo"
)

// cutShort is a Saxo that takes a subscription as the run is cut short: its answer is never read.
type cutShort struct {
	gateway

	at      string // the reference of that one
	cut     context.CancelFunc
	removed []string
}

func (c *cutShort) Subscribe(ctx context.Context, _ saxo.Feed, asked *pyjson.Object) (*pyjson.Object, error) {
	if asked.Text("ReferenceId") == c.at {
		c.cut()
		return nil, ctx.Err()
	}
	return pyjson.Obj("Snapshot", pyjson.Obj()), nil
}

func (c *cutShort) Unsubscribe(_ context.Context, _ saxo.Feed, _, reference string) error {
	c.removed = append(c.removed, reference)
	return nil
}

func TestASubscriptionCutShortBeforeItsAnswerIsRemovedToo(t *testing.T) {
	for at, removed := range map[string][]string{"info-1": {"info-1"}, "px-211": {"info-1", "px-211"}} {
		ctx, cut := context.WithCancel(t.Context())
		asked := &cutShort{at: at, cut: cut}
		l := &listener{saxo: asked, contextID: "probe-1", turbos: []*turbo{{uic: 211, assetType: "WarrantOpenEndKnockOut"}}}
		if err := l.subscribe(ctx); err == nil {
			t.Errorf("%s: a run that was cut short went on", at)
		}
		l.unsubscribe(t.Context())
		if !slices.Equal(asked.removed, removed) {
			t.Errorf("cut short at %s: %v removed, not %v", at, asked.removed, removed)
		}
	}
}
