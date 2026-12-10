# Examples

## minimal

The smallest setup: a service repository calls WaaS's workflow, and one services file in the GitOps repository says what each repository delivers.

- [`deliver.yml`](minimal/deliver.yml) is the whole workflow a service repository needs: the GitOps repository, and `ghcr.io` to sign in to.
- [`services/services.yaml`](minimal/services/services.yaml) declares two environments (`dev` to staging, `main` to production), defaults for two repositories, three services, and keyless image signing. `shop-api` delivers from `develop` instead of `dev`, and its chart takes `image.repository` and `image.tag`, so WaaS writes both (`values`); `shop-web` keeps the default, the tag alone. [`services/services.json`](minimal/services/services.json) is the same file in JSON; `deliver.yml` names `services.yaml` as the catalog, so the two can sit side by side.

## gitlab

[`.gitlab-ci.yml`](gitlab/.gitlab-ci.yml) delivers `minimal`'s services file from GitLab CI/CD: it includes WaaS's [GitLab template](../gitlab/delivery.yml) and sets the registry sign-in; its [`waas.yaml`](gitlab/waas.yaml) says where the GitOps repository is. The rest is the services file's.

## plain

[`deliver.sh`](plain/deliver.sh) delivers from any other CI, or a laptop, in plain shell: install the CLI, `waas plan` with the services file from the GitOps repository, a `waas deliver --plan` per service, and one `waas notify` for the run.

## acme

Acme runs about twenty services from twelve repositories: a .NET monorepo with three services, an Nx monorepo with eight frontends, and a repository per service for the rest. Every one delivers the same way, and none of them carries delivery logic.

**The GitOps repository owns the workflow.** `acme/gitops` keeps its own copy of WaaS's workflow, [`delivery.yml`](acme/delivery.yml), with the organization's defaults: its GitOps repository, its Argo CD link (`dashboard_url`, one Argo CD application per values file), its secrets, read from Vault into the jobs' environment with Vault's own action, and its sign-in to Google's Artifact Registry with Workload Identity (variables, not secrets). It calls WaaS's actions. Changing how Acme delivers is a change in one place.

**Every service repository has the same few lines.** [`deliver.yml`](acme/deliver.yml) calls `acme/gitops`'s workflow at its `v1` tag and passes no inputs, since the catalog says what the repository delivers. The monorepo and the single-service repositories carry the identical file.

**One catalog describes every service.** [`services/services.json`](acme/services/services.json) lists each service under its repository. Its `requires` and `notes` are optional, for the people reading the file; WaaS doesn't act on them. A repository with one entry delivers as a single service; one with several delivers them all, in parallel. Shared settings sit once under `repositories`: the .NET monorepo's `project` (its SDK version) and the databases it needs, the frontends' Node version. Each entry adds only what differs: its directory, its Nx project, its own environments.

**Branches pick the environment.** A merge into `dev` delivers to staging, built as `Release`; a merge into `main` delivers to production, built as `Production`. Each environment has its own domain, which completes a service's values key (`api-acme-dev`).

**Production reuses staging's image.** When `main` receives the code staging already runs, production gets staging's image, verified and copied, instead of a new build.

**The chart knows the registry.** The image repository is set once in the values, not per service, so Acme uses the default `values`: WaaS writes each service's tag alone, at `services.<name>-<domain>.tag`.

**Every image is signed.** Images are signed with a Cloud KMS key (`metadata.signing.key`): before an image's tag reaches the GitOps repository, and again when it is promoted. A promotion verifies the source image first. Nothing goes to a public transparency log, and a cluster admission policy can check the same key.

`my-gcp-project` stands in for the real project.
