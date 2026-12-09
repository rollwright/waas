# The services file

A services file lists what a repository delivers. It lives in the GitOps repository, in `services_dir`, either as the repository's own file (`<repository>.yaml` or `<repository>.json`) or as entries in a shared catalog (`services.yaml` or `services.json`) that many repositories use. It is YAML or JSON, by its extension. Where a path is asked for, the extension may be left off: `services` reads whichever of `services.yaml`, `services.yml` and `services.json` exists, and it is an error for more than one to.

```json
{
  "metadata": {
    "default_environments": ["staging", "production"]
  },
  "repositories": {
    "shop": { "project_type": "nx", "version": { "node": "24.x" } }
  },
  "services": [
    { "repository": "shop", "name": "web", "directory": "apps/web" },
    { "repository": "shop", "name": "admin", "directory": "apps/admin", "environments": ["staging"] }
  ]
}
```

- `name` is what the service delivers as: its image and, with the environment's domain, its key in the GitOps values.
- `environments` lists where it delivers. Without it, an entry delivers to `metadata.default_environments`, or to every environment.
- `repositories` holds a repository's defaults. Each of its entries is laid over them: the entry's own fields win, and objects such as `version` merge key by key.
- Build options can be set per entry or per repository: `project_type`, `service_type`, `version` (`dotnet`, `node`), `directory`, `nx_project`, `dockerfile`, `docker_target`, `promote`, `tests`. Fields WaaS does not read are passed through to the delivery.
- A file can also carry notes for the people who read it. `requires` (the platform services an entry needs), `notes`, and `metadata`'s `description`, `notes` and `maintainer` are all optional and only documentation: WaaS doesn't act on them, and leaving them out changes nothing.

## Tests

`tests` runs a service's tests in its delivery, set per entry or per repository:

```json
"tests": [
  { "name": "unit",  "run": "go test ./..." },
  { "name": "lint",  "run": "make lint", "directory": "src/api", "continue_on_error": true },
  { "name": "smoke", "jig": "test/jig.yaml", "phase": "post_build" }
]
```

- Each test runs a shell command (`run`) or a [jig](https://github.com/intentd/jig) file (`jig`), never both.
- `phase` says when. `pre_build`, the default, runs after checkout, before anything is built. `post_build` runs once the image is built and loaded, before it is pushed: an image whose tests fail is never published. jig loads the image into its cluster (`jig run <file> -s <image>`).
- `jig` and `directory` are paths from the repository's root. A test runs in `directory`, the root when unset. Every path is checked before the first test runs, so a missing `post_build` file fails before the build.
- A failed test fails the delivery, after the phase's other tests have run. With `continue_on_error`, it is reported and the delivery goes on.
- A service's tests are laid over its repository's by `name`: one named like a repository test replaces it; the rest are kept.
- Each test gets `WAAS_TEST`, `WAAS_PHASE`, `WAAS_SERVICE` (the service as it delivers, `<name>-<domain>`) and, after the build, `WAAS_IMAGE`.
- jig is installed when a test uses it: the latest release, or the workflow's `jig_version`. A promoted image is not tested again.

## Environments and branches

`metadata.environments` declares where services deliver, and which branch delivers to each:

```json
"metadata": {
  "environments": [
    { "name": "staging",    "branch": "dev",  "domain": "shop-staging", "build_configuration": "Release" },
    { "name": "production", "branch": "main", "domain": "shop",         "build_configuration": "Release" }
  ]
}
```

- A push to an environment's branch delivers there, as its `deliver_on` allows (below); a push to any other branch delivers nothing.
- `domain` completes each service's values key, `<name>-<domain>` (the name alone when it is empty); `build_configuration` is passed to the build.
- The order is the promotion path: an environment can promote the image the one before it built.
- A repository whose branches differ maps its own in `repositories.<repository>.branches`, an object of branch to environment: `{ "develop": "staging", "main": "production" }`. It replaces the file's branches for that repository; an environment it doesn't map gets nothing from it.

Without `metadata.environments`, or without a services file, there are two: staging on `dev` and production on `main`, each named as its domain and built as `Release`. [`examples`](../examples/) has complete files.

### Which pushes deliver

`deliver_on` says which pushes to an environment's branch deliver: those that meet every condition it sets.

- `merged`: only the commit a merged pull request (or GitLab merge request) made. A direct push to the branch delivers nothing.
- `message`: only a commit whose message `contains` some text, `starts_with` it, or `matches` a regular expression; every one set must hold.

Two shorthands cover the usual cases: `merged` is `{ "merged": true }`, the default, and `push` is `{}`, every push. An environment's own `deliver_on` wins, then `metadata.deliver_on`, then `merged`:

```yaml
metadata:
  deliver_on: merged          # every environment that doesn't say; merged when unset
  environments:
    - name: staging
      branch: dev
      deliver_on: push        # staging takes every push to dev
    - name: production
      branch: main
      deliver_on:             # production: merged pull requests that ask for it
        merged: true
        message:
          contains: "[deliver]"
```

The message is checked first, so a push it rules out never asks the forge. `waas trigger` decides it, first thing in a run, so a push that doesn't deliver stops before any secret is loaded; `waas plan` applies the same rule. Whether a commit is a merged request's is asked of the forge: GitHub's API with the job's token (the caller grants `pull-requests: read`), GitLab's with `WAAS_GITLAB_TOKEN`. Without that, the commit's message is read: GitHub's `Merge pull request #N` and squashed `title (#N)`, GitLab's `See merge request`. `WAAS_MERGED` (`true` or `false`) says so instead, for any other CI.

## Repositories

A repository without a file of its own is looked up in the catalog by its name. One entry delivers as a polyrepo under the entry's `name`; several deliver as a monorepo.

Image signing is set here too: see [Image signing](signing.md).
