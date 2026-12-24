package watchlist

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/finder"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/saxo"
	"github.com/IOITI/wata/internal/saxo/stream"
)

// What the Python does wrong and the Go does not (docs/go-port/README.md): each of these fails on the Python's way.

// followingOne is a configuration with one index, by Saxo's number.
func followingOne(t *testing.T) *config.Config {
	t.Helper()
	c := configured(t, &pyjson.Object{})
	c.Rule("allowed_indices").Set("indice_ids", pyjson.Obj("us100", "1909050"))
	return c
}

// listing finds two turbos of an index, one of each type, and chooses the first there is.
type listing struct{}

func (listing) Candidates(context.Context, finder.Search) (*finder.Candidates, error) {
	rows := []*pyjson.Object{pyjson.Obj("Uic", int64(211), "AssetType", "MiniFuture"), pyjson.Obj("Uic", int64(212), "AssetType", "WarrantKnockOut")}
	return &finder.Candidates{Best: pyjson.Obj("uic", int64(211)), Rows: rows, Known: finder.Known{},
		Groups: []finder.Group{{AssetType: "MiniFuture", UICs: []int{211}}, {AssetType: "WarrantKnockOut", UICs: []int{212}}}}, nil
}

func (listing) Choose(_ finder.Search, rows []*pyjson.Object, _ finder.Known, by finder.Subscribed) (*pyjson.Object, error) {
	if len(rows) == 0 {
		return nil, &finder.NotFound{}
	}
	return pyjson.Obj("uic", rows[0].Get("Uic"), "by", by.ContextID), nil
}

// following is a stream some of whose subscriptions end, or are refused.
type following struct {
	*live
	refuses error
}

func (f following) Follow(context.Context, []stream.Subscription) error { return f.refuses }

// A turbo is not bought on a quote that nobody keeps up to date any more.
func TestATurboWhoseSubscriptionEndedIsNoCandidate(t *testing.T) {
	settings := followingOne(t)
	begins := func(refuses error) (*manager, *live, func(when, want string)) {
		m := newManager(settings, listing{}, slog.New(slog.DiscardHandler))
		saxo := &live{t: t, manager: m}
		m.stream = following{saxo, refuses}
		if err := m.refresh(t.Context()); !errors.Is(err, refuses) {
			t.Fatal(err)
		}
		return m, saxo, func(when, want string) {
			t.Helper()
			got := "none"
			if one := m.ready(m.targets[0].index, "", m.targets[0].direction); one != nil {
				got = pytext.Str(one.Get("uic"))
			}
			if got != want {
				t.Errorf("%s: %s is to be bought, not %s", when, got, want)
			}
		}
	}
	tells := func(m *manager, assetType string, uic int64) string {
		by := m.targets[0].reference(assetType)
		if err := m.takePrices(t.Context(), stream.Prices{Of: stream.Subscription{Reference: by}, ContextID: "ctx", Rows: []*pyjson.Object{pyjson.Obj("Uic", uic)}}); err != nil {
			t.Fatal(err)
		}
		return by
	}

	m, saxo, buys := begins(nil)
	buys("found by the search", "211")
	saxo.gone = []string{"another", m.targets[0].reference("MiniFuture")}
	buys("before Saxo told a price of it", "211") // its subscription is on its way
	first := tells(m, "MiniFuture", 211)
	if second := tells(m, "WarrantKnockOut", 212); first == second {
		t.Fatal("one reference for both")
	}
	buys("once its subscription ended", "212")
	saxo.gone = append(saxo.gone, m.targets[0].reference("WarrantKnockOut"))
	buys("once both have", "none")
	saxo.gone = nil
	tells(m, "MiniFuture", 211)
	buys("told again", "211")

	m, saxo, buys = begins(errors.New("refused"))
	buys("one of them refused, and followed all the same", "211")
	saxo.gone = []string{m.targets[0].reference("MiniFuture")}
	buys("the first refused", "212")
}

func TestTheAccountsKeyIsNotInWhatHealthSays(t *testing.T) {
	settings := followingOne(t)
	const key = "AbC|dE=="
	m := newManager(settings, finder.New(settings, nobodys{}, saxo.Account{Key: key}, slog.New(slog.DiscardHandler)), slog.New(slog.DiscardHandler))
	m.stream = following{&live{t: t, manager: m}, nil}
	if err := m.refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, state := m.state(); strings.Contains(text(state), key) || !strings.Contains(text(state), "No instruments found. (Search Context: {'$top': ") {
		t.Errorf("health says %s", text(state))
	}
}

// nobodys is a Saxo that lists no turbo.
type nobodys struct{ finder.Saxo }

func (nobodys) Instruments(context.Context, *pyjson.Object) ([]*pyjson.Object, error) {
	return nil, nil
}
