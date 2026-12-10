// Package services reads a services file, JSON or YAML: the services a repository delivers,
// each with the environments it delivers to and its build options, and a
// repository's defaults under its entries.
//
//	{
//	  "metadata": { "default_environments": ["staging", "production"] },
//	  "repositories": { "shop": { "project": { "type": "nx", "version": "22" } } },
//	  "services": [ { "repository": "shop", "name": "web", "environments": ["staging"] } ]
//	}
//
// The file is read strictly: a field it doesn't declare is refused. A
// team's own fields go under "extra", on an entry, a repository or the
// metadata; an entry's is carried into the plan as written, over its
// repository's key by key, and WaaS never reads it.
//
// The same file in YAML (.yaml or .yml):
//
//	metadata:
//	  default_environments: [staging, production]
//	repositories:
//	  shop: { project: { type: nx, version: "22" } }
//	services:
//	  - { repository: shop, name: web, environments: [staging] }
package services

import (
	"errors"
	"os"
)

// DefaultEnvironments are the environments an entry delivers to when neither
// it nor the file's metadata.default_environments says.
var DefaultEnvironments = []string{"staging", "production"}

// File is a services file.
type File struct {
	Path string
	// Services are the entries, in file order.
	Services Entries
	// Repositories are each repository's defaults, fields as an entry has.
	Repositories map[string]Entry
	// DefaultEnvironments is metadata.default_environments, or
	// DefaultEnvironments when the file has none.
	DefaultEnvironments []string
	// Environments are metadata.environments: where the file's repositories
	// deliver, and from which branch. Empty: the caller's defaults apply.
	Environments Environments
	// Signing is metadata.signing: how images are signed; nil, not at all.
	Signing *Signing
	// DeliverOn is metadata.deliver_on, which pushes deliver to an
	// environment that doesn't say: DefaultDeliverOn when unset.
	DeliverOn *DeliverOn
}

// Invalid is a services file that can't be used, with every reason.
type Invalid struct {
	Path     string
	Problems []string
}

func (e *Invalid) Error() string {
	msg := e.Path + " is not a valid services file:"
	for _, p := range e.Problems {
		msg += "\n  - " + p
	}
	return msg
}

// IsNotExist reports whether err says the file is not there.
func IsNotExist(err error) bool { return errors.Is(err, os.ErrNotExist) }

// Names are the entries' names, in file order.
func (f *File) Names() []string {
	out := make([]string, 0, len(f.Services))
	for _, e := range f.Services {
		out = append(out, e.Name())
	}
	return out
}

// WithDefaults returns e over its repository's defaults: e's own fields win,
// and fields that are objects on both sides (such as "project") merge key by
// key. The repository's "branches" and "values" say where it delivers, not
// how a service builds, and are left out. "tests" merge by name (TestsOf),
// each with its phase filled in.
func (f *File) WithDefaults(e Entry) Entry {
	d := f.Repositories[e.Repository()]
	_, hasBranches := d["branches"]
	_, hasValues := d["values"]
	if hasBranches || hasValues {
		trimmed := make(map[string]any, len(d))
		for k, v := range d {
			if k != "branches" && k != "values" {
				trimmed[k] = v
			}
		}
		d = trimmed
	}
	out := Entry(merge(d, e))
	if tests := mergeTests(TestsOf(d), TestsOf(e)); len(tests) > 0 {
		out["tests"] = testsValue(tests)
	}
	return out
}

// EnvironmentsOf are the environments e delivers to: its own, else the file's
// defaults.
func (f *File) EnvironmentsOf(e Entry) []string {
	if o := e.fields(); o.Has("environments") {
		return o.Texts("environments", "")
	}
	return f.DefaultEnvironments
}

// merge returns over laid on base: keys of both, over's value winning unless
// both are objects, which merge the same way.
func merge(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		b, bObj := out[k].(map[string]any)
		o, oObj := v.(map[string]any)
		if bObj && oObj {
			out[k] = merge(b, o)
			continue
		}
		out[k] = v
	}
	return out
}
