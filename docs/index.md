# WaaS docs

Read these in order; each is a few minutes.

| | |
| --- | --- |
| [Architecture](architecture.md) | Plan, Deploy and Report, and where the CI fits |
| [Start: GitHub Actions](start.md) | The workflow, its secrets, how a deployment runs |
| [The services file](services-file.md) | What a repository deploys, where, and how it is built and tested |
| [The GitOps repository](gitops.md) | Where each image is written, and how |
| [Promotion](promotion.md) | Production takes staging's image instead of building again |
| [Image signing](signing.md) | Signed before it lands, verified before it is promoted |
| [Notices and metrics](notify-metrics.md) | One Slack notice per run, a record per deploy, to the WaaS UI or your own system |
| [The WaaS UI](ui.md) | What each environment runs, and every deploy |
| [GitLab](gitlab.md) | The same deploys from GitLab CI/CD |
| [Anywhere else](anywhere.md) | Any CI, or a laptop, with the CLI |
| [Infrastructure](infrastructure.md) | The Terraform workflow |

## Reference

| | |
| --- | --- |
| [Workflow inputs](reference/inputs.md) | Every input of the GitHub workflow |
| [GitLab variables](reference/gitlab.md) | Every variable of the GitLab template |
| [The waas CLI](reference/cli.md) | Every command, and how it reads each CI |

[Developing WaaS](develop.md) is for working on WaaS itself. Back to the [README](../README.md).
