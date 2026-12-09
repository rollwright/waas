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

const (
	// Me is who reads: the signed-in user, or, unsigned, the providers to
	// sign in with.
	Me = Prefix + "me"
	// Auth is every sign-in path's start.
	Auth = "/auth/"
	// SignIn + a provider's name starts signing in with it; ?to= is a path
	// to return to.
	SignIn = Auth + "login/"
	// Callback + a provider's name is where it sends people back to.
	Callback = Auth + "callback/"
	// SignOut ends the session, POSTed.
	SignOut = Auth + "logout"
)
