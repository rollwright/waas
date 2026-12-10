<div align="center">
  <img src="./assets/waas.svg" alt="WaaS, Workflow as a Service" height="64" />

  <p><strong>Get it to GitOps and leave it there.</strong></p>

  <p>
    <a href="https://github.com/rollwright/waas/actions/workflows/ci.yml"><img src="https://github.com/rollwright/waas/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/rollwright/waas/releases"><img src="https://img.shields.io/github/v/release/rollwright/waas?label=version" alt="Version" /></a>
    <img src="https://img.shields.io/badge/license-Apache%202.0-blue.svg" alt="License" />
  </p>
</div>

Every organisation eventually builds the same delivery machinery: build the software, test and sign the image, update GitOps. **WaaS** is that machinery, written once and driven by policy.

A service's repository doesn't own its delivery: the platform does. The repository only authorises the platform to deliver it. The platform team owns the rest: the services catalog, WaaS's settings, the rules for which pushes deliver.

It all runs in your CI, where the code lives: no servers to run, no access to your cluster. **WaaS** gets it to GitOps and leaves it there, for Argo CD or Flux to roll out.

## Plan, deliver, notify

WaaS is one program, the `waas` CLI, and delivering is two commands, or three:

```console
waas plan --services-from gitops --gitops-repo acme/gitops -o plan.json
waas deliver --plan plan.json --service api --gitops-repo acme/gitops --result results/api.json
waas notify --results results                                     # optional
```

<p align="center">
  <img src="./assets/flow.svg" alt="Plan, then Deliver, then optionally Notify" width="720" />
</p>

