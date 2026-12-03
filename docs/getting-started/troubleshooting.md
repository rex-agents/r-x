---
sidebar:
  order: 3
---

# Troubleshooting installs

Problems with the binaries themselves, before any rox, rix or rux command runs. For problems
inside the tools, see [rox troubleshooting](../rox/troubleshooting.md) and
[rux troubleshooting](../rux/troubleshooting.md).

## A binary hangs at launch on macOS

**Symptom:** `rox --version` (or another of the binaries) never prints anything and never
exits, while the others run fine. `GODEBUG=inittrace=1 rox --version` prints nothing either,
so the Go runtime never started: macOS is holding the process before it runs.

This has been seen with binaries carrying the `com.apple.provenance` attribute that a download
leaves, or a signature macOS no longer trusts for that file. Releases after 0.12.0 sign each
binary with its own identifier (`com.rex-agents.rox` and so on), the cask clears every
extended attribute after installing, and `rux update` and `rox`/`rix self-update` swap in new
files without them. To recover, try these in order, replacing `rox` with the binary that
hangs:

1. Clear its attributes and sign it again, ad hoc, in place:

   ```sh
   p=$(readlink -f "$(command -v rox)")
   xattr -c "$p" && codesign --force --sign - --identifier com.rex-agents.rox "$p"
   rox --version
   ```

   The identifiers are `com.rex-agents.rox`, `com.rex-agents.rix`, `com.rex-agents.rox-rex`
   and `com.rex-agents.rux`. With Homebrew, `readlink -f` finds the file in
   `$(brew --prefix)/Caskroom/r-x/VERSION/`, which is the one to fix.

2. If it still hangs, reinstall:

   ```sh
   brew reinstall --cask rex-agents/tap/r-x
   ```

   (For an archive install, download the release again and replace the binary with `mv`,
   never by copying over it.)

3. If that doesn't help either, reboot. macOS caches what it decided about a binary, and a
   reboot clears that cache.

To see what macOS thinks of a binary:

```sh
codesign -dv "$(readlink -f "$(command -v rox)")"   # Identifier=com.rex-agents.rox, flags=...(runtime)
xattr -l "$(readlink -f "$(command -v rox)")"       # should list nothing after a cask install
spctl --assess --type execute -vv "$(readlink -f "$(command -v rox)")"
```

`spctl` says `rejected` unless the release was notarized (see below). That alone doesn't stop
a binary run from a terminal.

## How releases are signed

The release workflow builds on Linux. After goreleaser builds each darwin binary, its post hook
runs `scripts/macos-sign.sh`, which signs it with [rcodesign](https://github.com/indygreg/apple-platform-rs)
(apple-codesign 0.29.0, pinned with its SHA-256 in the workflows), with the binary's own
identifier and the hardened runtime. The Go linker's own signature says `Identifier=a.out`.

Without secrets, that signature is ad hoc. Maintainers can sign with a Developer ID, and
notarize, by adding these repository secrets:

| Secret | What it is |
| --- | --- |
| `MACOS_SIGN_P12` | The Developer ID Application certificate and private key, exported as a `.p12`, base64-encoded (`base64 -i cert.p12`) |
| `MACOS_SIGN_PASSWORD` | The `.p12`'s password |
| `MACOS_NOTARY_ISSUER_ID` | App Store Connect API key: the issuer ID |
| `MACOS_NOTARY_KEY_ID` | App Store Connect API key: the key ID |
| `MACOS_NOTARY_KEY` | App Store Connect API key: the contents of the `.p8` file |
| `MACOS_TEAM_ID` | The Developer ID certificate's team ID (its subject OU, such as `ABCDE12345`). Built into the binaries, so self-update on macOS only installs binaries signed by that team. Set it only together with the first two. |

The first two switch the signature to Developer ID. All five also notarize each binary (zipped,
since a bare binary can't be stapled, so Gatekeeper checks its ticket online). A partial set
fails the release, rather than quietly shipping something weaker. A snapshot build without
rcodesign keeps the linker's signature and warns; a release without it fails.

### Signing checksums.txt

goreleaser's `signs` step also signs `checksums.txt` as `checksums.txt.sig` (minisign format) with
`go run ./tools/signsum sign`, using the `RELEASE_SIGNING_KEY` repository secret. Self-update checks it against
the public key in `internal/selfupdate/releasekey.go` (see [updates](../rux/updates.md#signed-checksums)). To set
up the key pair, run `go run ./tools/signsum keygen`, commit the public key as `ReleaseKey`, and store the secret
key as `RELEASE_SIGNING_KEY`. Without that secret, a release isn't signed, and binaries with a key refuse it.
