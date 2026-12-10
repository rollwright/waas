# Outputs

What each command writes for the CI that calls it: step outputs, the result file and the GitLab child pipeline. In GitHub Actions the outputs are the step's; in GitLab they go to the dotenv file `WAAS_OUTPUT` names, as `WAAS_<NAME>` (`deliver` is `WAAS_DELIVER`, `image-tag` `WAAS_IMAGE_TAG`). Each command also writes a summary: the run's in GitHub Actions, stderr elsewhere.

## `waas plan`

The plan is printed as JSON on stdout: its environment, and each service with what it will do (`action`: `build`, `promote` or `unchanged`). [`deliver --plan --service`](../../README.md#waas-deliver) reads it.

| Output | What it is |
|---|---|
| `deliver` | `true` when the push delivers and something changes |
| `changes` | how many services change |
| `matrix` | the services that change, as a JSON list: a job matrix |
| `environment` | where the push delivers; empty when nowhere |
| `trigger` | why it delivers or doesn't: the environment's `deliver_on`, and whether this push meets it |
| `domain`, `config` | the environment's domain and build configuration |
| `promote_from_environment`, `promote_from_domain` | the environment it may promote from; empty when none |
| `monorepo`, `service` | whether the repository delivers several services; the polyrepo's service |
| `all-services`, `<environment>-services` | every service the file gives the repository, as a JSON list; those of one environment |
| `signing_key`, `signing_keyless`, `signing_identity`, `signing_issuer` | how images are signed; all empty when they aren't |

## `waas deliver`

| Output | What it is |
|---|---|
| `outcome` | `unchanged`, `promoted` or `built`; empty when it failed before deciding |
| `status` | `success` or `failure` |
| `duration` | how long it took, in seconds |
| `no-changes`, `promoted` | `true` when the outcome is `unchanged`, `promoted` |
| `image-tag` | the tag delivered |
| `image` | the image as the values file holds it: the tag, the reference, or both, as the service's `values.image` writes them |
| `file` | the values file written, in the GitOps repository |

### The result file

`--result FILE` writes how the delivery ended as JSON, when it fails too. `notify --results` reads a directory of them; anything else may as well.

```json
{"service": "api-staging", "environment": "staging", "outcome": "built", "status": "success",
 "image": "build-12-sha-0bf6e22", "tag": "build-12-sha-0bf6e22", "duration": 95, "service_type": "backend"}
```

| Field | What it is |
|---|---|
| `service` | what the service delivered as: its values key and image name |
| `environment` | the environment |
| `outcome`, `status` | as the outputs |
| `image`, `tag` | the tag delivered |
| `duration` | how long it took, in seconds |
| `service_type` | the services file's `service_type`, when set |

## `waas notify`

| Output | What it is |
|---|---|
| `notification_sent` | `true` when a notice was posted |

## The GitLab child pipeline

`plan --gitlab-pipeline FILE` writes a pipeline delivering the plan, for a `trigger` job to run:

```yaml
include:
  - remote: "https://raw.githubusercontent.com/rollwright/waas/v0/gitlab/deliver.yml"
stages: [deliver, notify]
"deliver api":
  extends: .waas-deliver
  variables:
    WAAS_PLAN_SERVICE: "api"
notify:
  extends: .waas-notify
  needs:
    - job: "deliver api"
      artifacts: true
  variables:
    WAAS_EXPECT: "api-staging"
```

- A job `deliver <name>` per service that changes, extending `.waas-deliver` with `WAAS_PLAN_SERVICE` set to the service's name in the plan; then one `notify`, extending `.waas-notify`, after them all with their artifacts (the result files), and `WAAS_EXPECT` set to what each delivers as, for `notify --expect`.
- With nothing to deliver, one job says so and the pipeline passes.
- `--gitlab-include` names what is included, repeated for more: a URL, or an include entry as JSON (`{"project": "acme/ci", "file": "delivery.yml"}`). The files must define `.waas-deliver` and `.waas-notify`. [`gitlab/deliver.yml`](../../gitlab/deliver.yml) is WaaS's; a copy of your own may deliver differently, as long as it runs `waas deliver --plan plan.json --service "$WAAS_PLAN_SERVICE"`.
