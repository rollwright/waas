# Developing WaaS

## Repository layout

| Path | Contents |
|---|---|
| `.github/workflows/` | The reusable workflows: `delivery.yml` |
| `workflow-templates/workload/waas/` | The actions: `plan`, `deliver` and `notify`, each a call of the CLI |
| `workflow-templates/shared/` | `setup-waas`, which installs the CLI |
| `gitlab/` | The GitLab CI/CD template: `delivery.yml` (included by clients) and `deliver.yml` (the child pipeline's jobs) |
| `cmd/`, `internal/`, `Makefile` | The `waas` CLI and `waas-ui`, and their build; every decision is in `internal/`, with tests, and `cmd/` only reads flags |
| `e2e/` | The end-to-end test: the `waas` binary plans, delivers, promotes and notifies, as a CI runs it |
| `ui/` | The WaaS UI's frontend (React, Vite), built into `internal/ui/web/dist` and embedded in `waas-ui` |
| `charts/waas-ui/` | The WaaS UI's Helm chart |
| `install.sh`, `hack/release.sh` | Installing the CLI anywhere; making a release |
| `docs/` | `reference/` (the services file, the environment, the outputs), the WaaS UI, and this page |
| `examples/` | A minimal setup, GitLab and plain-shell deliveries, and a real platform's workflow and catalog |
| `assets/` | The logo, `waas.svg` |

## Building and releasing

The `Makefile` runs what CI runs:

| Target | Does |
|---|---|
| `make check` | `gofmt`, `go vet` and the tests: what a pull request must pass |
| `make e2e` | The end-to-end test, against a registry and a GitOps repository of its own; needs git and Docker, and pulls .NET's SDK image; with jig installed, a test runs in a kind cluster too |
| `make build` | `bin/waas` for this machine |
| `make dist` | The release binaries and `checksums.txt`, in `dist/` |
| `make ui` | The UI's frontend, into `internal/ui/web/dist` (needs Node) |
| `make build-ui` | `bin/waas-ui`, its frontend built in |
| `make image-ui` | The `waas-ui` image (`UI_IMAGE`, default `waas-ui:dev`) |
| `make chart-check` | Lints the `waas-ui` chart and renders it with every option on |
| `make run-ui` | Builds the WaaS UI and runs it here, in memory; `SEED=1` adds sample deliveries |
| `make release VERSION=v1.2.3` | The release commit and tag, every reference pinned (below) |

To release, run `make release VERSION=v1.2.3` on an up-to-date `main`, push the tag it prints (`git push origin v1.2.3`), and once the release is published, the major tag (`git push -f origin v1`).

- On `main`, WaaS refers to its own workflows, actions and files at `@main`. `make release` writes a commit off `main` in which every one of those references, and every raw URL of `main` (the GitLab template, `install.sh`), names `v1.2.3`, and tags it. Everything a release runs is that release: pinning `@v1.2.3` pins all of it. The tag is never moved.
- Pushing the tag runs the `Release` workflow, one job per thing it makes: `binaries` (the CLI, its checksums signed with cosign, keyless, the workflow's GitHub identity), `image` (`ghcr.io/rollwright/waas-ui`, signed by digest), `chart` (`oci://ghcr.io/rollwright/charts/waas-ui`, the same version, and `waas-ui.yaml`, the chart rendered for `kubectl apply`), and last `release`, the GitHub Release, so none is published without its image and chart. A job that fails is re-run alone (Re-run failed jobs); each can run again safely.
- `make release` also moves the major tag (`v1`) to the release, locally; push it once the release is published, so `@v1` never points at a release without its CLI. The workflow can't move it: a release commit changes workflow files, which its token may not push.
- `setup-waas` installs the CLI that goes with the ref it runs at: a release's own binary at `@v1.2.3`, the latest release at `@v1`, and at `@main` (or any branch or commit) it builds the CLI from its own checkout, so templates and CLI always match.

To work on the UI's frontend, run `make run-ui SEED=1` and `npm run dev` in `ui/`: Vite serves the frontend and passes `/api` to it. The store's tests run against PostgreSQL when `WAAS_UI_TEST_DATABASE_URL` is set, as CI does.

To add a project type, implement `build.Project` in `internal/build` (its build commands, artifacts, image build arguments and toolchain), return it from `build.New` for that `project.type`, and give its toolchain image and default version in `toolchains`.
