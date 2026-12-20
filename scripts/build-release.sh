#!/usr/bin/env bash
set -euo pipefail

mkdir -p dist
for arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" \
    -o "dist/manifest-repo-linux-$arch" ./cmd/manifest-repo
done
(cd dist && sha256sum manifest-repo-linux-{amd64,arm64} > SHA256SUMS)
