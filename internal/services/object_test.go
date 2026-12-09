package services

import (
	"fmt"
	"reflect"
	"testing"
)

func TestObject(t *testing.T) {
	var problems []string
	o := object{At: "metadata", add: func(f string, a ...any) { problems = append(problems, fmt.Sprintf(f, a...)) }, m: map[string]any{
		"text": "a", "number": 1, "flag": false, "on": "sometimes", "list": []any{"x", 2},
		"map": map[string]any{"dev": "staging", "main": 3}, "null": nil,
	}}
	if o.Text("text") != "a" || o.Text("number") != "" || o.Text("null") != "" || o.Text("unset") != "" {
		t.Error("Text")
	}
	if o.BoolOr("flag", true) || !o.BoolOr("unset", true) {
		t.Error("BoolOr")
	}
	if text, obj := o.TextOrObject("text", "x"); text != "a" || obj != nil {
		t.Error("TextOrObject: text")
	}
	if _, obj := o.TextOrObject("map", "x"); obj == nil || obj.At != "metadata.map" {
		t.Error("TextOrObject: object")
	}
	o.TextOrObject("number", "text or an object")
	if got := o.Texts("list", "a list"); !reflect.DeepEqual(got, []string{"x"}) {
		t.Errorf("Texts = %v", got)
	}
	if got := o.TextMap("map", "an object"); !reflect.DeepEqual(got, map[string]string{"dev": "staging"}) {
		t.Errorf("TextMap = %v", got)
	}
	o.Known("a setting", "text", "number", "flag", "on", "list", "map")
	want := []string{
		"metadata.number must be text",
		"metadata.number must be text or an object",
		"metadata.list[1] must be text",
		"metadata.map.main must be text",
		"metadata.null is not a setting",
	}
	if !reflect.DeepEqual(problems, want) {
		t.Errorf("problems:\n got %q\nwant %q", problems, want)
	}
}
