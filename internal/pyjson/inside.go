package pyjson

// What another program wrote is read as it comes: a key may be missing, or hold something else than expected. These give
// what a key holds when it is of the kind asked for, and nothing otherwise, so that a value may be looked for deep inside
// without a check at each step: run.In("status").Text("state").

// In is the object that a key holds, nil when it holds none: a nil object answers as an empty one.
func (o *Object) In(key string) *Object {
	held, _ := o.Get(key).(*Object)
	return held
}

// List is the list that a key holds, nil when it holds none. One that was made here of texts, numbers or objects is given as
// one that was read is.
func (o *Object) List(key string) []any {
	held, _ := members(o.Get(key))
	return held
}

// Objects are the objects of the list that a key holds; what else the list has is passed over.
func (o *Object) Objects(key string) []*Object {
	var held []*Object
	for _, one := range o.List(key) {
		if object, is := one.(*Object); is {
			held = append(held, object)
		}
	}
	return held
}

// Text is the text that a key holds, "" when it holds none.
func (o *Object) Text(key string) string {
	held, _ := o.Get(key).(string)
	return held
}
