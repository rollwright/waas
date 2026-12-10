package services

import (
	"encoding/json"
	"fmt"
)

// Entry is one service as the file declares it: a map, so that the fields a
// client adds (service_type, dockerfile and the like) reach its workflow as
// written. What WaaS reads and writes itself goes through the methods here.
type Entry map[string]any
type Entries []Entry

// Name is what the service delivers as.
func (e Entry) Name() string { return e.Text("name") }

// Repository is the repository the service is built from, "" when unset.
func (e Entry) Repository() string { return e.Text("repository") }

// Text is the text field key, "" when it isn't set or isn't text.
func (e Entry) Text(key string) string { return e.fields().Text(key) }

// Promotes says the service may promote from the environment before: true
// unless it sets "promote": false.
func (e Entry) Promotes() bool { return e.fields().BoolOr("promote", true) }

// fields reads the entry's fields, checked when the file was read.
func (e Entry) fields() object { return fields("service", e) }

// What a plan adds to each entry.
const (
	fieldDeliveryName = "delivery_name"
	fieldFromName     = "delivery_name_from"
	fieldGitOps       = "gitops"
	fieldGitOpsFrom   = "gitops_from"
	fieldAction       = "action"
	fieldCurrent      = "current"
	fieldNext         = "next"
	fieldReason       = "reason"
	fieldPreflight    = "preflight"
)

// DeliveryName is the service's values key and image name in the plan's
// environment (Key), "" before planning.
func (e Entry) DeliveryName() string { return e.Text(fieldDeliveryName) }

// DeliveryNameFrom is its delivery name in the environment promoted from, ""
// when the plan promotes from none.
func (e Entry) DeliveryNameFrom() string { return e.Text(fieldFromName) }

// GitOps is where the service's image is written in the plan's environment.
func (e Entry) GitOps() (Target, error) { return targetOf(e[fieldGitOps]) }

// GitOpsFrom is where it is read in the environment promoted from.
func (e Entry) GitOpsFrom() (Target, error) { return targetOf(e[fieldGitOpsFrom]) }

// Change is what an online plan found a service will do.
type Change struct {
	// Action is Unchanged, Promote or Build.
	Action string `json:"action"`
	// Current is what its values hold now, as written; "" for nothing.
	Current string `json:"current"`
	// Next is what they will hold.
	Next string `json:"next"`
	// Reason is why it promotes, or why it doesn't when it could.
	Reason string `json:"reason,omitempty"`
}

var _ fmt.Stringer = Change{}

// String is the change as a log shows it: build: <current> → <next>.
func (c Change) String() string {
	now := c.Current
	if now == "" {
		now = "nothing"
	}
	if c.Action == Unchanged {
		return Unchanged + ": " + now
	}
	return c.Action + ": " + now + " → " + c.Next
}

// Change is what an online plan wrote; the zero Change for an offline one.
func (e Entry) Change() Change {
	return Change{Action: e.Text(fieldAction), Current: e.Text(fieldCurrent), Next: e.Text(fieldNext), Reason: e.Text(fieldReason)}
}

// SetChange records what the service will do.
func (e Entry) SetChange(c Change) {
	e[fieldAction], e[fieldCurrent], e[fieldNext] = c.Action, c.Current, c.Next
	if c.Reason != "" {
		e[fieldReason] = c.Reason
	}
}

// Preflighted says the plan checked the service's pushes.
func (e Entry) Preflighted() bool { return e.fields().Bool(fieldPreflight) }

// SetPreflighted records that the plan checked them.
func (e Entry) SetPreflighted() { e[fieldPreflight] = true }

// targetOf is a target as PlanPush sets it, or read back from JSON (a plan
// file): either way, through its JSON.
func targetOf(v any) (Target, error) {
	var t Target
	raw, err := json.Marshal(v)
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(raw, &t); err != nil || t.Path == "" {
		return t, fmt.Errorf("%s is not a target", raw)
	}
	return t, nil
}
