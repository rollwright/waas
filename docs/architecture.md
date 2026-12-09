# Architecture

WaaS is one program, the `waas` CLI. Everything a delivery decides happens in it; the GitHub workflow, the GitLab template and a shell script all run the same commands with the same environment variables, so the CI you use only decides when they run.

```mermaid
flowchart LR
  file[/"services file<br/>(GitOps repository)"/]
  branch[/"the branch pushed"/]

  subgraph waas["waas"]
    direction LR
    plan["Plan<br/>waas plan"]
    deliver["Deliver<br/>waas deliver, per service"]
    report["Report, optional<br/>waas notify<br/>waas metrics record"]
    plan --> deliver --> report
  end

  file --> plan
  branch --> plan
  deliver -- "image, signed" --> registry[("container registry")]
  deliver -- "image tag" --> gitops[("GitOps repository")]
  gitops -.-> controller["Argo CD or Flux"] -.-> cluster["Kubernetes"]
  report -- "one notice per run" --> slack["Slack"]
  report -- "a record per delivery" --> endpoint["WaaS UI, or an<br/>endpoint of your own"]
  style report stroke-dasharray: 5 5
```

## Plan

`waas plan` reads the services file and the branch that was pushed. The file says which services the repository has, which branch delivers to which environment (by default `dev` to staging and `main` to production), and how each service is built and tested. Out comes a plan: the environment, its domain and build configuration, and one entry per service. A branch no environment takes plans nothing. See [The services file](services-file.md).

Like `terraform plan`, it then shows what will happen before it does. It reads the GitOps repository and the commits, and decides each service the way a delivery would, without doing anything:

- **unchanged:** its values hold this run's image already;
- **promote:** the environment before runs an image of this commit;
- **build:** anything else.

Only the services that change go on to deliver. For those, it checks that the registry accepts their images and the GitOps repository accepts pushes, every check run and every failure listed, so a missing permission fails the plan before any delivery starts. `--offline` plans from the services file alone.

## Deliver

`waas deliver` takes one entry of the plan; the CI runs one per service, in parallel. It either promotes the image the environment before already runs, when it was built from the same code ([Promotion](promotion.md)), or builds it: tests, build, push, sign ([Image signing](signing.md)). Then it writes the image's tag into the service's values file in the GitOps repository, and stops there: the GitOps controller rolls it out ([The GitOps repository](gitops.md)). A delivery whose tag is already written changes nothing. One the plan checked skips its own push check.

A delivery from an online plan does what the plan said, as `terraform apply` does a saved plan. It first decides again, only reading, and when the action or the images differ (the values or the environment before changed since), it stops: the plan is stale, and is made again rather than guessed past. A promotion the plan chose that can't complete (the image can't be copied, or its signature doesn't verify) still builds instead, as without a plan.

Before it starts, `waas secrets load` gets what the delivery needs from the environment, Vault or Google's Secret Manager.

## Report

Optional, and nothing waits on it. `waas notify` posts one Slack notice for the run, only when something delivered or failed. `waas metrics record` POSTs a record of each delivery to the [WaaS UI](ui.md) or to an endpoint of your own ([Recording deliveries](notify-metrics.md#recording-deliveries)). A report that fails never fails a delivery.

## Where the CI fits

| | Runs Plan | Runs Deliver | Runs Report |
|---|---|---|---|
| GitHub Actions ([Start](start.md)) | a job | a matrix job per service | a step per service, and a job for the notice |
| GitLab CI/CD ([GitLab](gitlab.md)) | a job | a child pipeline, a job per service | the same |
| Anywhere else ([Anywhere else](anywhere.md)) | a command | a command per service | a command |

The CI gives WaaS the run's facts (repository, branch, commit, who started it, the run's link) and, where it can, an OIDC token for Vault, keyless signing and the record. Nothing else about a delivery lives in the CI's files.
