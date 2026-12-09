package services

import (
	"fmt"
	"regexp"
	"strings"
)

// DeliverOn is which pushes to an environment's branch deliver: those that
// meet every condition set; with none set, every push.
//
//	"deliver_on": "merged"                     // {"merged": true}, the default
//	"deliver_on": "push"                       // {}: every push
//	"deliver_on": {"merged": true, "message": {"contains": "[deliver]"}}
type DeliverOn struct {
	// Merged: only the commit a merged pull or merge request made.
	Merged bool `json:"merged,omitempty"`
	// Message: only a commit whose message matches.
	Message *MessageRule `json:"message,omitempty"`
}

// MessageRule is what a commit's message must hold: every field set.
type MessageRule struct {
	// Contains is text found anywhere in it.
	Contains string `json:"contains,omitempty"`
	// StartsWith is text it starts with.
	StartsWith string `json:"starts_with,omitempty"`
	// Matches is a regular expression it matches.
	Matches string `json:"matches,omitempty"`
	re      *regexp.Regexp
}

// The deliver_on shorthands.
const (
	// Merged is {"merged": true}.
	Merged = "merged"
	// Push is {}: every push.
	Push = "push"
)

// DefaultDeliverOn is where neither the environment nor the file says:
// merged pull requests only.
var DefaultDeliverOn = DeliverOn{Merged: true}

// defaultDeliverOn is a copy of DefaultDeliverOn, for a caller to keep.
func defaultDeliverOn() *DeliverOn { d := DefaultDeliverOn; return &d }

var _ fmt.Stringer = DeliverOn{}

// String is the rule as a log shows it: push, merged, or its conditions:
// merged, message contains "[deliver]".
func (d DeliverOn) String() string {
	var parts []string
	if d.Merged {
		parts = append(parts, Merged)
	}
	if m := d.Message; m != nil {
		for _, c := range [][2]string{{"contains", m.Contains}, {"starts with", m.StartsWith}, {"matches", m.Matches}} {
			if c[1] != "" {
				parts = append(parts, fmt.Sprintf(`message %s "%s"`, c[0], c[1]))
			}
		}
	}
	if len(parts) == 0 {
		return Push
	}
	return strings.Join(parts, ", ")
}

// Mismatch is the first thing message lacks, "" when it holds all of it.
func (m *MessageRule) Mismatch(message string) string {
	switch {
	case m == nil:
		return ""
	case m.Contains != "" && !strings.Contains(message, m.Contains):
		return fmt.Sprintf(`its message doesn't contain "%s"`, m.Contains)
	case m.StartsWith != "" && !strings.HasPrefix(message, m.StartsWith):
		return fmt.Sprintf(`its message doesn't start with "%s"`, m.StartsWith)
	case m.Matches != "" && !m.regexp().MatchString(message):
		return fmt.Sprintf(`its message doesn't match "%s"`, m.Matches)
	}
	return ""
}

// regexp is Matches compiled; parsing checked it compiles.
func (m *MessageRule) regexp() *regexp.Regexp {
	if m.re == nil {
		m.re = regexp.MustCompile(m.Matches)
	}
	return m.re
}

// parseDeliverOn reads the deliver_on at key of o: a shorthand or an object
// of conditions. nil when unset or unusable (reported).
func parseDeliverOn(o object, key string) *DeliverOn {
	const want = `merged, push or an object of conditions: {"merged": true, "message": {"contains": "…"}}`
	text, obj := o.TextOrObject(key, want)
	if obj == nil {
		switch text {
		case "":
			return nil
		case Merged:
			return &DeliverOn{Merged: true}
		case Push:
			return &DeliverOn{}
		}
		o.add("%s is %q: it must be %s", o.path(key), text, want)
		return nil
	}
	obj.Known("a condition (merged, message)", "merged", "message")
	d := &DeliverOn{Merged: obj.Bool("merged")}
	if m, ok := obj.Object("message", "an object of contains, starts_with and matches"); ok {
		m.Known("a message condition (contains, starts_with, matches)", "contains", "starts_with", "matches")
		r := &MessageRule{Contains: m.Text("contains"), StartsWith: m.Text("starts_with"), Matches: m.Text("matches")}
		if r.Matches != "" {
			re, err := regexp.Compile(r.Matches)
			if err != nil {
				m.add("%s: %v", m.path("matches"), err)
			}
			r.re = re
		}
		if *r == (MessageRule{re: r.re}) {
			m.add("%s needs contains, starts_with or matches", m.At)
		}
		d.Message = r
	}
	return d
}
