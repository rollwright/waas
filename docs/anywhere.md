# Anywhere else

Everything WaaS does is the `waas` CLI; the GitHub workflow and the GitLab template only call it. Any CI, or a laptop, delivers the same way:

```sh
curl -fsSL https://raw.githubusercontent.com/rollwright/waas/v0/install.sh | sh   # verified; needs curl and cosign
waas gitops clone acme/gitops gitops                                                 # $GIT_TOKEN signs in
waas plan -f gitops/services/shop --catalog gitops/services/services --gitops-dir gitops > plan.json
for entry in $(jq -r '.services[] | select(.action != "unchanged") | .name' plan.json); do
  waas deliver --plan plan.json --entry "$entry" --gitops-repo acme/gitops --result "results/$entry.json"
  waas metrics record --result "results/$entry.json"
done
waas notify --kind workload --results results
```

[`examples/plain/deliver.sh`](../examples/plain/deliver.sh) is the complete script.

- **The run.** Outside GitHub Actions and GitLab, `waas` reads the run from `WAAS_REPOSITORY`, `WAAS_BRANCH`, `WAAS_COMMIT` and `WAAS_RUN`, and for notices and records `WAAS_ACTOR`, `WAAS_COMMIT_MESSAGE`, `WAAS_RUN_ID` and `WAAS_RUN_URL`. What is unset comes from git. Whether a push is a merged pull request's, for `deliver_on: merged`, is read from the commit's message; `WAAS_MERGED` (`true` or `false`) says so instead. The image tag is `build-<run>-sha-<commit>`; without a run number, give `--tag`.
- **Secrets.** `eval "$(waas secrets load --from vault …)"` (or `--from gcp`) exports them in the shell; the environment works as it is.
- **The plan.** It reads the GitOps checkout and checks the registry (`$ARTIFACT_REGISTRY`), so it says what each service will do: `unchanged`, `promote` or `build` in its `action`, and the log shows it as terraform plan does. `--offline` plans from the services file alone, every service delivering.
- **The registry.** `waas` pushes with what Docker has: `docker login`, credential helpers, and Google's application default credentials for Google's registries.
- **Signing.** Keyless signing reads the identity from `SIGSTORE_ID_TOKEN`; a key needs nothing more.

How `waas` reads each CI is in [the CLI reference](reference/cli.md).
