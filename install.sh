#!/bin/sh
# Installs the waas CLI from a GitHub release, in any CI or shell:
#
#   curl -fsSL https://raw.githubusercontent.com/rollwright/waas/v0.2.0/install.sh | sh
#
# The release's checksums are verified as signed by the repository's release
# workflow (cosign, keyless), and the binary against them. Settings:
#
#   WAAS_VERSION      a release, such as v1.2.3 (default: the latest)
#   WAAS_INSTALL_DIR  where waas goes (default: $HOME/.local/bin)
#   WAAS_REPOSITORY   the repository releasing it (default: rollwright/waas)
#
# Needs curl and cosign. Exits 2 when the repository has no such release.
set -eu

version=${WAAS_VERSION:-latest}
dir=${WAAS_INSTALL_DIR:-$HOME/.local/bin}
repository=${WAAS_REPOSITORY:-rollwright/waas}

fail() { echo "waas install: $*" >&2; exit 1; }

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "waas is released for Linux and macOS, not $(uname -s)" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) fail "waas is released for amd64 and arm64, not $(uname -m)" ;;
esac
command -v curl >/dev/null || fail "needs curl"
command -v cosign >/dev/null || fail "needs cosign, to verify the release: https://docs.sigstore.dev/cosign/system_config/installation/"

if [ "$version" = latest ]; then
  base="https://github.com/$repository/releases/latest/download"
else
  base="https://github.com/$repository/releases/download/$version"
fi
asset="waas-$os-$arch"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

if ! curl -fsSL --retry 3 -o "$tmp/$asset" "$base/$asset"; then
  echo "waas install: no $version release of $asset in $repository" >&2
  exit 2
fi
curl -fsSL --retry 3 -o "$tmp/checksums.txt" "$base/checksums.txt"
curl -fsSL --retry 3 -o "$tmp/checksums.txt.sigstore.json" "$base/checksums.txt.sigstore.json"

# Signed by the repository's release workflow, at a version tag.
cosign verify-blob "$tmp/checksums.txt" --bundle "$tmp/checksums.txt.sigstore.json" \
  --certificate-identity-regexp "^https://github.com/$repository/.github/workflows/release.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+\$" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com >/dev/null 2>&1 ||
  fail "the checksums' signature does not verify"
if command -v sha256sum >/dev/null; then sum=sha256sum; else sum="shasum -a 256"; fi
(cd "$tmp" && grep " $asset\$" checksums.txt | $sum -c - >/dev/null) || fail "$asset does not match its checksum"

mkdir -p "$dir"
mv "$tmp/$asset" "$dir/waas"
chmod +x "$dir/waas"
echo "waas $("$dir/waas" version --short) installed in $dir ($os/$arch)"
