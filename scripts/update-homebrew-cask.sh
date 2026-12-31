#!/usr/bin/env bash
# Writes Casks/godis.rb for a published Godis release into a Homebrew tap
# checkout.
#
#   scripts/update-homebrew-cask.sh <version> <tap-checkout>
#
# GITHUB_REPOSITORY overrides the source repository (default badnotes/Godedis).
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <version> <tap-checkout>" >&2
  exit 2
fi

version="${1#v}"
tap="$2"
repo="${GITHUB_REPOSITORY:-badnotes/Godedis}"
root="$(cd "$(dirname "$0")/.." && pwd)"
template="$root/packaging/homebrew/godis.rb.tmpl"
base="https://github.com/${repo}/releases/download/v${version}"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

sha256() {
  local url="$1" out="$2"
  curl -fsSL "$url" -o "$out"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$out" | awk '{print $1}'
  else
    shasum -a 256 "$out" | awk '{print $1}'
  fi
}

arm="$(sha256 "${base}/godis-${version}-arm64.dmg" "$tmp/arm64.dmg")"
intel="$(sha256 "${base}/godis-${version}-amd64.dmg" "$tmp/amd64.dmg")"

mkdir -p "$tap/Casks"
sed \
  -e "s|__VERSION__|${version}|g" \
  -e "s|__REPO__|${repo}|g" \
  -e "s|__ARM_SHA256__|${arm}|g" \
  -e "s|__INTEL_SHA256__|${intel}|g" \
  "$template" > "$tap/Casks/godis.rb"

echo "wrote $tap/Casks/godis.rb (godis ${version})"
