// Package strict decodes YAML and JSON strictly: a field the type doesn't
// declare is refused, every problem at once, each with its line.
package strict

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Unmarshal decodes one YAML or JSON document into out, refusing a
// field out doesn't declare. A *yaml.TypeError lists every unknown field
// and wrong value it found, each with its line.
func Unmarshal(data []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		return err
	}
	var more any
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("more than one document")
		}
		return err
	}
	return nil
}

// Node decodes n into out for an UnmarshalYAML: n.Decode lets unknown
// fields through, so they are found against out's type first. Both come
// back as one *yaml.TypeError, which the decoder adds to the rest and goes
// on, every line as written.
func Node(n *yaml.Node, out any) error {
	problems := unknownFields(n, reflect.TypeOf(out))
	if err := n.Decode(out); err != nil {
		var te *yaml.TypeError
		if !errors.As(err, &te) {
			return err
		}
		problems = append(problems, te.Errors...)
	}
	if len(problems) > 0 {
		return &yaml.TypeError{Errors: problems}
	}
	return nil
}

// unknownFields are the keys of n, and of the objects in it, that t
// doesn't declare, worded as the decoder words them.
func unknownFields(n *yaml.Node, t reflect.Type) []string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var out []string
	switch t.Kind() {
	case reflect.Struct:
		if n.Kind != yaml.MappingNode {
			return nil
		}
		fields := yamlFields(t)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			ft, ok := fields[k.Value]
			if !ok {
				out = append(out, fmt.Sprintf("line %d: field %s not found in type %s", k.Line, k.Value, t))
				continue
			}
			out = append(out, unknownFields(v, ft)...)
		}
	case reflect.Slice, reflect.Map:
		for _, item := range n.Content {
			out = append(out, unknownFields(item, t.Elem())...)
		}
	}
	return out
}

// yamlFields are the fields of struct t by their yaml names, inlined
// structs' included.
func yamlFields(t reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for i := range t.NumField() {
		f := t.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		switch {
		case name == "-":
		case opts == "inline":
			for k, v := range yamlFields(f.Type) {
				out[k] = v
			}
		case name == "":
			out[strings.ToLower(f.Name)] = f.Type
		default:
			out[name] = f.Type
		}
	}
	return out
}

// Problems decodes raw into out with Unmarshal: each problem
// it finds, worded for the file's author.
func Problems(raw []byte, out any) []string {
	err := Unmarshal(raw, out)
	var te *yaml.TypeError
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &te):
		return []string{err.Error()}
	}
	problems := make([]string, 0, len(te.Errors))
	for _, e := range te.Errors {
		problems = append(problems, wordProblem(e))
	}
	return problems
}

var (
	unknownRE  = regexp.MustCompile(`^(line \d+): field (\S+) not found in type .+$`)
	mismatchRE = regexp.MustCompile("^(line \\d+): cannot unmarshal (!!\\w+)(?: `.*`)? into (.+)$")
)

// wordProblem is one of the decoder's problems in the file's terms:
// "line 4: unknown field "region"", "line 7: expected a list, got text".
func wordProblem(e string) string {
	if m := unknownRE.FindStringSubmatch(e); m != nil {
		return fmt.Sprintf("%s: unknown field %q", m[1], m[2])
	}
	if m := mismatchRE.FindStringSubmatch(e); m != nil {
		return fmt.Sprintf("%s: expected %s, got %s", m[1], goKind(m[3]), yamlKind(m[2]))
	}
	return e
}

// yamlKind is a YAML tag in words.
func yamlKind(tag string) string {
	switch tag {
	case "!!map":
		return "an object"
	case "!!seq":
		return "a list"
	case "!!str":
		return "text"
	case "!!int", "!!float":
		return "a number"
	case "!!bool":
		return "true or false"
	}
	return tag
}

// goKind is what a Go type takes, in words.
func goKind(t string) string {
	t = strings.TrimLeft(t, "*")
	switch {
	case strings.HasPrefix(t, "[]"):
		return "a list"
	case t == "string":
		return "text"
	case t == "bool":
		return "true or false"
	}
	return "an object"
}
