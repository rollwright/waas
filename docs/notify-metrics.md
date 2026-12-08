# Notices and metrics

## The run's notice

After a run's deploys, WaaS posts one notice to a Slack incoming webhook: the title, the status, a line for each service (what it deployed, unchanged, or failed), who started the run, and links to the commit and the run. It is sent only when a deploy changed something or failed: a re-run that deploys nothing stays quiet.

Each deploy writes how it ended (`waas deploy --result`); `waas notify --results` reads them all. The run fails when any deploy failed, or left no result: GitHub's deploy job fails then, and in GitLab and elsewhere `--expect` names the services that should have reported.

- **GitHub:** the `SLACK_WEBHOOK_URL_DEPLOY` secret. The Terraform workflow posts with `SLACK_WEBHOOK_URL_SCAN` and `SLACK_WEBHOOK_URL_TERRAFORM`.
- **GitLab and elsewhere:** `SLACK_WEBHOOK_URL`.

Without a webhook nothing is posted. `--mention` calls `@channel` (the default in the workflows), `@here`, or a Slack user or group id.

## Metrics and the dashboard

Every deployment is recorded on the WaaS dashboard: its environment, service, status, duration, commit, image tag and workflow run. `waas metrics record` sends the record to `POST <url>/api/deployments` with the key in `X-API-Key`, from `WAAS_API_URL` and `WAAS_API_KEY`; without a URL nothing is sent. The dashboard shows the history and its statistics by environment, service, status and time.
