# Workflow inputs

The inputs of [`waas.yml`](../../.github/workflows/waas.yml), the workload workflow.

| Input | Default | Description |
|---|---|---|
| `project_type` | required | `dotnet` (or `.net`) and `nx` build with their template before the image; `generic`, `node`, `python` and `java` build the image only. A service in the services file can set its own |
| `monorepo` | `true` | The repository delivers several services |
| `service` | the repository's name | The service a polyrepo delivers as |
| `services_dir` | `.github/workflows/services` | Directory of the services files, in the GitOps repository |
| `services_file` | `<repository>` | The repository's services file: `<repository>.yaml`, `.yml` or `.json`, whichever exists |
| `services_catalog` | `services` | The shared catalog, in `services_dir`, a repository without its own services file is looked up in. Name it in full (`services.yaml`) when files in both formats sit beside each other |
| `load_default` | `true` | Read the services file from the GitOps repository; `false` reads it from the calling repository |
| `dockerfile` | `Dockerfile` | Dockerfile to build |
| `dotnet_version` | `9.0.x` | .NET SDK version |
| `node_version` | `22.2.x` | Node.js version |
| `dashboard_url` | none | Link to a deployment in the GitOps controller, shown in the run's summary. `{environment}` and `{app}` are filled in; `{app}` is the values file the service is in (`environment/<environment>/<app>.yaml`), so one Argo CD application per file links as `https://argocd.example.com/applications/argocd/apps-{app}-{environment}` |
| `jig_version` | latest | The jig release that runs the services' `jig` tests, such as `v0.1.0` |
| `promote` | `true` | Promote the image the environment before runs, when it is the code being delivered, instead of building it again (see [Promotion](../promotion.md)). A service sets `"promote": false` to always build |
| `dry-run` | `false` | Plan without delivering |
