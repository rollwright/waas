# GitLab

WaaS delivers from GitLab CI/CD with the same services file and GitOps repository as from GitHub. Include its template in the service repository's `.gitlab-ci.yml`:

```yaml
include:
  - remote: https://raw.githubusercontent.com/rollwright/waas/v0/gitlab/waas.yml

variables:
  WAAS_GITOPS_REPO: acme/gitops
```

Set `GIT_TOKEN` (reads and pushes the GitOps repository) and `ARTIFACT_REGISTRY` (where images go, `registry/path`) as the project's CI/CD variables, masked. `SLACK_WEBHOOK_URL` turns on the notice, `WAAS_API_URL` (the WaaS UI) or `WAAS_METRICS_URL` (an endpoint of your own) the record, with `WAAS_API_KEY` or the jobs' OIDC token: see [Recording deliveries](notify-metrics.md#recording-deliveries). [`examples/gitlab`](../examples/gitlab/.gitlab-ci.yml) is a complete file.

## How it runs

A push runs two jobs, then a child pipeline:

1. **`waas-plan`** reads the services file (from the GitOps repository, cloned with `waas gitops clone`, or from this one) and runs `waas trigger`: a push its environment's `deliver_on` doesn't take (by default, one that isn't a merged merge request's; see [Which pushes deliver](services-file.md#which-pushes-deliver)) plans offline and delivers nothing, without loading secrets. Otherwise it runs `waas plan`, keeping `plan.json`. Like `terraform plan`, the plan says what each service will do (unchanged, promoted or built) and checks the pushes of those that change. It signs in as the deliveries do: the secrets, then `WAAS_BEFORE_DELIVER`. `WAAS_PLAN_OFFLINE: 'true'` plans from the services file alone. `waas pipeline gitlab` writes the child pipeline from it, with a job for each service that changes.
2. **`waas-deliver`** runs that child pipeline and passes or fails with it.
3. In the child pipeline, **`deliver <name>`**, one job per service, in parallel, loads the secrets, runs `waas deliver --plan plan.json --entry <name>`, then `waas metrics record`. Each keeps its result as an artifact.
4. **`notify`** reads every result and posts one notice: failed when any delivery failed, or left no result. It is sent only when something changed or failed.

A branch no environment takes runs a child pipeline of one job saying so. A re-run stops on an unchanged tag, as on GitHub.

## The delivery job's image

The delivery jobs run in `WAAS_DELIVER_IMAGE` with the `docker:dind` service, which builds the images. The default, `docker:cli`, builds with the Dockerfile alone (`generic` and the like). A `dotnet` or `nx` project's build needs its toolchain in the image: set `WAAS_DELIVER_IMAGE` to one with docker's CLI, git, curl and the SDK.

## Registry login, secrets and signing

- `WAAS_BEFORE_DELIVER` is shell run before each delivery, for what WaaS doesn't do: such as `docker login` to your registry.
- `WAAS_SECRETS` is `waas secrets load`'s source: `--from env` (the default: CI/CD variables), `--from vault --vault-addr … --vault-path … --vault-role …` (signed in with the job's `WAAS_ID_TOKEN`, audience `WAAS_ID_TOKEN_AUDIENCE`), or `--from gcp --gcp-project …`. `WAAS_SECRET_NAMES` are the names loaded.
- Keyless signing uses the job's `SIGSTORE_ID_TOKEN`. The services file's `metadata.signing.keyless` `identity` and `issuer` must be GitLab's (`https://gitlab.com`, or your instance) for a promotion to verify the images it signed.

Every variable is in [the reference](reference/gitlab.md).
