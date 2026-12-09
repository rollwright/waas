// Package api is the WaaS UI's API, as paths: what the server serves and
// what clients (waas metrics record) send to.
package api

const (
	// Prefix is every API path's start.
	Prefix = "/api/"
	// Record takes a deployment's record, POSTed: write-only, so it can be
	// exposed without the guard in front of reading.
	Record = Prefix + "record"
	// Deployments lists the recorded deployments.
	Deployments = Prefix + "deployments"
	// Summary is the deployments' counts and rates.
	Summary = Prefix + "summary"
	// Current is what each environment runs now.
	Current = Prefix + "current"
)
