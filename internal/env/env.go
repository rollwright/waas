// Package env names every environment variable WaaS reads as its own
// setting. A flag that one defaults is read through Get, and the flag wins.
//
// The variables a CI sets about its run (GITHUB_*, CI_*) are not here: each
// is read by that CI's file in internal/ci, and nowhere else.
package env

import "os"

// The run, outside a CI WaaS knows (the plain CI); unset, git is asked.
const (
	// Repository is the repository's name, without its owner.
	Repository = "WAAS_REPOSITORY"
	// Slug is the repository's owner/name.
	Slug = "WAAS_SLUG"
	// Branch is the branch the run is for.
	Branch = "WAAS_BRANCH"
	// Commit is the commit the run is for.
	Commit = "WAAS_COMMIT"
	// Run is the run's number.
	Run = "WAAS_RUN"
	// RunID is the CI's id of the run.
	RunID = "WAAS_RUN_ID"
	// RunURL is the run's page.
	RunURL = "WAAS_RUN_URL"
	// Actor is who started the run.
	Actor = "WAAS_ACTOR"
	// CommitMessage is the commit's message.
	CommitMessage = "WAAS_COMMIT_MESSAGE"
)

// The secrets a plan and a delivery read, which the CI puts in their
// environment.
const (
	// ArtifactRegistry is where images go, registry/path: the service's
	// image is <it>/<service>.
	ArtifactRegistry = "ARTIFACT_REGISTRY"
	// GitToken reads and pushes the GitOps repository.
	GitToken = "GIT_TOKEN"
)

// Where WaaS reports, and how it signs in.
const (
	// Output is the dotenv file outputs go to in GitLab, declared as the
	// job's artifacts:reports:dotenv.
	Output = "WAAS_OUTPUT"
	// IDToken is the OIDC token where the CI can't be asked for one: in
	// GitLab an id_tokens entry the job declares, anywhere else set by hand.
	IDToken = "WAAS_ID_TOKEN"
	// GitHubToken reads the repository through GitHub's API: comparing
	// commits for promotion, and asking whether a push merged a pull
	// request.
	GitHubToken = "WAAS_GITHUB_TOKEN"
	// GitLabToken reads the project through GitLab's API, asking whether
	// a push is a merged merge request's; unset, its message is read.
	GitLabToken = "WAAS_GITLAB_TOKEN"
	// GitLabInclude is the file a GitLab child pipeline includes when
	// neither --gitlab-include nor waas.yaml names one: the GitLab
	// template's own deliver.yml.
	GitLabInclude = "WAAS_GITLAB_INCLUDE"
	// Merged, true or false, says whether a push is a merged pull or merge
	// request's, instead of asking the CI.
	Merged = "WAAS_MERGED"
	// PackageToken is the credential for private NuGet sources.
	PackageToken = "WAAS_PACKAGE_TOKEN"
	// APIURL is the WaaS UI deliveries are recorded to (its
	// /api/record). Set it or MetricsURL, not both; neither: none are.
	APIURL = "WAAS_API_URL"
	// MetricsURL is an endpoint of your own deliveries are recorded to,
	// POSTed to as it is.
	MetricsURL = "WAAS_METRICS_URL"
	// MetricsLink is where a recorded delivery can be seen, a template
	// ({service}, {environment}, …): for an endpoint of your own that
	// answers with no link. The WaaS UI needs none.
	MetricsLink = "WAAS_METRICS_LINK"
	// APIKey is the endpoint's key; unset, the CI's OIDC token is sent.
	APIKey = "WAAS_API_KEY"
	// APIAudience is the audience of the OIDC token sent to the endpoint;
	// default: waas-ui.
	APIAudience = "WAAS_API_AUDIENCE"
	// APIIDToken is the OIDC token sent to the endpoint, where the CI
	// can't be asked for one: in GitLab an id_tokens entry whose aud is
	// the endpoint's audience.
	APIIDToken = "WAAS_API_ID_TOKEN"
	// SlackWebhook is the Slack incoming webhook notices go to.
	SlackWebhook = "SLACK_WEBHOOK_URL"
)

// Get is key's value, or def when it is unset or empty.
func Get(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