- **Plan.** `waas plan` checks the services file, then reads which environment the pushed branch delivers to, and whether that environment's `deliver_on` takes this push (by default, only a merged pull or merge request's). Like `terraform plan`, it shows what will happen before it does: for each service, the image it runs now and whether it is **unchanged** (its values hold this run's image already), **promoted** (the environment before runs an image of this commit) or **built**. It checks that the registry and the GitOps repository take the pushes, so a missing permission fails here, before anything delivers.
- **Deliver.** `waas deliver` carries out one entry of the plan; your CI runs one per service, in parallel. It promotes the environment before's image when it was built from the same code and its signature verifies. Otherwise it runs the `pre_build` tests, builds the project in its toolchain's image (nothing is installed on the runner), builds the image, runs the `post_build` tests on it, pushes and signs it. Then it writes the image into the service's values file in the GitOps repository: only those fields, comments and formatting kept, retried when someone else pushed first. If the GitOps repository changed since the plan, so the plan no longer holds, it fails instead of guessing. When you've set where deliveries are recorded, it records itself there.
- **Notify.** `waas notify` posts one Slack notice for the whole run, a line per service, when something changed or failed. Without a webhook it does nothing.

A plan is a decision. A delivery carries it out. The GitOps commit is the result. The GitHub workflow, the GitLab template and a shell loop all run these same commands; your CI only decides when.

## A service's repository authorises

Every service repository has the same workflow, calling those commands. It says when the platform is called and what it may do on the repository's behalf, and nothing about how delivery works:

```yaml
on:
  push:
    branches: [dev, main]

jobs:
  deliver:
    uses: acme/gitops/.github/workflows/delivery.yml@v1
    permissions:
      id-token: write
      contents: read
      pull-requests: read
    secrets: inherit
```

Merge a pull request, and its services ship. The developer doesn't need to know where they go, how the image is built, signed or promoted, or where in the GitOps repository its tag lives.

## The platform says the rest, once

Two files in the GitOps repository decide all of that. The services file says what each repository delivers, and how:

```yaml
metadata:
  environments:
    - { name: staging, branch: dev, domain: shop-staging, deliver_on: push }
    - { name: production, branch: main, domain: shop }

repositories:
  shop-api: { project: { type: dotnet, version: "9.0.x" } }

services:
  - repository: shop-api
    name: api
    directory: src/Api
```

Push to `shop-api`'s `dev` branch, and `api` is built and its tag written to `api-shop-staging` in the GitOps repository. Merge a pull request into `main`, and production takes the image staging built from the same code rather than building again. To add a service, add an entry; to change how every service delivers, change the file once. [The services file reference](docs/reference/services-file.md) has every field.

`waas.yaml` says how WaaS runs: where the services file is, where images go, how deliveries run. Each field stands for a flag, so every repository's workflow passes nothing:

```yaml
services: { dir: services, catalog: services }
registry: europe-docker.pkg.dev/acme/images
deliver:
  dashboard_url: https://argocd.acme.dev/applications/argocd/{app}-{environment}
```

A repository can keep a `waas.yaml` of its own, laid over the platform's: where the GitOps repository is, whether it delivers one service. `waas plan` and `waas deliver` read what they need from it (`-f` names another), and a flag given wins over both. [The `waas.yaml` reference](docs/reference/waas-file.md) has every field.

## Why not something you already have?

**Your own pipeline.** Every team that delivers through GitOps writes it: pick the environment from the branch, build, push, clone the GitOps repository, change one tag, retry on a conflict. Then each repository gets a copy, and the copies drift. WaaS is that pipeline written once, as a tested Go program instead of shell in YAML.

**An image updater** (Argo CD Image Updater, Flux's image automation). They watch a registry and write new tags back. They don't build or test the image, don't know which branch goes where, and can't tell production to take the image staging already runs instead of building a new one. WaaS does all of that before the tag is written.

**A delivery platform.** WaaS adds no service to run (the [UI](docs/ui.md) is optional) and owns nothing but the image fields it writes. Your charts, your controller and your registry stay yours.

## Quick start

You need a GitOps repository, a GitOps controller watching it, and a container registry.

**1. Write the services file** in the GitOps repository, at `services/services.yaml`: the environments, and what each repository delivers ([the reference](docs/reference/services-file.md); [`examples`](examples/) has complete files). At the repository's root, `waas.yaml` says where it is: `services: { dir: services, catalog: services }`.

**2. Give the service repository two secrets:** `GIT_TOKEN`, a token that reads and pushes the GitOps repository, and `ARTIFACT_REGISTRY`, where images go (`ghcr.io/acme`). Kept in Vault or a cloud's secret manager, your CI reads them into the job's environment: see [the environment reference](docs/reference/environment.md#secrets).

**3. Add the workflow** to the service repository:

```yaml
on:
  push:
    branches: [dev, main]

jobs:
  deliver:
    uses: rollwright/waas/.github/workflows/delivery.yml@v0
    with:
      gitops_repo: acme/gitops       # or the repository's waas.yaml: gitops: { repo: acme/gitops }
      services_from: gitops
      registry: ghcr.io              # docker signs in here with the job's token
    permissions:
      id-token: write                # keyless signing, the WaaS UI
      contents: read
      packages: write                # ghcr.io
      pull-requests: read            # deliver_on: merged asks which pull request a push merged
    secrets: inherit
```

Merge a pull request into `dev`. The run's summary shows the plan, each delivery and the GitOps commit.

**Many repositories?** Keep a copy of the workflow in your GitOps repository, with your organization's defaults and its own registry sign-in, and have every service repository call it, as at the top. [`examples/acme`](examples/acme/) is a complete setup: the copy, signing in to Google's Artifact Registry and reading its secrets from Vault, the catalog for twelve repositories, and the caller.

**GitLab CI/CD.** Include the template, and say where the GitOps repository is in the project's `waas.yaml`:

```yaml
# .gitlab-ci.yml
include:
  - remote: https://raw.githubusercontent.com/rollwright/waas/v0/gitlab/delivery.yml
```

```yaml
# waas.yaml
gitops: { repo: acme/gitops }
services: { from: gitops }
```

A push runs `waas-plan`, then a child pipeline with a `deliver <name>` job per service that changes and one `notify`. [`examples/gitlab`](examples/gitlab/) is a complete project; every variable is in [the environment reference](docs/reference/environment.md#gitlab-variables).

**Anywhere else.** It's one CLI, so any CI or a laptop delivers the same way ([`examples/plain`](examples/plain/deliver.sh)):

```sh
curl -fsSL https://raw.githubusercontent.com/rollwright/waas/v0/install.sh | sh
waas plan --services-from gitops --gitops-repo acme/gitops --output plan.json
for service in $(jq -r '.services[] | select(.action != "unchanged") | .name' plan.json); do
  waas deliver --plan plan.json --service "$service" --gitops-repo acme/gitops --result "results/$service.json"
done
waas notify --results results
```

## Signing in

WaaS uses Docker's sign-in and nothing else: `docker login`, or a credential helper, before `waas` runs. The plan's push check uses exactly the credentials the delivery pushes with. Each platform signs in its own way: `docker/login-action` with the job's token for `ghcr.io` (the workflow's `registry` input), `google-github-actions/auth` with `token_format: access_token` then `docker/login-action` for Google's Artifact Registry ([`examples/acme`](examples/acme/delivery.yml)), `WAAS_REGISTRY_LOGIN` in GitLab, with `expand: false` ([`examples/gitlab`](examples/gitlab/.gitlab-ci.yml)).

## `waas validate`

```console
waas validate --services-file services/services
```

Checks a services file, and `waas.yaml` (`-f`, else the working directory's), and lists everything wrong with them at once. `plan` and `deliver` check what they read too.

## `waas plan`

```console
waas plan [-f waas.yaml] [--gitops-repo OWNER/NAME] [-o plan.json]
```

Every flag but the run's (`--branch`, `--offline`) can be a field of `waas.yaml` instead ([the reference](docs/reference/waas-file.md)).

| Flag | Default | What it is |
|---|---|---|
| `-f` | the working directory's | WaaS's settings: a `waas.yaml`, or a directory holding one |
| `--services-file` | the repository's name | the repository's own services file, YAML or JSON, the extension optional |
| `--catalog` | none | the shared file a repository without its own is looked up in, by its name |
| `--services-from` | `repository` | where those files are: `repository` (this one) or `gitops` (the GitOps repository, cloned once with `$GIT_TOKEN`) |
| `--services-dir` | none | the directory `--services-file` and `--catalog` are in, there: relative to the GitOps repository's root, or from this repository a path of any kind |
| `--gitops-repo` | | the GitOps repository: `owner/name` on `--gitops-host`, or a git URL; `--gitops-dir` is a checkout instead |
| `--registry` | `$ARTIFACT_REGISTRY` | where images go, `registry/path` |
| `--branch` | the CI's | the branch pushed |
| `--offline` | | plan from the services file alone: no GitOps repository, registry or credentials; every service delivers |
| `--monorepo=false`, `--service` | | the repository delivers one service, by that name: its entry, or without a services file its name alone |
| `-o`, `--output` | stdout | write the plan to this file, for `deliver --plan` |
| `--gitlab-pipeline` | | also write a GitLab child pipeline for the plan to this file |

It prints the plan as JSON, or writes it to `--output`, and, in a CI, sets outputs such as `deliver`, `environment` and `matrix` (the services that change) and writes the summary. [Outputs](docs/reference/outputs.md) lists every one.

## `waas deliver`

```console
waas deliver [-f waas.yaml] --plan plan.json --service NAME [--result FILE]
```

| Flag | Default | What it is |
|---|---|---|
| `--plan`, `--service` | | the plan file and the service's name in it: everything about the service comes from there, a flag given winning |
| `--gitops-repo` | | the GitOps repository, as for `plan`; or `--gitops-dir`. The plan carries the GitOps repository's `waas.yaml` |
| `--result` | | write how the delivery ended to this file, for `notify` |
| `--promote` | `true` | `false` always builds |
| `--github-packages`, `--nuget-source` | | the restore and the image build read GitHub Packages with `$WAAS_PACKAGE_TOKEN` |
| `--dashboard-url` | | a link to the delivery in the GitOps controller, for the summary; `{environment}` and `{app}` are filled in |

It outputs `outcome` (`unchanged`, `promoted` or `built`) and `status`, among [others](docs/reference/outputs.md#waas-deliver). Recording a delivery is the environment's to set: `WAAS_API_URL` (the [WaaS UI](docs/ui.md)) or `WAAS_METRICS_URL` (an endpoint of your own) ([Recording deliveries](docs/reference/environment.md#recording-deliveries)). A record that fails never fails the delivery.

## `waas notify`

```console
waas notify --results DIR [--expect SERVICES]
```

Reads every result in `DIR` and posts one notice to `$SLACK_WEBHOOK_URL`, only when something changed or failed. Without a webhook it posts nothing.

| Flag | Default | What it is |
|---|---|---|
| `--results` | | the directory of `deliver --result` files: one notice for the whole run |
| `--status` | | the delivery jobs' own result: `failure` fails the run whatever the results say |
| `--expect` | | the services that deliver: one without a result failed, for a CI that can't say a job failed |
| `--always` | `false` | notify even when nothing changed and nothing failed |
| `--mention` | | who the notice calls: `@channel`, `@here`, or a Slack user or group id |
| `--webhook` | `$SLACK_WEBHOOK_URL` | the Slack incoming webhook |
| `--kind`, `--title` | | the notice's title; without `--results`, `--status`, `--service` and `--environment` say what it is about |

## What WaaS won't do

- **Roll out.** Argo CD or Flux does that; WaaS writes the tag they read.
- **Validate your pull requests.** That's each repository's own CI.
- **Touch the rest of your values.** Only the service's image fields change, in the one file that holds them.
- **Sign in for you.** Your platform signs in to its registry, as it checks out code.
- **Run your releases.** Approvals, schedules, rollbacks and health checks belong to your forge, your controller and your cluster. WaaS stays narrow: it delivers to GitOps and stops.

## The CLI on your machine

The pipelines only call `waas`, so you can run the same steps yourself:

```console
waas validate --services-file services/services                                  # everything wrong with the file, at once
waas plan --branch main --merged=false --services-file services/shop --offline   # would a direct push to main deliver?
waas plan --branch dev --services-file services/shop --gitops-dir ../gitops      # what a push to dev would change
waas deliver --plan plan.json --service api --gitops-dir ../gitops                # against a local checkout
```

Install it with `curl -fsSL https://raw.githubusercontent.com/rollwright/waas/v0/install.sh | sh` (verified; it needs curl and cosign), or download it from the [releases](https://github.com/rollwright/waas/releases).

WaaS is before 1.0: fields and flags may still change between minor versions, and the release notes list every breaking change. Pin `@v0`, or an exact version.

## Contributing

WaaS grows from what deliveries taught the hard way. If a push delivered somewhere it shouldn't, or you've written the same pipeline step into a second repository, that's a contribution: a fix with a test that shows the case, or a new option. Decisions belong in the `waas` CLI, in Go, with tests; the workflows only call it. See [Developing WaaS](docs/develop.md).

## License

[Apache 2.0](LICENSE).
