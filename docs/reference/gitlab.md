# GitLab variables

The variables of [`gitlab/waas.yml`](../../gitlab/waas.yml) and [`gitlab/deploy.yml`](../../gitlab/deploy.yml). Set them under `variables:` in `.gitlab-ci.yml`, or as the project's CI/CD variables.

| Variable | Default | Description |
|---|---|---|
| `WAAS_GITOPS_REPO` | required | The GitOps repository: `owner/name` on `WAAS_GITOPS_HOST`, or a git URL |
| `WAAS_GITOPS_HOST` | `$CI_SERVER_HOST` | The host of an `owner/name` repository |
| `WAAS_GIT_REF` | `main` | The GitOps branch |
| `WAAS_GIT_USER` | `oauth2` | The user `GIT_TOKEN` goes with: `oauth2` for GitLab, `x-access-token` for GitHub |
| `WAAS_SERVICES_FROM` | `gitops` | Where the services file is: `gitops`, or `repository` (this one) |
| `WAAS_SERVICES_DIR` | `services` | The services files' directory there |
| `WAAS_SERVICES_CATALOG` | `services` | The catalog, in that directory; the repository's own file is `<project name>` |
| `WAAS_MONOREPO` | `true` | The repository deploys several services |
| `WAAS_PLAN_OFFLINE` | `false` | `true` plans from the services file alone, every service deploying; otherwise the plan reads the GitOps repository and checks the registry, and only what changes deploys |
| `WAAS_SECRETS` | `--from env` | `waas secrets load`'s source and its flags |
| `WAAS_SECRET_NAMES` | `ARTIFACT_REGISTRY,GIT_TOKEN` | The secrets a deploy loads |
| `WAAS_ID_TOKEN_AUDIENCE` | `$CI_SERVER_URL` | The audience of `WAAS_ID_TOKEN`, for a Vault login |
| `WAAS_API_AUDIENCE` | `waas-ui` | The audience of `WAAS_API_ID_TOKEN`, the token a deploy records with when there is no `WAAS_API_KEY` |
| `WAAS_DEPLOY_IMAGE` | `docker:cli` | The deploy jobs' image: docker's CLI and the project's toolchain |
| `WAAS_BEFORE_DEPLOY` | none | Shell run before each deploy, such as a registry login |
| `WAAS_DASHBOARD_URL` | none | A link to the deployment in the GitOps controller; `{environment}` and `{app}` are filled in |
| `WAAS_MENTION` | `@channel` | Who the notice calls: `@channel`, `@here`, a Slack id, or empty |
| `WAAS_IMAGE` | `docker:cli` | The plan and notify jobs' image: `sh`, or `apk` to add curl, git and cosign |
| `WAAS_VERSION` | `latest` | The waas release |
| `WAAS_SOURCE` | `https://raw.githubusercontent.com/rollwright/waas/v0` | Where `install.sh` and `gitlab/deploy.yml` are read: a fork, or a pinned ref |

The secrets, as CI/CD variables or in `WAAS_SECRETS`' source: `GIT_TOKEN`, `ARTIFACT_REGISTRY`, and for the notice and the record `SLACK_WEBHOOK_URL`, `WAAS_API_URL` or `WAAS_METRICS_URL`, and `WAAS_API_KEY` unless the endpoint trusts the jobs' OIDC tokens ([Recording deploys](../notify-metrics.md#recording-deploys)). The record's names are loaded when the source holds them, and never missing.
