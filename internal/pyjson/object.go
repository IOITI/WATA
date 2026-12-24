package pyjson

import (
	"iter"
	"slices"
)

// Object is a JSON object that keeps its keys in the order they came, as a Python dict does. Its zero value is empty
// and ready to use.
type Object struct {
	members []member
	places  map[string]int // where each key is, once there are enough of them for a search to cost
}

type member struct {
	key   string
	value any
}

// searched is the most members an Object looks through one by one.
const searched = 12

// Obj makes an Object of keys and values in turn: Obj("id", 7, "name", "R60"). It panics on a key that is no string,
// or without its value: both are mistakes of the code that calls it.
func Obj(keysAndValues ...any) *Object {
	if len(keysAndValues)%2 != 0 {
		panic("pyjson: a key without its value")
	}
	o := &Object{members: make([]member, 0, len(keysAndValues)/2)}
	for i := 0; i < len(keysAndValues); i += 2 {
		o.Set(keysAndValues[i].(string), keysAndValues[i+1])
	}
	return o
}

// OrNull is what a pointer leads to, null when it leads nowhere: how a figure that there may not be is written.
func OrNull[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

// TextOrNull is a text, null when it is empty: how what may be left unsaid is written.
func TextOrNull(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// ObjectOrNull is an object as another one holds it, null when there is none: a nil *Object held as any is no nil.
func ObjectOrNull(object *Object) any {
	if object == nil {
		return nil
	}
	return object
}

func (o *Object) find(key string) int {
	if o == nil {
		return -1
	}
	if o.places != nil {
		if i, there := o.places[key]; there {
			return i
		}
		return -1
	}
	for i := range o.members {
		if o.members[i].key == key {
			return i
		}
	}
	return -1
}

// Set gives key its value: in its place when the key is there, at the end otherwise. It returns o.
func (o *Object) Set(key string, value any) *Object {
	if i := o.find(key); i >= 0 {
		o.members[i].value = value
		return o
	}
	o.members = append(o.members, member{key, value})
	if o.places != nil {
		o.places[key] = len(o.members) - 1
	} else if len(o.members) > searched {
		o.index()
	}
	return o
}

func (o *Object) index() {
	o.places = make(map[string]int, len(o.members))
	for i := range o.members {
		o.places[o.members[i].key] = i
	}
}

// Get gives the value of key, nil when there is none. A nil Object has none.
func (o *Object) Get(key string) any {
	if i := o.find(key); i >= 0 {
		return o.members[i].value
	}
	return nil
}

// Has says whether key is there, its value being null or not.
func (o *Object) Has(key string) bool { return o.find(key) >= 0 }

// Delete takes key away, if it is there.
func (o *Object) Delete(key string) {
	i := o.find(key)
	if i < 0 {
		return
	}
	o.members = slices.Delete(o.members, i, i+1)
	if o.places != nil {
		o.index()
	}
}

// Len is how many keys there are.
func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.members)
}

// All goes through the keys and their values, in order.
func (o *Object) All() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		if o == nil {
			return
		}
		for i := range o.members {
			if !yield(o.members[i].key, o.members[i].value) {
				return
			}
		}
	}
}

// Keys goes through the keys, in order.
func (o *Object) Keys() iter.Seq[string] {
	return func(yield func(string) bool) {
		for key := range o.All() {
			if !yield(key) {
				return
			}
		}
	}
}

// Clone is a copy of o whose keys may be changed without changing o. The values are the same ones.
func (o *Object) Clone() *Object {
	copied := &Object{}
	if o != nil {
		copied.members = slices.Clone(o.members)
		if o.places != nil {
			copied.index()
		}
	}
	return copied
}
