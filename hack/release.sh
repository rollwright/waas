#!/bin/sh
# Makes a release of WaaS: make release VERSION=v1.2.3.
#
# Main refers to WaaS's own workflows, actions and files at @main. A release
# refers to itself: this writes a commit, off main, in which every
# "rollwright/waas/...@main" is "@<version>", every raw URL of main is of
# <version>, and the GitLab template installs <version>, then tags it and
# moves the major tag (v1) to it. The commit isn't on main; the version tag is
# never moved. Pushing the version tag runs the Release workflow, which
# publishes the CLI; once it has, push the major tag. The workflow can't: a
# release commit changes workflow files, which its token may not push.
set -eu

version=${1:-}
fail() { echo "release: $*" >&2; exit 1; }

echo "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || fail "VERSION must be vX.Y.Z, not \"$version\""
[ "$(git rev-parse --abbrev-ref HEAD)" = main ] || fail "run it on main"
git diff --quiet && git diff --cached --quiet || fail "main has uncommitted changes"
git fetch -q origin main
[ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || fail "main is not origin/main: pull or push first"
git rev-parse -q --verify "refs/tags/$version" >/dev/null && fail "$version is tagged already"

uses='rollwright/waas/[^[:space:]@"'"'"']*@main'
raw='raw\.githubusercontent\.com/rollwright/waas/main'
files=$(git grep -lE "$uses|$raw" -- ':!hack/release.sh')
[ -n "$files" ] || fail "no @main references: nothing to pin"

git switch -q --detach
trap 'git switch -q main' EXIT
# shellcheck disable=SC2086
sed -i -E \
  -e "s#(rollwright/waas/[^[:space:]@\"']*)@main#\1@$version#g" \
  -e "s#($raw)#raw.githubusercontent.com/rollwright/waas/$version#g" \
  $files
sed -i -E "s#^(  WAAS_VERSION: )latest\$#\1$version#" gitlab/delivery.yml

left=$(git grep -nE "$uses|$raw" -- ':!hack/release.sh' || true)
[ -z "$left" ] || fail "references left at main:
$left"

git add -A
git commit -q -m "Release $version: every reference pins $version"
git tag "$version"
major=${version%%.*}
git tag -f "$major" "$version" >/dev/null
echo "Tagged $version at $(git rev-parse --short HEAD), off main, with $(echo "$files" | wc -l) files pinned; $major moved to it."
echo "Release it:          git push origin $version"
echo "Once it's published: git push -f origin $major"
