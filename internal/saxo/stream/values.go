package stream

import (
	"errors"
	"iter"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
)

// What Saxo sends is taken as Python took it. A message of another shape than Saxo documents is refused in Python's words,
// which the log has always said, never read as if it said nothing.

// ordered keeps things under their keys, in the order the keys first came.
type ordered[K comparable, V any] struct {
	keys []K
	by   map[K]V
}

func (o *ordered[K, V]) get(key K) (V, bool) {
	value, is := o.by[key]
	return value, is
}

func (o *ordered[K, V]) put(key K, value V) {
	if _, is := o.by[key]; !is {
		o.keys = append(o.keys, key)
	}
	if o.by == nil {
		o.by = map[K]V{}
	}
	o.by[key] = value
}

// drop takes a key away, and says whether it was there.
func (o *ordered[K, V]) drop(key K) bool {
	if _, is := o.by[key]; !is {
		return false
	}
	delete(o.by, key)
	at := slices.Index(o.keys, key)
	o.keys = slices.Delete(slices.Clone(o.keys), at, at+1) // whoever goes through them keeps those there were
	return true
}

func (o *ordered[K, V]) values() []V {
	values := make([]V, len(o.keys))
	for i, key := range o.keys {
		values[i] = o.by[key]
	}
	return values
}

// told are the things a subscription tells of, each as last told: replaced at each change and never changed, so that
// what was handed out stays as it was.
type told = ordered[any, *pyjson.Object]

// keyOf is what tells a thing from another: 101 and 101.0 are one number.
func keyOf(id any) (any, error) {
	switch id := id.(type) {
	case []any, *pyjson.Object, []byte:
		kind := pyjson.TypeName(id)
		return nil, errors.New("cannot use '" + kind + "' as a dict key (unhashable type: '" + kind + "')")
	case float64:
		if whole := int64(id); float64(whole) == id {
			return whole, nil
		}
	case bool:
		if id {
			return int64(1), nil
		}
		return int64(0), nil
	}
	return id, nil
}

// objectOf takes a value for an object.
func objectOf(value any) (*pyjson.Object, error) {
	object, is := value.(*pyjson.Object)
	if !is {
		return nil, errors.New("'" + pyjson.TypeName(value) + "' object has no attribute 'get'")
	}
	return object, nil
}

// isAbout says whether Saxo names a subscription among those it speaks of: a list of names, and all of them when it gives
// none.
func isAbout(named any, reference string) (bool, error) {
	if !pyjson.Truthy(named) {
		return true, nil
	}
	switch named := named.(type) {
	case []any:
		return slices.Contains(named, any(reference)), nil
	case *pyjson.Object:
		return named.Has(reference), nil
	case string:
		return strings.Contains(named, reference), nil
	}
	return false, errors.New("argument of type '" + pyjson.TypeName(named) + "' is not a container or iterable")
}

// partOf is the object under another, an empty one when nothing is there.
func partOf(object *pyjson.Object, name string) (*pyjson.Object, error) {
	if !object.Has(name) {
		return &pyjson.Object{}, nil
	}
	return objectOf(object.Get(name))
}

// objectsIn goes through a value taken for a list of objects, up to the first that is none.
func objectsIn(value any) iter.Seq2[*pyjson.Object, error] {
	return func(yield func(*pyjson.Object, error) bool) {
		list, is := value.([]any)
		if !is {
			switch other := value.(type) {
			case string:
				if other != "" {
					yield(objectOf("")) // Python goes through its letters
				}
			case *pyjson.Object:
				if other.Len() > 0 {
					yield(objectOf("")) // or through the names in it
				}
			default:
				yield(nil, errors.New("'"+pyjson.TypeName(value)+"' object is not iterable"))
			}
			return
		}
		for _, one := range list {
			if object, err := objectOf(one); !yield(object, err) || err != nil {
				return
			}
		}
	}
}
