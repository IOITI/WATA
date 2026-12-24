package front

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
)

// parting is the first place two answers part.
type parting struct{ where, how string }

// differ says where the Go's answer first parts from the Python's, as JSON is written: the keys and their order, the
// items, the values and the kinds of the numbers. What leftOut names is not looked at. ok is false when they are alike.
func differ(python, golang []byte, leftOut []string) (parting, bool) {
	theirs, err := pyjson.Unmarshal(python)
	if err != nil {
		return parting{"", "the Python's answer is no JSON"}, true
	}
	ours, err := pyjson.Unmarshal(golang)
	if err != nil {
		return parting{"", "the Go's answer is no JSON"}, true
	}
	out := make([][]string, len(leftOut))
	for i, path := range leftOut {
		out[i] = strings.Split(path, ".")
	}
	return apart(theirs, ours, nil, out)
}

func apart(python, golang any, at []string, out [][]string) (parting, bool) {
	said := func(how string) (parting, bool) { return parting{strings.Join(at, "."), how}, true }
	switch theirs := python.(type) {
	case *pyjson.Object:
		ours, is := golang.(*pyjson.Object)
		if !is {
			return said("another kind")
		}
		theirKeys, ourKeys := kept(theirs, at, out), kept(ours, at, out)
		for i, key := range theirKeys {
			if !slices.Contains(ourKeys, key) {
				return parting{join(at, key), "not in the Go's"}, true
			}
			if i >= len(ourKeys) || ourKeys[i] != key {
				return parting{join(at, key), "in another order"}, true
			}
		}
		if len(ourKeys) > len(theirKeys) {
			return parting{join(at, ourKeys[len(theirKeys)]), "not in the Python's"}, true
		}
		for _, key := range theirKeys {
			if found, parts := apart(theirs.Get(key), ours.Get(key), append(slices.Clip(at), key), out); parts {
				return found, true
			}
		}
	case []any:
		ours, is := golang.([]any)
		if !is {
			return said("another kind")
		}
		if len(theirs) != len(ours) {
			return said("another number of items")
		}
		for i := range theirs {
			if found, parts := apart(theirs[i], ours[i], append(slices.Clip(at), strconv.Itoa(i)), out); parts {
				return found, true
			}
		}
	default:
		// nil, a bool, a string, an int64, a float64 or a number too large for them: alike when of one kind and equal.
		if !alike(python, golang) {
			return said("another value")
		}
	}
	return parting{}, false
}

// kept are the keys of an object that are looked at, in their order.
func kept(object *pyjson.Object, at []string, out [][]string) []string {
	var keys []string
	for key := range object.All() {
		if !leftOutAt(append(slices.Clip(at), key), out) {
			keys = append(keys, key)
		}
	}
	return keys
}

func leftOutAt(at []string, out [][]string) bool {
	return slices.ContainsFunc(out, func(path []string) bool {
		return slices.EqualFunc(path, at, func(part, name string) bool { return part == "*" || part == name })
	})
}

func join(at []string, key string) string { return strings.Join(append(slices.Clip(at), key), ".") }

func alike(a, b any) bool {
	switch one := a.(type) {
	case float64:
		other, is := b.(float64)
		return is && (one == other || math.IsNaN(one) && math.IsNaN(other))
	case *big.Int:
		other, is := b.(*big.Int)
		return is && one.Cmp(other) == 0
	default:
		return a == b
	}
}
