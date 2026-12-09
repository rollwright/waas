# Start: GitHub Actions

## Add the workflow

Add a workflow to the service repository:

```yaml
name: Deliver

on:
  push:
    branches: [dev, main]   # the branches your environments take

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

A delivery needs `ARTIFACT_REGISTRY`, `GIT_TOKEN`, `GKE_PROJECT`, `WORKLOAD_SA_EMAIL` and `WORKLOAD_IDENTITY_PROVIDER`. To [record its deliveries](notify-metrics.md#recording-deliveries), add `WAAS_API_URL` (the [WaaS UI](ui.md)) or `WAAS_METRICS_URL` (an endpoint of your own), and `WAAS_API_KEY` unless the endpoint trusts the workflow's OIDC token; these are read when they're there. Keep them where suits you:

- **Repository or organization secrets** of those names, passed with `secrets: inherit`. No secret store needed.
- **Vault:** the secrets `VAULT_ADDR`, `VAULT_ROLE` and `VAULT_SECRET_PATH` instead. WaaS logs in with the workflow's OIDC token (`id-token: write`) and reads the names as keys of that secret, KV 1 or 2.
- **Google's Secret Manager:** a secret of each name, read with the job's Google credentials (`gcp_project` on `deliver`).

A needed name that isn't there fails the delivery at its first step, listing every one missing. Values are masked in the log, but the addresses `WAAS_API_URL`, `WAAS_METRICS_URL` and `WAAS_METRICS_LINK`, so the link to a recorded delivery reads in full. Outside GitHub Actions, `eval "$(waas secrets load --from vault …)"` exports them in the shell.

An organization can also keep its own copy of `waas.yml` in its GitOps repository, with its own defaults, and have its service repositories call that. The copy uses WaaS's actions as they are.

Reference a release: `@v0` follows the latest `v0.x.y`, or pin an exact version such as `@v0.1.0`. [Releases](https://github.com/rollwright/waas/releases) lists them.

Every input is in [the reference](reference/inputs.md). Delivering from GitLab or elsewhere: [GitLab](gitlab.md), [anywhere else](anywhere.md).

## How a delivery runs

[The architecture](architecture.md) shows how a delivery flows, whichever CI runs it.

The workload workflow, [`.github/workflows/waas.yml`](../.github/workflows/waas.yml), runs in three stages; its branch decides the environment, and the environment's `deliver_on` which pushes deliver: by default a merged pull request's ([Which pushes deliver](services-file.md#which-pushes-deliver)). Pull request rules are the repository's own (GitHub's rulesets and branch protection): WaaS delivers.

1. **Plan.** [`plan`](../workflow-templates/workload/waas/plan) runs `waas trigger` first, which stops a push the environment doesn't take before any secret is loaded, then `waas plan`: it reads the services file, finds the environment the branch delivers to (from the file's `metadata.environments`, by default `dev` to staging and `main` to production), and gives that environment's name, domain and build configuration and the services that deliver there. A branch no environment takes delivers nothing. Then, like `terraform plan`, it reads the GitOps repository and says what each service will do: unchanged, promoted or built. The run's summary shows each one's image now and next. It checks the pushes of those that change (the registry and the GitOps repository) and passes only those on to deliver. The `dry-run` input stops there; `offline` plans from the file alone.
2. **Deliver** each service, in parallel, with [`deliver`](../workflow-templates/workload/waas/deliver), which loads its secrets (`waas secrets load`: Vault, Google's Secret Manager or the job's environment) and runs `waas deliver`:
   - does what the plan decided (its `planned` input), and stops when the plan is stale: the values or the environment before changed since it was made;
   - promotes the image the environment before runs, when it was built from the code being delivered (see [Promotion](promotion.md));
   - stops when the values already hold the tag this run would write, as on a re-run;
   - checks, pushing nothing, that the registry accepts the image and the GitOps repository accepts the tag, so a build that can't land fails before it starts; skipped when the plan checked it;
   - runs the `pre_build` tests, then builds the project for its type: `dotnet` restores `<directory>/<directory>.csproj`, `nx` runs `nx build` and checks its artifacts, and any other type leaves it to the Dockerfile;
   - builds the image (buildx, or docker where buildx isn't there) with the type's build arguments, runs the `post_build` tests on it, and pushes it only when they pass;
   - signs it when the services file asks, then writes it (its tag, or the fields [`values`](gitops.md#where-the-image-is-written) names) to the service's values file in the GitOps repository;
   - records the delivery with the [WaaS UI](ui.md) (`waas metrics record`), and keeps how the delivery ended for the run's notice.

   The action calls `waas deliver` twice: first with `--until decide`, which promotes or stops on an unchanged tag with no toolchain set up; only when a build is needed does it set up .NET, Node or jig and run it again.
3. **Notify.** Posts one notice for the run to Slack (`waas notify --results`), from every service's result: a line for each, failed when any delivery failed. It is sent only when a delivery changed something or failed.
