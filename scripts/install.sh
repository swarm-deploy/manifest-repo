#!/usr/bin/env bash
set -euo pipefail

case "$RUNNER_OS/$RUNNER_ARCH" in
  Linux/X64) arch=amd64 ;;
  Linux/ARM64) arch=arm64 ;;
  *) echo "Unsupported manifest-repo runner: $RUNNER_OS/$RUNNER_ARCH" >&2; exit 1 ;;
esac
asset="manifest-repo-linux-$arch"
dir=$(mktemp -d "$RUNNER_TEMP/manifest-repo.XXXXXXXX")
cd "$dir"

# Local action tests build the same artifacts from the checked-out PR.
if [[ -z $ACTION_REF ]]; then
  cp -- "$GITHUB_ACTION_PATH/dist/$asset" "$GITHUB_ACTION_PATH/dist/SHA256SUMS" .
else
  version=${ACTION_REF#refs/tags/}
  if [[ $version =~ ^v[0-9]+$ || $version =~ ^[0-9a-fA-F]{40}$ ]]; then
    # Match the floating major or pinned commit to a release, including annotated tags.
    tags=$(git ls-remote --tags "$ACTION_REPO.git" 'refs/tags/v*' | sed 's|refs/tags/||;s/\^{}$//')
    commit=${version,,}
    prefix=v
    if [[ $version == v* ]]; then
      commit=$(awk -v tag="$version" '$2 == tag {print $1}' <<<"$tags" | tail -1)
      prefix="$version."
    fi
    version=$(awk -v sha="$commit" -v prefix="$prefix" \
      '$1 == sha && index($2, prefix) == 1 && $2 ~ /^v[0-9]+\.[0-9]+\.[0-9]+$/ {print $2}' \
      <<<"$tags" | sort -V | tail -1)
  fi
  if [[ ! $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "No matching manifest-repo release for $ACTION_REF. Use a release tag, major tag or released commit." >&2
    exit 1
  fi
  echo "Downloading $asset from $version"
  for file in "$asset" SHA256SUMS; do
    curl -fsSL --retry 3 -o "$file" "$ACTION_REPO/releases/download/$version/$file"
  done
fi

awk -v asset="$asset" '$2 == asset' SHA256SUMS | sha256sum --check --strict -
chmod +x "$asset"
printf 'binary=%s/%s\n' "$dir" "$asset" >> "$GITHUB_OUTPUT"
