#!/bin/sh
# Signs one macOS binary that goreleaser has just built. Each darwin build's hooks.post in
# .goreleaser.yaml calls it; for other targets it does nothing.
#
#   scripts/macos-sign.sh BINARY IDENTIFIER GOOS [SNAPSHOT]
#
# SNAPSHOT is goreleaser's {{ .IsSnapshot }}. A snapshot build without rcodesign keeps the
# linker's signature, with a warning; a release without it fails.
#
# The Go linker signs darwin binaries ad hoc with the identifier a.out. This signs them again
# with their own identifier (com.rex-agents.rox and so on) and the hardened runtime, using
# rcodesign (apple-codesign), which runs on Linux. Without secrets the signature is ad hoc.
# With these set, the signature is Developer ID, and the binary is notarized:
#
#   MACOS_SIGN_P12           the Developer ID Application certificate and key, a .p12, base64
#   MACOS_SIGN_PASSWORD      the .p12's password
#   MACOS_NOTARY_ISSUER_ID   App Store Connect API key: issuer ID (a UUID)
#   MACOS_NOTARY_KEY_ID      App Store Connect API key: key ID (such as DEADBEEF42)
#   MACOS_NOTARY_KEY         App Store Connect API key: the .p8's contents
#
# The first two sign; all five also notarize. A partial set is an error rather than a quietly
# weaker release. Nothing here reads stdin or prompts; only notarization uses the network.
set -eu

if [ $# -ne 3 ] && [ $# -ne 4 ]; then
	echo "usage: $0 BINARY IDENTIFIER GOOS [SNAPSHOT]" >&2
	exit 2
fi
bin=$1 id=$2 goos=$3 snapshot=${4:-false}
[ "$goos" = darwin ] || exit 0

if [ "${GITHUB_ACTIONS:-}" = true ] && [ -n "${RUNNER_TEMP:-}" ]; then
	PATH="$PATH:$RUNNER_TEMP/rx-release-signer"
fi

if ! command -v rcodesign >/dev/null 2>&1; then
	if [ "$snapshot" = true ]; then
		echo "macos-sign: warning: rcodesign isn't on PATH; this snapshot's $bin keeps the linker's a.out signature" >&2
		exit 0
	fi
	echo "macos-sign: rcodesign isn't on PATH, so $bin would ship signed as a.out." >&2
	echo "Install apple-codesign 0.29.0 from https://github.com/indygreg/apple-platform-rs/releases" >&2
	exit 1
fi

set_count() {
	n=0
	for v in "$@"; do
		eval "[ -n \"\${$v:-}\" ]" && n=$((n + 1))
	done
	echo $n
}
sign=$(set_count MACOS_SIGN_P12 MACOS_SIGN_PASSWORD)
notary=$(set_count MACOS_NOTARY_ISSUER_ID MACOS_NOTARY_KEY_ID MACOS_NOTARY_KEY)
if [ "$sign" = 1 ]; then
	echo "macos-sign: set both MACOS_SIGN_P12 and MACOS_SIGN_PASSWORD, or neither" >&2
	exit 1
fi
if [ "$notary" != 0 ] && [ "$notary" != 3 ]; then
	echo "macos-sign: set all of MACOS_NOTARY_ISSUER_ID, MACOS_NOTARY_KEY_ID and MACOS_NOTARY_KEY, or none" >&2
	exit 1
fi
if [ "$notary" = 3 ] && [ "$sign" = 0 ]; then
	echo "macos-sign: notarizing needs a Developer ID signature: set MACOS_SIGN_P12 and MACOS_SIGN_PASSWORD too" >&2
	exit 1
fi

if [ "$sign" = 0 ]; then
	echo "macos-sign: $bin as $id (ad hoc)"
	rcodesign sign --binary-identifier "$id" --code-signature-flags runtime "$bin" </dev/null
	exit 0
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM
umask 077
printf '%s' "$MACOS_SIGN_P12" | base64 -d >"$tmp/cert.p12"
printf '%s' "$MACOS_SIGN_PASSWORD" >"$tmp/password"

echo "macos-sign: $bin as $id (Developer ID)"
rcodesign sign --binary-identifier "$id" --code-signature-flags runtime --for-notarization \
	--p12-file "$tmp/cert.p12" --p12-password-file "$tmp/password" "$bin" </dev/null

[ "$notary" = 3 ] || exit 0

# A bare Mach-O can't be stapled, so Gatekeeper looks its ticket up online; the notary service
# takes it zipped.
printf '%s\n' "$MACOS_NOTARY_KEY" >"$tmp/key.p8"
rcodesign encode-app-store-connect-api-key --output-path "$tmp/key.json" \
	"$MACOS_NOTARY_ISSUER_ID" "$MACOS_NOTARY_KEY_ID" "$tmp/key.p8" </dev/null
mkdir "$tmp/zip"
cp "$bin" "$tmp/zip/$(basename "$bin")"
(cd "$tmp/zip" && zip -q -X ../notarize.zip "$(basename "$bin")")
echo "macos-sign: notarizing $bin"
rcodesign notary-submit --api-key-file "$tmp/key.json" --wait --max-wait-seconds 1800 \
	"$tmp/notarize.zip" </dev/null
