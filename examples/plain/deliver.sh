#!/bin/sh
# Delivers a repository from any CI, or a laptop: what WaaS's GitHub workflow
# and GitLab template do, in plain shell. Run it at the repository's root
# after a push to an environment's branch.
#
# Settings, from the environment:
#   GITOPS_REPO     the GitOps repository, owner/name or a git URL
#   GITOPS_HOST     its host, for owner/name (default github.com)
#   GIT_USER        the user GIT_TOKEN goes with (default x-access-token;
#                   oauth2 for GitLab)
#   GIT_TOKEN, ARTIFACT_REGISTRY, and optionally SLACK_WEBHOOK_URL,
#   WAAS_API_URL or WAAS_METRICS_URL, and WAAS_API_KEY: or load them, as below
#
# The run comes from the CI when waas knows it (GitHub Actions, GitLab), else
# from WAAS_REPOSITORY, WAAS_BRANCH, WAAS_COMMIT and WAAS_RUN, else from git.
set -eu

: "${GITOPS_REPO:?the GitOps repository}"
host=${GITOPS_HOST:-github.com}
user=${GIT_USER:-x-access-token}

# Needs curl, cosign (to verify the CLI), git, docker and jq.
# The CLI, verified.
curl -fsSL https://raw.githubusercontent.com/rollwright/waas/v0/install.sh | sh
PATH="$HOME/.local/bin:$PATH"

# The secrets, when they're kept in Vault or Google's Secret Manager:
# eval "$(waas secrets load --from vault --vault-addr https://vault.example \
#   --vault-path secret/data/deliver --vault-role deliver --name GIT_TOKEN,ARTIFACT_REGISTRY)"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The services file, from the GitOps repository: the repository's own, else
# its entries in the catalog.
waas gitops clone "$GITOPS_REPO" "$work/gitops" --gitops-host "$host" --git-user "$user"
services="$work/gitops/services"
# The plan says what each service will do, as terraform plan does, reading
# the checkout and checking the pushes ($ARTIFACT_REGISTRY): only what
# changes delivers.
waas plan -f "$services/$(basename "$(git rev-parse --show-toplevel)")" --catalog "$services/services" \
  --gitops-dir "$work/gitops" > "$work/plan.json"

# One delivery per service that changes; each writes its result, and a failure
# doesn't stop the others.
mkdir -p "$work/results"
status=0
for entry in $(jq -r '.services[] | select(.action != "unchanged") | .name' "$work/plan.json"); do
  waas deliver --plan "$work/plan.json" --entry "$entry" --gitops-repo "$GITOPS_REPO" \
    --gitops-host "$host" --git-user "$user" --result "$work/results/$entry.json" || status=1
  waas metrics record --result "$work/results/$entry.json" || true
done

# One notice for the run, when something changed or failed.
waas notify --kind workload --results "$work/results" || true
exit $status
