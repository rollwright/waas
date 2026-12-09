<div align="center">
  <img src="./assets/waas.svg" alt="WaaS, Workflow as a Service" height="64" />

  <p><strong>Push a branch. Its services ship.</strong></p>

  <p>
    <a href="https://github.com/rollwright/waas/actions/workflows/ci.yml"><img src="https://github.com/rollwright/waas/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/rollwright/waas/releases"><img src="https://img.shields.io/github/v/release/rollwright/waas?label=version" alt="Version" /></a>
    <img src="https://img.shields.io/badge/license-Apache%202.0-blue.svg" alt="License" />
  </p>
</div>

WaaS is delivery for Kubernetes, driven by data. Which services a repository has, where each one delivers and how it's built and tested is written down once, in a services file in your GitOps repository. Every repository runs the same few lines of pipeline, and WaaS reads the file to know what to do.

It does it in two steps, and a third if you want it:

<p align="center">
  <img src="./assets/flow.svg" alt="Plan, then Deliver, then optionally Report" width="720" />
</p>

- **Plan.** `waas plan` reads the services file and the branch you pushed: `dev` goes to staging, `main` to production, unless the file says otherwise. Like `terraform plan`, it shows what will happen before it does: for each service, the image it runs now and whether it's built, promoted or unchanged. It also checks the registry and the GitOps repository take pushes, so a missing permission fails here, before anything delivers.
- **Deliver.** `waas deliver` takes one entry: builds the image, runs its tests, pushes and signs it, then writes its tag into the service's values file in the GitOps repository. Argo CD or Flux rolls it out from there.
- **Report.** `waas notify` posts one message for the whole run, and `waas metrics record` sends a record of each delivery to the [WaaS UI](docs/ui.md), or to a system of your own.

Nothing in a service repository decides any of that. To add a service, add an entry to the file; to change how every service delivers, change WaaS once.

## The services file

```yaml
metadata:
  environments:
    - { name: staging, branch: dev, domain: shop-staging }
    - { name: production, branch: main, domain: shop }

repositories:
  shop-api: { project_type: dotnet, version: { dotnet: "9.0.x" } }

services:
  - repository: shop-api
    name: api
    directory: src/Api
```

Push `shop-api`'s `dev` branch, and `api` is built and its tag written to `api-shop-staging` in the GitOps repository. [The services file](docs/services-file.md) has the rest: monorepos, tests, environments, where the image is written.

## Use it

**GitHub Actions.** One workflow in the service repository ([Start](docs/start.md)):

```yaml
on:
  push:
    branches: [dev, main]

jobs:
  deliver:
    uses: rollwright/waas/.github/workflows/waas.yml@v0
    with:
      project_type: dotnet
    permissions:
      id-token: write
      contents: read
      pull-requests: read
    secrets: inherit
```

**Many repositories?** Keep one copy of the workflow in your GitOps repository, with your organization's defaults, and have every service repository call it with nothing to say. The catalog knows what each one delivers, so the file is the same everywhere:

```yaml
on:
  push:
    branches: [dev, main]

jobs:
  deliver:
    uses: acme/gitops/.github/workflows/waas.yml@v1
    permissions:
      id-token: write
      contents: read
      pull-requests: read
    secrets: inherit
```

[`examples/acme`](examples/acme/) is a complete setup: the GitOps repository's workflow, the catalog for twelve repositories, and this caller.

**GitLab CI/CD.** Include the template ([GitLab](docs/gitlab.md)):

```yaml
include:
  - remote: https://raw.githubusercontent.com/rollwright/waas/v0/gitlab/waas.yml
variables:
  WAAS_GITOPS_REPO: acme/gitops
```

**Anywhere else.** It's one CLI ([Anywhere else](docs/anywhere.md)):

```sh
curl -fsSL https://raw.githubusercontent.com/rollwright/waas/v0/install.sh | sh
waas plan -f services/shop --catalog services/services --gitops-repo acme/gitops > plan.json
waas deliver --plan plan.json --entry api --gitops-repo acme/gitops
```

You need a GitOps repository, a GitOps controller watching it, and a container registry.

## On your machine

The pipelines only call `waas`, so you can run the same steps yourself:

```console
waas validate -f services/services        # everything wrong with the file, at once
waas plan --branch dev -f services/shop --gitops-dir ../gitops   # what a push to dev would change
waas plan --branch dev -f services/shop --offline                # the same from the file alone
waas deliver --plan plan.json --entry api --gitops-dir ../gitops   # against a local checkout
```

## Why not something you already have?

**Your own pipeline.** Every team that delivers through GitOps writes it: pick the environment from the branch, build, push, clone the GitOps repository, change one tag, retry on a conflict. Then each repository gets a copy, and the copies drift. WaaS is that pipeline written once, as a tested Go program instead of shell in YAML.

**An image updater** (Argo CD Image Updater, Flux's image automation). They watch a registry and write new tags back. They don't build or test the image, don't know which branch goes where, and can't tell production to take the image staging already runs instead of building a new one. WaaS does all of that before the tag is written.

**A delivery platform.** WaaS adds no service to run (the [UI](docs/ui.md) is optional) and owns nothing but the image fields it writes. Your charts, your controller and your registry stay yours.

## What WaaS won't do

- **Roll out.** Argo CD or Flux does that; WaaS writes the tag they read.
- **Validate your pull requests.** That's each repository's own CI.
- **Touch the rest of your values.** Only the service's image fields change, in the one file that holds them.

## Docs

[The docs](docs/index.md) walk through the services file, the GitOps repository, promotion, signing, notices and the WaaS UI, each CI, and the reference: every input, variable and command. [`examples`](examples/) has complete setups. For Terraform, see [Terraform Flow](https://github.com/rollwright/terraform-flow).

WaaS is before 1.0: inputs and fields may still change between minor versions, and the release notes list every breaking change. Pin `@v0`, or an exact version.

## Contributing

WaaS grows from what deliveries taught the hard way. If a push delivered somewhere it shouldn't, or you've written the same pipeline step into a second repository, that's a contribution: a fix with a test that shows the case, or a new option. Decisions belong in the `waas` CLI, in Go, with tests; the workflows only call it. See [Developing WaaS](docs/develop.md).

## License

[Apache 2.0](LICENSE).
