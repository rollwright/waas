# waas.yaml

`waas.yaml` is WaaS's own configuration: where the GitOps repository and the services file are, where images go, and how deliveries and notices run. [The services file](services-file.md) says what your repositories deliver and how they're built. `waas.yaml` says how WaaS runs.

```yaml
gitops:
  repo: acme/gitops
services:
  dir: services
  catalog: services
registry: europe-docker.pkg.dev/acme/images
deliver:
  dashboard_url: https://argocd.acme.dev/applications/argocd/{app}-{environment}
```

It is YAML or JSON (`waas.yaml`, `waas.yml` or `waas.json`; more than one of them in a directory is an error), and it is read strictly: a field this page doesn't list is refused, with the line it's on.

## Where it is read

Each field stands for a flag of `plan`, `deliver` or `notify`, and fills that flag when it isn't given, as jig's own file does: `waas plan` and `waas deliver` read what they need from it, and a flag overrides it when you want to. In order, the first that says wins:

1. **The flag.** A flag given empty (`--services-dir ''`) counts as not given, so a CI can pass every setting it has, set or not.
2. **The repository's `waas.yaml`:** the one `-f` names (the file, or a directory holding one), else the one in the working directory. Paths in it are from its own directory.
3. **The GitOps repository's `waas.yaml`,** at its root: the platform's settings, once, for every repository delivering through it. `plan` reads it when it checks the GitOps repository out, and the plan carries it to `deliver --plan`.
4. **The environment** (`$ARTIFACT_REGISTRY` for `registry`), then the flag's default.

The GitOps repository's file can't set what is needed to read it, or what is read without it: `repository`, `plan`, `gitops.repo`, `gitops.host`, `gitops.ref` and `gitops.user`, `services.from`, and `notify`. Set them in the repository's file, or with their flags; the workflows' inputs pass them.

## Fields

| Field | Flag | Default | What it is |
|---|---|---|---|
| `repository.name` | `--repository` | the CI's | the repository delivering, as the catalog names it |
| `repository.monorepo` | `--monorepo` | `true` | `false`: the repository delivers one service, `repository.service` |
| `repository.service` | `--service` | the repository's name | the service a polyrepo delivers as |
| `plan` | `plan --output`, `deliver --plan` | stdout | the plan's file: `plan` writes it, `deliver` reads it |
| `gitlab.pipeline` | `--gitlab-pipeline` | | in GitLab CI/CD, the child pipeline `plan` writes |
| `gitlab.include` | `--gitlab-include` | `$WAAS_GITLAB_INCLUDE` | the files it includes, defining `.waas-deliver` and `.waas-notify`: URLs, or GitLab include entries as JSON |
| `gitops.repo` | `--gitops-repo` | | the GitOps repository: owner/name, or a git URL or path |
| `gitops.host` | `--gitops-host` | `$CI_SERVER_HOST` in GitLab CI/CD, else `github.com` | the host of an owner/name `repo` |
| `gitops.ref` | `--git-ref` | `main` | its branch |
| `gitops.user` | `--git-user` | `oauth2` in GitLab CI/CD, else `x-access-token` | the user `$GIT_TOKEN` goes with |
| `gitops.author.name`, `.email` | `--author-name`, `--author-email` | `waas`, `waas@users.noreply.github.com` | who a delivery's commit is by |
| `gitops.attempts` | `--attempts` | `3` | how many times a delivery tries its push |
| `services.from` | `--services-from` | `repository` | where the services file is: `repository` (this one) or `gitops` |
| `services.dir` | `--services-dir` | the root | its directory there |
| `services.file` | `--services-file` | the repository's name | the repository's own services file |
| `services.catalog` | `--catalog` | none | the catalog a repository without its own file is looked up in |
| `registry` | `--registry` | `$ARTIFACT_REGISTRY` | where images go, registry/path |
| `deliver.promote` | `--promote` | `true` | `false` always builds, never promotes |
| `deliver.compare` | `--compare` | `github` in GitHub Actions, else `git` | how commits are compared for promotion |
| `deliver.dashboard_url` | `--dashboard-url` | | a link to the delivery, `{environment}` and `{app}` filled in |
| `deliver.packages.github` | `--github-packages` | `false` | builds read GitHub Packages with `$WAAS_PACKAGE_TOKEN` |
| `deliver.packages.nuget_sources` | `--nuget-source` | | the `nuget.config` sources given those credentials |
| `deliver.packages.user` | `--package-user` | `github` | the user for them |
| `notify.mention` | `--mention` | | who a notice calls: `@channel`, `@here`, or a Slack id |
| `notify.always` | `--always` | `false` | notify even when nothing changed and nothing failed |

What changes run to run (the branch, the commit, the tag, which planned service `deliver` runs, `--result`) stays a flag. Secrets are never in the file: WaaS reads them from its environment, as [the environment reference](environment.md) lists.
