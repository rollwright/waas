# The GitOps repository

By default, each environment's values are in `environment/<environment>/`, as YAML files with a `services` map. A service's image tag is `services.<name>-<domain>.tag` (`services.<name>.tag` in an environment without a domain), in exactly one file of its environment. WaaS changes only that field: the chart knows the image's repository.

## Where the image is written

`values` says where else to write, and what. Set it on an environment (`metadata.environments[].values`), a repository (`repositories.<repository>.values`) or a service entry; each is laid over the one before, and over the default:

```yaml
values:
  path: environment/{environment}   # a values file, or a directory with exactly one file holding the service
  key: services.{name}-{domain}     # the service's dotted path in that file; {name}-{domain} is the name alone without a domain
  image:
    tag: tag                        # the fields written, relative to key
```

`image` names the fields WaaS writes. A layer that sets `image` replaces the one below it whole:

| `image` | Writes | For |
|---|---|---|
| `{tag: tag}` | `build-12-sha-0bf6e22` | The default: a chart that sets the repository itself |
| `{repository: image.repository, tag: image.tag}` | `us-docker.pkg.dev/p/r/api-staging` and the tag | The common Helm shape, `image.repository` and `image.tag` |
| `{ref: image}` | `us-docker.pkg.dev/p/r/api-staging:build-12-sha-0bf6e22` | Plain manifests, kustomize, or a chart that takes the whole image |
| `digest: image.digest`, beside any of them | `sha256:…` | Running exactly the image that was signed, whatever happens to the tag |

`path` and `key` take `{environment}`, `{name}` and `{domain}`. Paths stay inside the GitOps repository, and keys are dotted paths of letters, digits, `_` and `-`; `waas validate` checks both. A repository laid out differently:

```yaml
repositories:
  legacy:
    values:
      path: clusters/{environment}/legacy.yaml
      key: apps.{name}
      image: { repository: image.repository, tag: image.tag }
```

`waas plan` gives each service the result, with placeholders filled in, as `gitops` (where its image is written) and `gitops_from` (where it is read in the environment it promotes from); pass them to `deliver` as `gitops` and `promote_from_gitops`. Without them, `deliver` writes the default. A re-run skips the build when every field already holds this run's image; the digest is not compared, since it is known only after the build.

## How it is written

`waas gitops` does the writing, on any checkout of the GitOps repository, so the same commands work against a local clone:

```bash
waas gitops find    --dir gitops --service api-staging --environment staging    # the values file holding it
waas gitops confirm --dir gitops --service api-staging --environment staging --image-tag build-12-sha-0bf6e22
waas gitops write   --dir gitops --service api-staging --environment staging --image-tag build-12-sha-0bf6e22 --push
```

- A write changes only the bytes of the fields it writes. Comments, quoting, key order, anchors and blank lines stay as they were, so the commit's diff is those lines alone. A missing field is added as the first entry of its service.
- A value shared through a YAML anchor, or reached through an alias, is refused: writing it would change every service that shares it.
- `--push` commits, then pushes with a rebase on whatever was pushed meanwhile, retrying; a rebase that conflicts stops, since another run wrote the same field.
- `--target` takes plan's `gitops` as JSON; without it, the default target for `--service` and `--environment`.
