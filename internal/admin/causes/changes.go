package causes

import (
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytime"
)

// The changes that correct nothing: a rule taken live, or out of it.
const (
	WentLive = "live"
	LeftLive = "left_live"
)

func moment(value any) (float64, bool) {
	text, _ := value.(string)
	at, _, err := pytime.Parse(text)
	if err != nil {
		return 0, false
	}
	return pytime.Timestamp(at), true
}

// OfRule are the changes that a rule's time line tells (rulehistory.Timeline): of what it runs, of what its alerts do, and
// its switches into and out of live.
func OfRule(timeline []any) []Change {
	var found []Change
	for _, one := range timeline {
		event, _ := one.(*pyjson.Object)
		at, is := moment(event.Get("at"))
		if !is {
			continue
		}
		switch kind := event.Text("kind"); kind {
		case "changed":
			found = append(found, Change{At: at, Kind: "rule", Said: pyjson.Obj("changes", event.List("changes"))})
		case "changed_live":
			if slices.Contains(event.List("fields"), any("alerts")) {
				found = append(found, Change{At: at, Kind: "rule", Said: pyjson.Obj("changes", []any{pyjson.Obj("what", "alerts", "before", nil, "after", nil)})})
			}
		case WentLive, LeftLive:
			found = append(found, Change{At: at, Kind: kind, Said: &pyjson.Object{}, Aside: true})
		}
	}
	return found
}

// OfSettings are the saves of the configuration that changed a setting read is true of, each with those alone. A save
// applies as the services start next, which nothing here tells.
func OfSettings(saves []any, read func(path string) bool) []Change {
	var found []Change
	for _, one := range saves {
		save, _ := one.(*pyjson.Object)
		at, is := moment(save.Get("at"))
		if !is {
			continue
		}
		changes := []any{}
		for _, change := range save.Objects("changes") {
			if path := change.Text("path"); read(path) {
				changes = append(changes, pyjson.Obj("what", path, "before", change.Get("before"), "after", change.Get("after")))
			}
		}
		if len(changes) > 0 {
			found = append(found, Change{At: at, Kind: "settings", Said: pyjson.Obj("changes", changes)})
		}
	}
	return found
}

// ReadBy says whether a path of the configuration is one of these, or under one of them.
func ReadBy(paths []string) func(path string) bool {
	return func(path string) bool {
		return slices.ContainsFunc(paths, func(one string) bool {
			rest, under := strings.CutPrefix(path, one)
			return under && (rest == "" || rest[0] == '.')
		})
	}
}
