# The waas CLI

The work on data (reading the services file, deciding what a repository delivers, routing a branch) is a Go program in [`cmd/waas`](../../cmd/waas), not shell:

```bash
waas validate -f services
waas matrix -f services/shop --catalog services/services --repository shop
waas trigger -f services/shop --catalog services/services --repository shop --branch main
waas plan -f services/shop --catalog services/services --repository shop --branch dev
waas test --phase pre_build -f services/shop --service web
waas build --type nx --nx-project web --environment staging
waas image build reg.example/p/web:build-12-sha-0bf6e22 --type nx --nx-project web --tests "$TESTS"
waas deliver --service web-staging --environment staging --gitops-repo acme/gitops --type nx --nx-project web
waas deliver --plan plan.json --entry web --gitops-repo acme/gitops
waas pipeline gitlab --plan plan.json --include https://raw.githubusercontent.com/rollwright/waas/v0/gitlab/deliver.yml
```

- `validate` checks a services file and reports every problem.
- `trigger` says whether a push delivers, before anything costly: the environment its branch takes and that environment's `deliver_on` (`merged`, the default, `push`, or conditions on merging and the commit's message; see [Which pushes deliver](../services-file.md#which-pushes-deliver)). Whether the commit is a merged request's is asked of GitHub (`$WAAS_GITHUB_TOKEN`) or GitLab (`$WAAS_GITLAB_TOKEN`), else read from its message; `--merged` (`$WAAS_MERGED`) says so instead. It outputs `deliver`, `environment` and `trigger`, why.
- `plan` is what a push delivers: the environment its branch takes (name, domain, build configuration), the services there, and the environment it can promote from, from the services file. Online (the default), it then works like `terraform plan`. It reads the GitOps repository (`--gitops-repo` or `--gitops-dir`) and the commits, and gives each service its `action` (`unchanged`, `promote` or `build`) with its `current` and `next` image. It checks the pushes of those that change (`--registry`, `$ARTIFACT_REGISTRY`) and marks them `preflight`. The matrix holds only what changes, and `deliver` is false when nothing does, or when the environment's `deliver_on` doesn't take the push (as `trigger`). `--offline` uses the services file alone.
- `matrix` prints what a repository delivers in every environment.
- `gitops` clones the GitOps repository (`clone`, signed in with `$GIT_TOKEN` in a header, never the URL), and finds, reads and writes a service's image in the GitOps repository (see [How it is written](../gitops.md#how-it-is-written)).
- `promote decide` says whether an environment takes the image the one before it runs (see [Promotion](../promotion.md)).
- `deliver` delivers one service start to finish, in the order above (`--preflight=false`, set from a checked plan entry, skips the push check; `--planned`, an online plan's entry, makes it do what the plan decided and fail when the plan is stale); each step is also its own command. It clones the GitOps repository (`--gitops-repo`, with `$GIT_TOKEN`) or uses a checkout (`--gitops-dir`), so it runs the same in any CI or against a local GitOps repository. `--plan` and `--entry` take everything about the service from a plan file (`waas plan`'s output), a flag given winning: any CI delivers a plan one `waas deliver --plan … --entry <name>` per service. `--result` writes how it ended to a file, for `notify` and `metrics record`.
- `build` builds a service's project by its type; the toolchain (.NET, Node) is the CI's to install. A failed build's error lines go to the summary.
- `image` is everything done to an image: `build`ing and pushing it (with `post_build` tests, pushed only once they pass), its `digest`, whether it `exists`, `copy`ing it, the right to push to a repository (`check-push`, pushing nothing), and `sign`ing it by digest and `verify`ing its signature, with a key or keyless (see [Image signing](../signing.md)).
- `secrets load` loads a delivery's secrets `--from` the environment, Vault or Google's Secret Manager, and fails listing every `--name` missing; the `--optional` ones (by default where the record goes, and its key) are loaded when they're there; in GitHub Actions they become the next steps' environment, masked but the `--visible` addresses (`WAAS_API_URL`, `WAAS_METRICS_URL`, `WAAS_METRICS_LINK`), elsewhere `export` lines to `eval`.
- `metrics record` records one service's delivery with the [WaaS UI](../ui.md) (`--url`, `$WAAS_API_URL`) or an endpoint of your own, as it is (`--metrics-url`, `$WAAS_METRICS_URL`), one or the other ([Recording deliveries](../notify-metrics.md#recording-deliveries)), signed in with the key `$WAAS_API_KEY` or, without one, an OIDC token: `$WAAS_API_ID_TOKEN`, or one the CI issues for `--audience` (`$WAAS_API_AUDIENCE`, default `waas-ui`). Who started the run, the commit's message and the run's link come from the CI. Where the delivery can be seen goes in the run's summary: `--link` (`$WAAS_METRICS_LINK`), a template, else the endpoint's answer, else the WaaS UI's page ([Where to see it](../notify-metrics.md#where-to-see-it)).
- `notify` posts how a run went to a Slack incoming webhook (`$SLACK_WEBHOOK_URL`): the title of its `--kind`, `--status`, who started it, and links to the commit and the run. With `--results`, the files `deliver --result` wrote for each service, it posts once for the whole run, and only when something changed or failed; `--expect` names the services that deliver, so one without a result counts as failed. See [Notices and metrics](../notify-metrics.md).
- `pipeline gitlab` writes a GitLab child pipeline for a plan: a job per service and one notice (see [GitLab](../gitlab.md)).
- `preflight` checks, before a build, that its image can be pushed (`--registry`) and its tag written (`--gitops-dir`); every failure is listed.
- `test` runs a service's tests for one phase (see [Tests](../services-file.md#tests)): from the services file, or from a plan entry's `tests` with `--tests`. `--image` is the image a `post_build` test checks.

Each reads the run (repository, branch, commit) from the CI it runs in, and reports there:

- **GitHub Actions**, detected from `GITHUB_ACTIONS`: the run from `GITHUB_*`, and each command sets the step's outputs and summary.
- **GitLab CI/CD**, detected from `GITLAB_CI`: the run from `CI_PROJECT_NAME`, `CI_PROJECT_PATH`, `CI_COMMIT_REF_NAME`, `CI_COMMIT_SHA` and `CI_PIPELINE_IID`. GitLab has no step outputs, so they are written as a dotenv report to the file `WAAS_OUTPUT` names, each as `WAAS_<NAME>` (`no-changes` is `WAAS_NO_CHANGES`); declare the file as the job's `artifacts:reports:dotenv` and later jobs read the values as variables. The OIDC token, for a Vault login, is `WAAS_ID_TOKEN`: declare it as an `id_tokens` entry. The summary is printed to stderr.
- **Plain**, anywhere else, a laptop or another CI: the run from `WAAS_REPOSITORY`, `WAAS_BRANCH`, `WAAS_COMMIT` and `WAAS_RUN` (and for notices and records `WAAS_ACTOR`, `WAAS_COMMIT_MESSAGE`, `WAAS_RUN_ID` and `WAAS_RUN_URL`), and what is unset from git (the repository is the checkout's directory name). There are no outputs; the summary is printed to stderr. An OIDC token, for a Vault login, is `WAAS_ID_TOKEN`.

`--ci github`, `--ci gitlab` or `--ci plain` overrides the detection. Flags such as `--repository` and `--branch` override the CI.

Registry commands sign in with what Docker has (`docker login`, credential helpers) and, for Google's registries, Google's application default credentials; nothing is configured in WaaS.

Each release publishes the CLI's binaries for Linux and macOS (amd64, arm64) with signed checksums. [`install.sh`](../../install.sh) installs it anywhere, verified (it needs curl and cosign): `curl -fsSL https://raw.githubusercontent.com/rollwright/waas/v0/install.sh | sh`, with `WAAS_VERSION`, `WAAS_INSTALL_DIR` and `WAAS_REPOSITORY` to change what and where. The actions get it through [`setup-waas`](../../workflow-templates/shared/setup-waas), which runs `install.sh` for the runner: it downloads the binary, verifies the checksums' signature (made by this repository's release workflow, at a version tag) and the binary, and puts `waas` on `PATH`. By default it installs the CLI that goes with its own ref: the release's own at `@v1.2.3`, the latest at `@v1`, and built from its checkout at a branch such as `@main`; `version` picks another. To use it in your own workflow:

```yaml
- uses: rollwright/waas/workflow-templates/shared/setup-waas@v0
- run: waas validate -f services/services
```
