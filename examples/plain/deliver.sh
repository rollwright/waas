#!/bin/sh
# Delivers a repository from any CI, or a laptop: what WaaS's GitHub workflow
# and GitLab template do, in plain shell. Run it at the repository's root
# after a push to an environment's branch, signed in to the registry.
#
# Settings, from the environment:
#   GITOPS_REPO     the GitOps repository, owner/name or a git URL
#   GITOPS_HOST     its host, for owner/name (default github.com)
#   GIT_USER        the user GIT_TOKEN goes with (default x-access-token;
#                   oauth2 for GitLab)
#   GIT_TOKEN, ARTIFACT_REGISTRY, and optionally SLACK_WEBHOOK_URL,
#   WAAS_API_URL or WAAS_METRICS_URL, and WAAS_API_KEY: or load them from
#   Vault or Google's Secret Manager with --secrets-from, as below
#
# The run comes from the CI when waas knows it (GitHub Actions, GitLab), else
# from WAAS_REPOSITORY, WAAS_BRANCH, WAAS_COMMIT and WAAS_RUN, else from git.
set -eu

: "${GITOPS_REPO:?the GitOps repository}"
host=${GITOPS_HOST:-github.com}
user=${GIT_USER:-x-access-token}
# secrets="--secrets-from vault --vault-addr https://vault.example --vault-path secret/data/deliver --vault-role deliver"
secrets=""

# Needs curl, cosign (to verify the CLI), git, docker and jq.
curl -fsSL https://raw.githubusercontent.com/rollwright/waas/v0/install.sh | sh
PATH="$HOME/.local/bin:$PATH"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The plan says what each service will do, as terraform plan does: the
# services file from the GitOps repository (the repository's own, else its
# entries in the catalog), its values read, the pushes checked. Only what
# changes delivers.
# shellcheck disable=SC2086
waas plan $secrets --services-from gitops --services-dir services --catalog services \
  --gitops-repo "$GITOPS_REPO" --gitops-host "$host" --git-user "$user" > "$work/plan.json"

# One delivery per service that changes; each records itself and writes its
# result, and a failure doesn't stop the others.
status=0
for service in $(jq -r '.services[] | select(.action != "unchanged") | .name' "$work/plan.json"); do
  # shellcheck disable=SC2086
  waas deliver $secrets --plan "$work/plan.json" --service "$service" --gitops-repo "$GITOPS_REPO" \
    --gitops-host "$host" --git-user "$user" --result "$work/results/$service.json" || status=1
done

# One notice for the run, when something changed or failed.
waas notify --kind workload --results "$work/results" || true
exit $status
