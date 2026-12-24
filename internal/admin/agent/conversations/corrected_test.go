package conversations

import (
	"context"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/agent/loop"
	"github.com/IOITI/wata/internal/admin/agent/store"
	"github.com/IOITI/wata/internal/pyjson"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// A request's cost is added at its end, whole: what it had cost when it failed is not added a second time.
func TestARequestAskedAgainCostsWhatItCosts(t *testing.T) {
	a := tend(t)
	id := a.task(t)
	request := a.meta(t, id).Get("request")
	for _, line := range []*pyjson.Object{
		pyjson.Obj("role", "assistant", "request", 7, "usd", 1.0), // another request's
		pyjson.Obj("role", "assistant", "request", request, "usd", 0.25),
		pyjson.Obj("role", "user", "request", request),
		pyjson.Obj("role", "assistant", "request", request, "usd", 0.5),
	} {
		if err := a.Store.Append(id, store.Messages, line); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.Store.UpdateMeta(id, pyjson.Obj("status", loop.Failed, "cost_usd", 1.75)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Retry(id); err != nil {
		t.Fatal(err)
	}
	if cost := a.meta(t, id).Get("cost_usd"); cost != 1.0 {
		t.Errorf("its conversation has cost %v dollars before it goes on", cost)
	}
}

// What is attached is looked at elsewhere, and another request may be asked meanwhile.
func TestOfTwoRequestsAskedAtOnceOneIsTaken(t *testing.T) {
	a := tend(t)
	id := a.task(t)
	if _, err := a.Store.UpdateMeta(id, pyjson.Obj("task", nil)); err != nil {
		t.Fatal(err)
	}
	attached := func(slug string) Again {
		return Again{Prompt: "And " + slug + "?", Attach: []*pyjson.Object{pyjson.Obj("kind", kindLuxAlgo, "id", slug)}}
	}
	look, inside := a.LuxAlgo, false
	a.LuxAlgo = func(ctx context.Context, slug string) (*pyjson.Object, error) {
		if !inside {
			inside = true
			if _, err := a.Ask(ctx, id, attached("smart-money")); err != nil {
				t.Error("the one that comes first:", err)
			}
		}
		return look(ctx, slug)
	}
	before, _ := pyjson.Whole(a.meta(t, id).Get("request"))
	if _, err := a.Ask(t.Context(), id, attached("other")); err == nil || !strings.Contains(err.Error(), "still working") {
		t.Error("the other one:", err)
	}
	after, _ := pyjson.Whole(a.meta(t, id).Get("request"))
	if held := a.meta(t, id).Objects("attached"); after != before+1 || len(held) != 1 || held[0].Get("id") != "smart-money" || len(a.queue) != 1 {
		t.Errorf("%d requests were asked, %d wait, and %v is attached", after-before, len(a.queue), held)
	}
}
