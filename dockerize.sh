#!/usr/bin/env sh
set -eu
cd "$(dirname "$0")"

VERSION=$(tr -d '[:space:]' < VERSION)
IMAGE=woife5/whats-the-temperature

docker buildx build --platform linux/arm64 \
  --build-arg VERSION="$VERSION" \
  -t "$IMAGE:$VERSION" \
  -t "$IMAGE:latest" \
  --push .
