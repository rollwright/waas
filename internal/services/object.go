package services

import (
	"fmt"
	"slices"
)

// object is an object of the services file whose keys WaaS reads itself.
// Each accessor gives a key's value as its type: unset or null, the zero
// value; of another type, the zero value with the problem reported through
// add, naming the key at At.key.
type object struct {
	// At is where the object is, for problems: metadata.signing.
	At  string
	m   map[string]any
	add func(string, ...any)
}

// nop reports nothing: reading what was checked when the file was read.
func nop(string, ...any) {}

// fields reads m, a part of the file checked when it was read: problems
// aren't reported again.
func fields(at string, m map[string]any) object { return object{At: at, m: m, add: nop} }

// objectAt is v as the object at at. Unset or null, ok is false; not an
// object, ok is false and the problem is reported: "<at> must be <want>".
func objectAt(at string, v any, want string, add func(string, ...any)) (o object, ok bool) {
	if add == nil {
		add = nop
	}
	if v == nil {
		return object{}, false
	}
	m, isObj := v.(map[string]any)
	if !isObj {
		add("%s must be %s", at, want)
		return object{}, false
	}
	return object{At: at, m: m, add: add}, true
}

// listAt is v as the list at at. Unset or null, ok is false; not a list,
// ok is false and the problem is reported: "<at> must be <want>".
func listAt(at string, v any, want string, add func(string, ...any)) (list []any, ok bool) {
	if add == nil {
		add = nop
	}
	if v == nil {
		return nil, false
	}
	list, isList := v.([]any)
	if !isList {
		add("%s must be %s", at, want)
	}
	return list, isList
}

// path is where key is: At.key, or key at the file's top.
func (o object) path(key string) string {
	if o.At == "" {
		return key
	}
	return o.At + "." + key
}

// Map is the object as written, for what WaaS passes on without reading
// (a client's own fields).
func (o object) Map() map[string]any { return o.m }

// Has says key is set, and not null.
func (o object) Has(key string) bool { return o.m[key] != nil }

// Raw is key's value as written, for a reader of its own.
func (o object) Raw(key string) any { return o.m[key] }

// Text is the text at key.
func (o object) Text(key string) string {
	v := o.m[key]
	if v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		o.add("%s must be text", o.path(key))
	}
	return s
}

// TextOrObject is the text at key, or the object there (obj non-nil): a
// setting with a shorthand. Neither, both are zero, the problem reported
// ("<At.key> must be <want>").
func (o object) TextOrObject(key, want string) (text string, obj *object) {
	switch v := o.m[key].(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	case map[string]any:
		return "", &object{At: o.path(key), m: v, add: o.add}
	}
	o.add("%s must be %s", o.path(key), want)
	return "", nil
}

// BoolOr is the true or false at key, def when it is unset.
func (o object) BoolOr(key string, def bool) bool {
	if !o.Has(key) {
		return def
	}
	return o.Bool(key)
}

// Bool is the true or false at key.
func (o object) Bool(key string) bool {
	v := o.m[key]
	if v == nil {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		o.add("%s must be true or false", o.path(key))
	}
	return b
}

// Object is the object at key; ok false when unset or not one (reported:
// "<At.key> must be <want>").
func (o object) Object(key, want string) (object, bool) {
	return objectAt(o.path(key), o.m[key], want, o.add)
}

// List is the list at key; ok false when unset or not one (reported:
// "<At.key> must be <want>").
func (o object) List(key, want string) ([]any, bool) {
	return listAt(o.path(key), o.m[key], want, o.add)
}

// Objects are the objects of the list at key, each at At.key[i]; an item
// that isn't one is reported ("<At.key[i]> must be <item>") and left out.
func (o object) Objects(key, want, item string) []object {
	list, _ := o.List(key, want)
	out := make([]object, 0, len(list))
	for i, it := range list {
		if obj, ok := objectAt(fmt.Sprintf("%s[%d]", o.path(key), i), it, item, o.add); ok {
			out = append(out, obj)
		}
	}
	return out
}

// Texts are the texts of the list at key; an item that isn't text is
// reported and left out.
func (o object) Texts(key, want string) []string {
	list, _ := o.List(key, want)
	out := make([]string, 0, len(list))
	for i, it := range list {
		s, ok := it.(string)
		if !ok {
			o.add("%s[%d] must be text", o.path(key), i)
			continue
		}
		out = append(out, s)
	}
	return out
}

// TextMap is the object at key whose every value is text; a value that
// isn't is reported and left out.
func (o object) TextMap(key, want string) map[string]string {
	obj, ok := o.Object(key, want)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(obj.m))
	for _, k := range obj.Keys() {
		if s := obj.Text(k); s != "" {
			out[k] = s
		}
	}
	return out
}

// Keys are its keys, sorted.
func (o object) Keys() []string {
	keys := make([]string, 0, len(o.m))
	for k := range o.m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Known reports each key not in known: "<At.key> is not <what>".
func (o object) Known(what string, known ...string) {
	for _, k := range o.Keys() {
		if !slices.Contains(known, k) {
			o.add("%s is not %s", o.path(k), what)
		}
	}
}
