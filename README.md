<div align="center">
  <img src="./assets/waas.svg" alt="WaaS, Workflow as a Service" height="64" />

  <p><strong>Push a branch. Its services ship.</strong></p>

  <p>
    <a href="https://github.com/rollwright/waas/actions/workflows/ci.yml"><img src="https://github.com/rollwright/waas/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/rollwright/waas/releases"><img src="https://img.shields.io/github/v/release/rollwright/waas?label=version" alt="Version" /></a>
    <img src="https://img.shields.io/badge/license-Apache%202.0-blue.svg" alt="License" />
    <img src="https://img.shields.io/badge/GitHub%20Actions-reusable%20workflow-2088FF.svg" alt="A reusable GitHub Actions workflow" />
    <img src="https://img.shields.io/badge/GitLab%20CI-template-FC6D26.svg" alt="A GitLab CI/CD template" />
    <img src="https://img.shields.io/badge/images-signed%20with%20cosign-0D9488.svg" alt="Images signed with cosign" />
  </p>
</div>

A delivery workflow for Kubernetes. Push a branch: WaaS works out which services deploy and to which environment, builds, tests and signs their images, and writes them into your GitOps repository, where a GitOps controller such as Argo CD rolls them out. The same from GitHub Actions, GitLab CI/CD or any other CI.

You need a GitOps repository (the values your charts read), a GitOps controller watching it, and a container registry.

## Use it

**GitHub Actions.** Add a workflow to the service repository ([Start](docs/start.md)):

```yaml
on:
  push:
    branches: [dev, main]   # the branches your environments take

jobs:
  deploy:
    uses: rollwright/waas/.github/workflows/waas.yml@v0
    with:
      project_type: dotnet
    permissions:
      id-token: write
      contents: read
    secrets: inherit
```

**GitLab CI/CD.** Include the template in `.gitlab-ci.yml` ([GitLab](docs/gitlab.md)):

```yaml
include:
  - remote: https://raw.githubusercontent.com/rollwright/waas/v0/gitlab/waas.yml
variables:
  WAAS_GITOPS_REPO: acme/gitops
```

**Anywhere else.** Install the CLI and run the plan's deploys ([Anywhere else](docs/anywhere.md)):

```sh
curl -fsSL https://raw.githubusercontent.com/rollwright/waas/v0/install.sh | sh
waas plan -f services/shop --catalog services/services > plan.json
waas deploy --plan plan.json --entry api --gitops-repo acme/gitops
```

What differs between repositories (which services they have, where each deploys, how each builds and is tested) lives in one services file in the GitOps repository, not in each repository's pipeline.

## Why

Every team that deploys through GitOps ends up writing the same pipeline. Work out the environment from the branch. Build the image. Push it. Clone the GitOps repository, find the right values file, change one tag, commit, retry on a conflict. Each repository gets its own copy, the copies drift, and a fix in one never reaches the others.

WaaS is that pipeline written once. The decisions are made by a tested Go program, [`waas`](docs/reference/cli.md), not by shell in YAML; the GitHub workflow and the GitLab template only call it.

## What WaaS handles

A few of the things WaaS accounts for, so a service repository doesn't have to:

- **The branch decides the environment.** `dev` deploys to staging and `main` to production, unless the services file says otherwise, per file or per repository. A branch no environment takes deploys nothing.
- **One repository, many services.** A monorepo deploys each of its services in parallel; a polyrepo deploys as one. A repository without a services file of its own is looked up in a shared catalog.
- **Re-runs don't redeploy.** A service whose values already hold the tag this run would write is skipped.
- **Production doesn't rebuild what staging built.** When nothing changed between the commit staging's image came from and the one being deployed, the image is promoted, not rebuilt.
- **Nothing untested or unsigned lands.** `post_build` tests (a command, or a [jig](https://github.com/intentd/jig) file against the built image) run before the push; with signing on, an image is signed before its tag is written, and a promotion verifies the source's signature first.
- **Only the image changes.** In the GitOps repository, WaaS writes only the service's image fields, in the one values file that holds it: the tag alone by default, or the repository, the full image or the digest where [`values`](docs/gitops.md#where-the-image-is-written) says. Nothing else in the file is touched.
- **Every problem at once.** `waas validate` reports everything wrong with a services file, not only the first thing. The file can be YAML or JSON.
- **One notice per run.** Slack hears once per run, only when something changed or failed, with a line per service.
- **Every deploy on record.** The [WaaS UI](docs/ui.md) shows what each environment runs and every deploy with its commit, image and run. Pipelines record to it with an API key or, with no key to keep, their CI's OIDC token.

## Docs

[The docs](docs/index.md) cover the services file, the GitOps repository, promotion, image signing, notices and metrics, the WaaS UI, each CI, and the reference: every workflow input, every GitLab variable and every command. [`examples`](examples/) has complete setups. WaaS also has a [Terraform workflow](docs/infrastructure.md): lint, security scans, plan and apply.

## Status

WaaS is before 1.0. Inputs and services-file fields may still change between minor versions; release notes list every breaking change. Pin `@v0` to follow `v0.x.y`, or an exact version.

## License

[Apache 2.0](LICENSE).

## Contributing

WaaS grows by what deployments have taught the hard way. If a push deployed somewhere it shouldn't, or you've written the same workflow step into a second repository, that's a contribution: a fix with a test that shows the case, or a new option.

- Decisions about data (what deploys, where, from which file) belong in the `waas` CLI, in Go, with tests. Actions and templates run the CLI and the tools; they don't decide.
- A new services-file field is documented in [The services file](docs/services-file.md) and checked by `waas validate`.
- `make check` must pass. See [Developing WaaS](docs/develop.md).
