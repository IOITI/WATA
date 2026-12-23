package schema

import (
	"embed"
	"strings"
	"sync"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// A schema refers to its own parts, to those that gave themselves an address or a name, and to the official schemas of
// the drafts, which are here. Nothing is ever fetched: another address leads nowhere.

// resource is a schema that has an address, or a part of one.
type resource struct {
	contents any
	draft    draft
}

// place is an address, then a name in the resource that it is of.
type place [2]string

// anchor is a part of a resource that has a name. A dynamic one gives way to the first that has its name among the
// resources that the references came through.
type anchor struct {
	resource
	dynamic bool
}

// directory is where everything that has an address or a name is.
type directory struct {
	resources map[string]resource
	anchors   map[place]anchor
}

func (d directory) add(more directory) {
	for address, r := range more.resources {
		d.resources[address] = r
	}
	for at, a := range more.anchors {
		d.anchors[at] = a
	}
}

//go:embed metaschemas/*.json
var metaschemas embed.FS

// official is the schemas that the drafts are themselves told in, and those these are made of.
var official = sync.OnceValue(func() directory {
	all := directory{map[string]resource{}, map[place]anchor{}}
	files, err := metaschemas.ReadDir("metaschemas")
	if err != nil {
		panic(err) // they are part of the program
	}
	for _, file := range files {
		text, err := metaschemas.ReadFile("metaschemas/" + file.Name())
		if err != nil {
			panic(err)
		}
		contents, err := pyjson.Unmarshal(text)
		if err != nil {
			panic(err)
		}
		r, err := draft202012.resource(contents)
		if err != nil {
			panic(err)
		}
		found, err := listing("", r)
		if err != nil {
			panic(err)
		}
		delete(found.resources, "")
		all.add(found)
	}
	return all
})

// listing goes through a schema for whatever has an address or a name in it.
func listing(address string, root resource) (directory, error) {
	found := directory{map[string]resource{address: root}, map[place]anchor{}}
	type part struct {
		address string
		resource
	}
	left := []part{{address, root}}
	for len(left) > 0 {
		one := left[len(left)-1]
		left = left[:len(left)-1]
		id, has, err := one.draft.id(one.contents)
		if err != nil {
			return directory{}, err
		}
		if has {
			if one.address, err = joined(one.address, id); err != nil {
				return directory{}, err
			}
			found.resources[one.address] = one.resource
		}
		if err := one.names(one.address, found); err != nil {
			return directory{}, err
		}
		inside, err := one.draft.inside(one.contents)
		if err != nil {
			return directory{}, err
		}
		for _, contents := range inside {
			r, err := one.draft.resource(contents)
			if err != nil {
				return directory{}, err
			}
			left = append(left, part{one.address, r})
		}
	}
	return found, nil
}

// resource is a part of a schema of the draft, or of the one that it names itself.
func (d draft) resource(contents any) (resource, error) {
	o, is := object(contents)
	if !is || o.Get("$schema") == nil {
		return resource{contents, d}, nil
	}
	name, is := o.Get("$schema").(string)
	if !is {
		return resource{}, unusable("AttributeError", "$schema is %s", pytext.ReprOf(o.Get("$schema")))
	}
	if named, known := addresses[strings.TrimRight(name, "#")]; known {
		d = named
	}
	return resource{contents, d}, nil
}

// names adds the names that a resource gives itself.
func (r resource) names(address string, to directory) error {
	o, is := object(r.contents)
	if !is {
		return nil
	}
	if r.draft.alone() {
		if !o.Has(r.draft.name()) {
			return nil
		}
		id, is := o.Get(r.draft.name()).(string)
		if !is {
			return unusable("AttributeError", "%s is %s", r.draft.name(), pytext.ReprOf(o.Get(r.draft.name())))
		}
		if name, has := strings.CutPrefix(id, "#"); has {
			to.anchors[place{address, name}] = anchor{resource: r}
		}
		return nil
	}
	if name, is := o.Get("$anchor").(string); is {
		to.anchors[place{address, name}] = anchor{resource: r}
	}
	if name, is := o.Get("$dynamicAnchor").(string); is && r.draft == draft202012 {
		to.anchors[place{address, name}] = anchor{r, true}
	}
	return nil
}

// inside is the schemas that one of the draft holds.
func (d draft) inside(part any) ([]any, error) {
	o, is := object(part)
	if !is {
		return nil, nil
	}
	var parts []any
	for _, where := range []holding{itself, inOrder, byName} {
		for word, value := range o.All() {
			if d.holds(word) != where {
				continue
			}
			held, err := where.parts(value)
			if err != nil {
				return nil, err
			}
			if _, is := object(value); !is && d <= draft4 && strings.HasPrefix(word, "additional") {
				continue
			}
			parts = append(parts, held...)
		}
	}
	if items := o.Get("items"); items != nil && d < draft202012 {
		where := inOrder
		switch items.(type) {
		case []any, string:
		default:
			where = itself
		}
		held, err := where.parts(items)
		if err != nil {
			return nil, err
		}
		parts = append(parts, held...)
	}
	if dependencies := o.Get("dependencies"); dependencies != nil && d.alone() {
		held, err := byName.parts(dependencies)
		if err != nil {
			return nil, err
		}
		if len(held) > 0 {
			if _, is := object(held[0]); is { // the first says what they all are
				parts = append(parts, held...)
			}
		}
	}
	return parts, nil
}

// parts is the schemas in the value of a word.
func (h holding) parts(value any) ([]any, error) {
	switch h {
	case inOrder:
		return each(value)
	case byName:
		all, err := members(value)
		if err != nil {
			return nil, err
		}
		var parts []any
		for _, part := range all.All() {
			parts = append(parts, part)
		}
		return parts, nil
	}
	return []any{value}, nil
}

// leads is whether some steps go from a schema of the draft to another, which holds contents.
func (d draft) leads(steps []any, contents any) bool {
	_, isObject := object(contents)
	for i := 0; i < len(steps); i++ {
		word, _ := steps[i].(string)
		if isObject && (word == "items" && d < draft202012 || word == "dependencies" && d.alone()) {
			return true
		}
		switch d.holds(word) {
		case itself:
		case inOrder, byName:
			if i++; i == len(steps) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// library is what the references of one schema may lead to.
type library struct {
	address string
	root    resource
	inside  func() (directory, error)
}

func newLibrary(root resource) (*library, error) {
	address, _, err := root.draft.id(root.contents)
	if err != nil {
		return nil, err
	}
	return &library{address, root, sync.OnceValues(func() (directory, error) { return listing(address, root) })}, nil
}

// resolver follows references from one address.
type resolver struct {
	library *library
	base    string
	through *through // the addresses that the references came through, the last first
	whole   bool     // the library was gone through, which it is once something is not found without
}

type through struct {
	address string
	before  *through
}

// at is the resolver in a part that gives itself an address.
func (r resolver) at(id string) (resolver, error) {
	var err error
	r.base, err = joined(r.base, id)
	return r, err
}

func (r resolver) within(part resource) (resolver, error) {
	id, has, err := part.draft.id(part.contents)
	if !has || err != nil {
		return r, err
	}
	return r.at(id)
}

func (r resolver) to(address string) resolver {
	if r.base != "" && (r.through == nil || address != r.base) {
		r.through = &through{r.base, r.through}
	}
	r.base = address
	return r
}

// resource finds what has an address.
func (r resolver) resource(address string) (resource, resolver, bool, error) {
	if found, known, err := r.known(address); known || r.whole || err != nil {
		return found, r, known, err
	}
	r.whole = true
	found, known, err := r.known(address)
	return found, r, known, err
}

// known finds what has an address in what was gone through so far: the root and the official schemas, or the whole.
func (r resolver) known(address string) (found resource, known bool, err error) {
	if r.whole {
		inside, err := r.library.inside()
		if err != nil {
			return resource{}, false, err
		}
		if found, known = inside.resources[address]; known {
			return found, true, nil
		}
	} else if address == r.library.address {
		return r.library.root, true, nil
	}
	found, known = official().resources[address]
	return found, known, nil
}

// anchor finds what has a name in the resource of an address.
func (r resolver) anchor(address, name string) (anchor, resolver, error) {
	if !r.whole {
		if found, known := official().anchors[place{address, name}]; known {
			return found, r, nil
		}
	}
	inside, err := r.library.inside()
	if err != nil {
		return anchor{}, r, err
	}
	whole := r
	whole.whole = true
	named := func(address string) (anchor, bool) {
		if found, known := inside.anchors[place{address, name}]; known {
			return found, true
		}
		found, known := official().anchors[place{address, name}]
		return found, known
	}
	if found, known := named(address); known {
		return found, whole, nil
	}
	in, known, err := r.known(strings.TrimRight(address, "#"))
	if err != nil {
		return anchor{}, r, err
	}
	if !known {
		return anchor{}, r, unusable("NoSuchResource", "%s", pytext.Repr(address))
	}
	id, has, err := in.draft.id(in.contents)
	if err != nil {
		return anchor{}, r, err
	}
	if has {
		if found, known := named(id); known {
			return found, whole, nil
		}
	}
	if strings.Contains(name, "/") {
		return anchor{}, r, unusable("InvalidAnchor", "%s is not a valid anchor, neither as a plain name anchor nor as a JSON pointer. You may have intended to use '#/%s', as the slash is required *before each segment* of a JSON pointer.", pytext.Repr("#"+name), name)
	}
	return anchor{}, r, unusable("NoSuchAnchor", "%s does not exist within %s", pytext.Repr(name), pytext.ReprOf(in.contents))
}

// lookup is the part that a reference leads to, and the resolver of the references in it.
func (r resolver) lookup(ref any) (any, resolver, error) {
	text, is := ref.(string)
	if !is {
		return nil, r, unusable("AttributeError", "a reference is %s", pytext.ReprOf(ref))
	}
	address, fragment := r.base, ""
	if name, has := strings.CutPrefix(text, "#"); has {
		fragment = name
	} else {
		whole, err := joined(r.base, text)
		if err != nil {
			return nil, r, err
		}
		if address, fragment, err = withoutFragment(whole); err != nil {
			return nil, r, err
		}
	}
	found, from, known, err := r.resource(address)
	if err != nil {
		return nil, r, err
	}
	if !known {
		return nil, r, unusable("Unresolvable", "%s", text)
	}
	if fragment == "" {
		return found.contents, from.to(address), nil
	}
	if strings.HasPrefix(fragment, "/") {
		return found.pointer(fragment, from.to(address))
	}
	named, from, err := from.anchor(address, fragment)
	if err != nil {
		return nil, r, err
	}
	from = from.to(address)
	if named.dynamic {
		return from.outermost(fragment, named.resource)
	}
	return named.contents, from, nil
}

// pointer follows the steps of a JSON pointer, /properties/a, into a resource.
func (r resource) pointer(pointer string, from resolver) (any, resolver, error) {
	contents := r.contents
	var steps []any
	for text := range strings.SplitSeq(pytext.Unquote(pointer[1:]), "/") {
		var step any
		known := false
		switch c := contents.(type) {
		case *pyjson.Object:
			name := strings.ReplaceAll(strings.ReplaceAll(text, "~1", "/"), "~0", "~")
			step, known = name, c.Has(name)
			contents = c.Get(name)
		case []any, string:
			all, err := each(c)
			if err != nil {
				return nil, from, err
			}
			i, err := index(text, len(all))
			if err != nil {
				return nil, from, err
			}
			if step, known = i, i >= 0; known {
				contents = all[i]
			}
		default:
			return nil, from, unusable("TypeError", "%s has no part %s", pytext.ReprOf(contents), text)
		}
		if !known {
			return nil, from, unusable("PointerToNowhere", "%s does not exist within %s", pytext.Repr(pointer), pytext.ReprOf(r.contents))
		}
		if steps = append(steps, step); !r.draft.leads(steps, contents) {
			continue
		}
		id, has, err := r.draft.id(contents)
		if err != nil {
			return nil, from, err
		}
		if !has {
			continue
		}
		if from, err = from.at(id); err != nil {
			return nil, from, err
		}
		steps = nil
	}
	return contents, from, nil
}

// index is the place that a step names in a list of so many, -1 for one that is not there. As to Python, " 1_0 " is a
// number, and -1 the last.
func index(text string, size int) (int, error) {
	digits, minus := strings.CutPrefix(pytext.Strip(text), "-")
	if !minus {
		digits = strings.TrimPrefix(digits, "+")
	}
	place := 0
	for i, r := range digits {
		switch {
		case '0' <= r && r <= '9':
			place = min(place*10+int(r-'0'), size+1)
		case r == '_' && 0 < i && i < len(digits)-1 && digits[i-1] != '_':
		default:
			digits = ""
		}
	}
	if digits == "" {
		return 0, unusable("ValueError", "invalid literal for int() with base 10: %s", pytext.Repr(text))
	}
	if minus && place > 0 {
		place = size - place
	}
	if place < 0 || place >= size {
		return -1, nil
	}
	return place, nil
}

// outermost is the part that a dynamic name leads to: that of the first resource come through that has it too.
func (r resolver) outermost(name string, named resource) (any, resolver, error) {
	for at := r.through; at != nil; at = at.before {
		found, _, err := r.anchor(at.address, name)
		if kindOf(err) == "NoSuchAnchor" {
			continue
		}
		if err != nil {
			return nil, r, err
		}
		if found.dynamic {
			named = found.resource
		}
	}
	from, err := r.within(named)
	return named.contents, from, err
}

// lookupRecursive is where draft 2019-09's one recursive reference leads.
func (r resolver) lookupRecursive() (any, resolver, error) {
	contents, from, err := r.lookup("#")
	if err != nil || !recursive(contents) {
		return contents, from, err
	}
	for at := r.through; at != nil; at = at.before {
		next, further, err := r.lookup(at.address)
		if err != nil {
			return nil, r, err
		}
		if !recursive(next) {
			break
		}
		contents, from = next, further
	}
	return contents, from, nil
}

func recursive(part any) bool {
	o, is := object(part)
	return is && pyjson.Truthy(o.Get("$recursiveAnchor"))
}
