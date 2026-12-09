# Notices and metrics

## The run's notice

After a run's deploys, WaaS posts one notice to a Slack incoming webhook: the title, the status, a line for each service (what it deployed, unchanged, or failed), who started the run, and links to the commit and the run. It is sent only when a deploy changed something or failed: a re-run that deploys nothing stays quiet.

Each deploy writes how it ended (`waas deploy --result`); `waas notify --results` reads them all. The run fails when any deploy failed, or left no result: GitHub's deploy job fails then, and in GitLab and elsewhere `--expect` names the services that should have reported.

- **GitHub:** the `SLACK_WEBHOOK_URL_DEPLOY` secret. The Terraform workflow posts with `SLACK_WEBHOOK_URL_SCAN` and `SLACK_WEBHOOK_URL_TERRAFORM`.
- **GitLab and elsewhere:** `SLACK_WEBHOOK_URL`.

Without a webhook nothing is posted. `--mention` calls `@channel` (the default in the workflows), `@here`, or a Slack user or group id.

## Recording deploys

After each service's deploy, `waas metrics record` POSTs a record of it as JSON. Where it goes is up to you, one or the other:

- **The [WaaS UI](ui.md):** set `WAAS_API_URL` to its address; the record goes to `<url>/api/record`.
- **A system of your own:** set `WAAS_METRICS_URL` to the endpoint, and the record goes there as it is. You don't need to run the WaaS UI to have the data.

With neither set nothing is sent; with both, nothing is sent either, and the step says why. It signs in as `Authorization: Bearer`: with `WAAS_API_KEY` when set, else with the CI's OIDC token for `WAAS_API_AUDIENCE` (default `waas-ui`; your endpoint checks it like the [WaaS UI does](ui.md#oidc-tokens)). Any answer but a `2xx` is logged; a record that fails never fails the deploy.

### Where to see it

A recorded deploy's link goes in the run's summary (GitHub's step summary; the job's log in GitLab and elsewhere), beside the GitOps controller's:

- **The WaaS UI:** its page for the service in that environment. Nothing to set.
- **Your own endpoint:** the `url` it answers with, as JSON (`{"url": "https://…"}`). If it answers with none, set `WAAS_METRICS_LINK` to a template, such as `https://grafana.example/d/deploys?var-service={service}&var-env={environment}`. It's filled from the record: `{service}`, `{environment}`, `{status}`, `{image_tag}`, `{commit}` and `{run_id}`, each escaped for a URL.

A template, when set, is used even when the endpoint answers with a link.

### The record

```json
{
  "environment": "staging",
  "service": "api-shop-staging",
  "service_type": "backend",
  "status": "success",
  "outcome": "built",
  "duration_seconds": 95,
  "timestamp": "2026-12-08T09:30:00.000001",
  "commit_hash": "0bf6e22",
  "commit_author": "dev",
  "commit_message": "Fix the basket total",
  "run_url": "https://github.com/acme/shop-api/actions/runs/77",
  "image_tag": "build-12-sha-0bf6e22",
  "run_id": "77",
  "triggered_by": "dev"
}
```

- `status` is `success` or `failure`; `outcome` is what the deploy did, `built`, `promoted` or `unchanged`, and is left out when it failed before deciding.
- `service` is what it deployed as, `<name>-<domain>`; `timestamp` is when it was recorded, UTC with no zone.
- `run_url` and `run_id` are the CI run's page and id, whichever CI it was.
