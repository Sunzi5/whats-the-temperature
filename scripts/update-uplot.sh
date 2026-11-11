#!/bin/sh
# Download a uPlot release into server/web/lib.
# Usage: scripts/update-uplot.sh VERSION   (e.g. 1.6.32)
set -eu

if [ $# -ne 1 ]; then
  echo "usage: $0 VERSION" >&2
  exit 2
fi

version=$1
base="https://cdn.jsdelivr.net/npm/uplot@$version"
lib="$(cd "$(dirname "$0")/.." && pwd)/server/web/lib"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/uplot.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

curl -fsSLo "$tmp/uPlot.iife.min.js" "$base/dist/uPlot.iife.min.js"
curl -fsSLo "$tmp/uPlot.min.css" "$base/dist/uPlot.min.css"
curl -fsSLo "$tmp/LICENSE" "$base/LICENSE"

mv "$tmp/uPlot.iife.min.js" "$tmp/uPlot.min.css" "$tmp/LICENSE" "$lib/"
echo "uPlot $version installed in $lib"
