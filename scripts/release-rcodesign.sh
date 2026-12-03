#!/bin/sh
# Provision the signer for release builds on the GitHub-hosted Linux runner.
set -eu
[ "${1:-}" = false ] || exit 0
command -v rcodesign >/dev/null 2>&1 && exit 0
[ "${GITHUB_ACTIONS:-}" = true ] && [ "$(uname -sm)" = "Linux x86_64" ] || exit 0

name=apple-codesign-0.29.0-x86_64-unknown-linux-musl
url=https://github.com/indygreg/apple-platform-rs/releases/download/apple-codesign%2F0.29.0
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL --retry 3 --max-time 60 "$url/$name.tar.gz" -o "$tmp/archive"
printf '%s  %s\n' dbe85cedd8ee4217b64e9a0e4c2aef92ab8bcaaa41f20bde99781ff02e600002 "$tmp/archive" | sha256sum -c -
tar -xzf "$tmp/archive" -C "$tmp" "$name/rcodesign"
install -Dm755 "$tmp/$name/rcodesign" "${RUNNER_TEMP:?}/rx-release-signer/rcodesign"
