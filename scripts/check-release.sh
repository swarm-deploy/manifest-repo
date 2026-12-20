#!/usr/bin/env bash
set -euo pipefail

# A local release server layout lets CI test downloads before publishing anything.
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
export RUNNER_OS=Linux RUNNER_TEMP="$scratch" GITHUB_OUTPUT="$scratch/output"
export ACTION_REPO="file://$scratch/manifest-repo"
assets="$scratch/manifest-repo/releases/download/v0.4.0"
mkdir -p "$assets"
cp dist/manifest-repo-linux-{amd64,arm64} dist/SHA256SUMS "$assets/"
repo="$scratch/manifest-repo.git"
git init -q "$repo"
git -C "$repo" config user.name test
git -C "$repo" config user.email test@example.org
git -C "$repo" commit -qm first --allow-empty
git -C "$repo" tag -a v0.4.0 -m release
git -C "$repo" tag v0
sha=$(git -C "$repo" rev-parse HEAD)
git -C "$repo" commit -qm second --allow-empty
git -C "$repo" tag v0.5.0

check_install() {
  : > "$GITHUB_OUTPUT"
  ACTION_REF="$1" RUNNER_ARCH="$2" bash scripts/install.sh
  binary=$(sed -n 's/^binary=//p' "$GITHUB_OUTPUT")
  test -x "$binary"
  cmp "$binary" "dist/manifest-repo-linux-$3"
}
check_install v0.4.0 X64 amd64
check_install v0 ARM64 arm64
check_install "$sha" X64 amd64

expect_failure() {
  : > "$GITHUB_OUTPUT"
  if ACTION_REF="$1" RUNNER_ARCH=X64 bash scripts/install.sh; then
    echo "Unexpected install success for $1" >&2
    exit 1
  fi
  test ! -s "$GITHUB_OUTPUT"
}
expect_failure v1
echo broken >> "$assets/manifest-repo-linux-amd64"
expect_failure v0.4.0
sed -i '/amd64/d' "$assets/SHA256SUMS"
expect_failure v0.4.0
