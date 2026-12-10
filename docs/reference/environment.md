# The environment

What `waas` reads from its environment, and how each caller sets it: the [GitHub workflow's inputs](#github-workflow-inputs) and the [GitLab template's variables](#gitlab-variables).

## Secrets

| Name | Needed by | What it is |
|---|---|---|
| `GIT_TOKEN` | `plan`, `deliver` | reads and pushes the GitOps repository; sent in a header, never the URL |
| `ARTIFACT_REGISTRY` | `plan`, `deliver` | where images go, `registry/path`: a service's image is `<it>/<name>-<domain>` |
| `WAAS_API_URL` or `WAAS_METRICS_URL` | `deliver`, when set | where deliveries are recorded ([Recording deliveries](#recording-deliveries)) |
| `WAAS_API_KEY` | `deliver`, when set | the endpoint's key; without it, the CI's OIDC token |
| `WAAS_METRICS_LINK` | `deliver`, when set | where a recorded delivery can be seen, a template |
| `SLACK_WEBHOOK_URL` | `notify` | the Slack incoming webhook; without it nothing is posted |

`waas` reads them from its environment, and nowhere else: wherever you keep them, your CI puts them there. GitHub Actions passes repository or organization secrets (`secrets: inherit`), or reads a store with its action (`hashicorp/vault-action`, `google-github-actions/get-secretmanager-secrets`, and the like), which also masks them. GitLab has CI/CD variables, masked, and its own secrets integration. `waas` never logs a value.

Signing in to the registry is the caller's, before `waas` runs: `waas` uses Docker's config and its credential helpers, nothing else.

## The run

`waas` reads the run from the CI it runs in. `--ci github|gitlab|plain` overrides the detection; flags such as `--repository` and `--branch` override the CI.

- **GitHub Actions**, detected from `GITHUB_ACTIONS`: the run from `GITHUB_*`. Each command sets the step's outputs and summary.
- **GitLab CI/CD**, detected from `GITLAB_CI`: the run from `CI_PROJECT_NAME`, `CI_PROJECT_PATH`, `CI_COMMIT_REF_NAME`, `CI_COMMIT_SHA` and `CI_PIPELINE_IID`. Outputs go to the dotenv file `WAAS_OUTPUT` names, as `WAAS_<NAME>`. The job's OIDC token is `WAAS_ID_TOKEN`, an `id_tokens` entry. The summary goes to stderr.
- **Plain**, anywhere else: `WAAS_REPOSITORY`, `WAAS_BRANCH`, `WAAS_COMMIT` and `WAAS_RUN`, and for the notice and the record `WAAS_ACTOR`, `WAAS_COMMIT_MESSAGE`, `WAAS_RUN_ID` and `WAAS_RUN_URL`; what is unset comes from git. The OIDC token is `WAAS_ID_TOKEN`.

| Name | What it is |
|---|---|
| `WAAS_GITHUB_TOKEN` | GitHub's API: whether a push merged a pull request, and comparing commits for promotion |
| `WAAS_GITLAB_TOKEN` | GitLab's API: whether a push merged a merge request |
| `WAAS_MERGED` | `true` or `false`: whether the push is a merged request's, instead of asking |
| `WAAS_PACKAGE_TOKEN` | GitHub Packages, with `deliver --github-packages` |
| `SIGSTORE_ID_TOKEN` | keyless signing's identity outside GitHub Actions |

The image tag is `build-<run>-sha-<commit>`; without a run number, give `--tag`.

## Recording deliveries

Each delivery that changed something or failed POSTs a record of itself as JSON, to one of:

- **The [WaaS UI](../ui.md):** `WAAS_API_URL`, its address; the record goes to `<url>/api/record`.
- **A system of your own:** `WAAS_METRICS_URL`, the endpoint, as it is. You don't need the WaaS UI to have the data.

With neither nothing is sent; with both, nothing is sent either, and the log says why. It signs in as `Authorization: Bearer`: `WAAS_API_KEY` when set, else `WAAS_API_ID_TOKEN`, else the CI's OIDC token for `WAAS_API_AUDIENCE` (default `waas-ui`). A record that fails is logged and never fails the delivery.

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

`status` is `success` or `failure`; `outcome` is `built`, `promoted` or `unchanged`, left out when it failed before deciding. `timestamp` is UTC with no zone.

The recorded delivery's link goes in the run's summary: the WaaS UI's page for it; or the `url` your endpoint answers with (`{"url": "https://…"}`); or `WAAS_METRICS_LINK`, a template filled from the record (`{service}`, `{environment}`, `{status}`, `{image_tag}`, `{commit}`, `{run_id}`), which wins when set.

## GitHub workflow inputs

The inputs of [`.github/workflows/delivery.yml`](../../.github/workflows/delivery.yml). Its secrets come with `secrets: inherit`: those above, and `REGISTRY_PASSWORD`. What WaaS does is [`waas.yaml`](waas-file.md)'s: the repository's and the GitOps repository's. The inputs left empty are that file's, else the CLI's defaults. A build reading GitHub Packages gets the job's token: grant `packages: read`.

| Input | Default | What it is |
|---|---|---|
| `file` | the repository's, at its root | WaaS's settings: a `waas.yaml`, or a directory holding one |
| `gitops_repo` | `waas.yaml`'s | the GitOps repository, `owner/name` or a git URL |
| `services_from` | `waas.yaml`'s, else `repository` | where the services file is: `gitops` or `repository` |
| `registry` | none | the registry host docker signs in to, as `registry_username` (the actor) with `REGISTRY_PASSWORD`, else the job's token |
| `offline` | `false` | plan from the services file alone, every service delivering |
| `dry-run` | `false` | plan, and deliver nothing |
| `jig_version` | latest | the jig release for `jig` tests |

The workflow runs `plan`, a `deliver` job per service that changes (each in the GitHub environment the plan names), then `notify`. Its jobs use the actions in [`workflow-templates/workload/waas`](../../workflow-templates/workload/waas): `plan`, `deliver` and `notify`, each a call of the CLI, for a copy of the workflow of your own. `setup-waas` installs the CLI that goes with its ref: a release's own at `@v1.2.3`, the latest at `@v1`, built from its checkout at a branch.

## GitLab variables

The variables of [`gitlab/delivery.yml`](../../gitlab/delivery.yml) and [`gitlab/deliver.yml`](../../gitlab/deliver.yml). They are how the jobs run; what WaaS does is [`waas.yaml`](waas-file.md)'s, at the project's root (`gitops.repo`, `services.from`) and the GitOps repository's. Set them under `variables:` in `.gitlab-ci.yml`, or as the project's CI/CD variables; the secrets above are CI/CD variables, masked. On GitLab, the GitOps host is `$CI_SERVER_HOST` and its user `oauth2`, unless `waas.yaml` says otherwise.

| Variable | Default | What it is |
|---|---|---|
| `WAAS_GITLAB_INCLUDE` | the template's `gitlab/deliver.yml` | the file the child pipeline includes, defining `.waas-deliver` and `.waas-notify`, unless `waas.yaml`'s `gitlab.include` names others |
| `WAAS_REGISTRY_LOGIN` | none | shell run before the plan and each delivery: the registry sign-in. Set it with `expand: false`, so each job expands it itself; the deliveries' copy is otherwise expanded in the trigger job, which has no `CI_JOB_TOKEN` ([`examples/gitlab`](../../examples/gitlab/.gitlab-ci.yml)) |
| `WAAS_ID_TOKEN_AUDIENCE` | `$CI_SERVER_URL` | the audience of `WAAS_ID_TOKEN`, the job's OIDC token |
| `WAAS_API_AUDIENCE` | `waas-ui` | the audience of `WAAS_API_ID_TOKEN`, for a record without `WAAS_API_KEY` |
| `WAAS_DELIVER_IMAGE` | `docker:cli` | the delivery jobs' image; projects build in their toolchain's image on the `docker:dind` service |
| `WAAS_IMAGE` | `docker:cli` | the plan and notify jobs' image: `sh`, or `apk` to add curl, git and cosign |
| `WAAS_VERSION` | `latest` | the waas release |
| `WAAS_SOURCE` | `https://raw.githubusercontent.com/rollwright/waas/v0` | where `install.sh` and `gitlab/deliver.yml` are read: a fork, or a pinned ref |
