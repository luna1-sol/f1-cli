#!/usr/bin/env bash
# Builds f1 for every supported platform into dist/.
# Usage: scripts/build.sh [VERSION]
set -euo pipefail

cd "$(dirname "$0")/.."
version=${1:-dev}

rm -rf dist
mkdir dist
for platform in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
  os=${platform%/*}
  arch=${platform#*/}
  out=dist/f1-$os-$arch
  if [ "$os" = windows ]; then
    out=$out.exe
  fi
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$out" ./cmd/f1
  echo "$out"
done
(cd dist && shasum -a 256 f1-* > SHA256SUMS)
