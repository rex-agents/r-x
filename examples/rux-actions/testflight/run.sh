#!/bin/bash
# testflight: a rux action. rux passes the arguments, project settings and secrets as
# environment variables (see tool.json).
#
# The checkout came from a guest, so everything that runs its code (package manifests, build
# plugins, macros, build scripts) runs under `rux sandbox`: nothing in your home folder, and no
# network except while fetching packages. Outside the sandbox this only signs and uploads.
#   1. sandboxed with network (--net): fetch Swift packages into the checkout
#   2. sandboxed: read the targets' entitlements, then archive unsigned
#   3. ad-hoc sign each bundle with its entitlements, so the export keeps them
#   4. export with automatic signing and upload (destination upload); Xcode numbers the build
set -euo pipefail

say() { echo "$*" | tee "$RUX_RESULT"; }

src=${RUX_ARG_SOURCE:-}
[ -n "$src" ] || { say "pass --source . (the checkout to build)"; exit 1; }
src=$(cd "$src" && pwd -P)
project=${RUX_SETTING_PROJECT:-}
scheme=${RUX_ARG_SCHEME:-${RUX_SETTING_SCHEME:-}}
[ -n "$project" ] || { say "No project set: put the .xcodeproj or .xcworkspace path (from the repo root) in this action's 'project' setting (project settings in the rux app)."; exit 1; }
[ -n "$scheme" ] || { say "No scheme set: put it in this action's 'scheme' setting, or pass --scheme."; exit 1; }
case $project in /*|*..*) say "'project' must be a path inside the repo: $project"; exit 1 ;; esac
[ -e "$src/$project" ] || { say "$project isn't in the checkout"; exit 1; }
case $project in
  *.xcworkspace) proj=(-workspace "$project") ;;
  *.xcodeproj) proj=(-project "$project") ;;
  *) say "'project' must be a .xcodeproj or .xcworkspace: $project"; exit 1 ;;
esac
command -v xcodebuild >/dev/null || { say "Xcode isn't installed on the Mac."; exit 1; }

key="$RUX_WORK/AuthKey_$ASC_KEY_ID.p8"
(umask 077; printf '%s\n' "$ASC_KEY_P8" > "$key")
trap 'rm -f "$key"' EXIT
auth=(-allowProvisioningUpdates -authenticationKeyPath "$key" -authenticationKeyID "$ASC_KEY_ID" -authenticationKeyIssuerID "$ASC_ISSUER_ID")

# Everything the build writes stays in the checkout. Xcode ignores HOME for its caches, so
# CFFIXED_USER_HOME moves them; SwiftPM's and the compiler's own sandboxes can't nest in
# rux's, so they're off (rux's sandbox is the stricter one).
pkgs=(-clonedSourcePackagesDirPath "$src/.rux-build/packages" -packageCachePath "$src/.rux-build/package-cache")
offline=("${pkgs[@]}" -disableAutomaticPackageResolution
  -IDEPackageSupportDisableManifestSandbox=YES -IDEPackageSupportDisablePluginExecutionSandbox=YES)
inner=(-derivedDataPath "$src/.rux-build/derived" "${offline[@]}" -skipPackagePluginValidation -skipMacroValidation)
sandboxed() { CFFIXED_USER_HOME="$src/.rux-build/home" "$RUX_BIN" sandbox "$src" -- "$@"; }
# Fetching packages runs manifests and plugins too: sandboxed, with outgoing network only.
sandboxed_net() { CFFIXED_USER_HOME="$src/.rux-build/home" "$RUX_BIN" sandbox "$src" --net -- "$@"; }
mkdir -p "$src/.rux-build/home"

echo "== fetching packages (sandboxed, with network)"
(sandboxed_net xcodebuild -resolvePackageDependencies "${proj[@]}" -scheme "$scheme" "${pkgs[@]}" \
  -IDEPackageSupportDisableManifestSandbox=YES -IDEPackageSupportDisablePluginExecutionSandbox=YES 2>&1 | grep -v '^\s*$' | tail -20) \
  || { say "fetching the Swift packages failed; see the output above"; exit 1; }

echo "== reading build settings (sandboxed)"
# Every target's, for the entitlements; a workspace can't list all its targets, so it gives the scheme's.
case $project in
  *.xcodeproj) which=(-alltargets "${offline[@]}") ;;
  *) which=(-scheme "$scheme" "${inner[@]}") ;;
esac
sandboxed /bin/sh -c 'xcodebuild -showBuildSettings -json "$@" > .rux-build/settings.json 2>.rux-build/settings.log' sh \
  "${proj[@]}" "${which[@]}" -sdk iphoneos -configuration Release \
  || { tail -20 "$src/.rux-build/settings.log"; say "reading the project's build settings failed"; exit 1; }

team=${RUX_SETTING_TEAM_ID:-$(/usr/bin/python3 -c '
import json,sys
for t in json.load(open(sys.argv[1])):
    v = t["buildSettings"].get("DEVELOPMENT_TEAM")
    if v: print(v); break' "$src/.rux-build/settings.json")}
[ -n "$team" ] || { say "No team: set DEVELOPMENT_TEAM in the project or this action's 'team_id' setting."; exit 1; }

echo "== archiving $scheme (sandboxed, unsigned)"
archive="$src/.rux-build/$scheme.xcarchive"
sandboxed xcodebuild archive "${proj[@]}" -scheme "$scheme" -destination generic/platform=iOS -archivePath "$archive" "${inner[@]}" \
  CODE_SIGNING_ALLOWED=NO 'OTHER_SWIFT_FLAGS=$(inherited) -disable-sandbox' 2>&1 \
  | grep -E '(error|warning: .*deprecated|\*\* ARCHIVE)|^(Compiling|Linking|Ld|SwiftCompile|CompileSwift)' | grep -v SimService | sed -E 's|'"$src"'/||g' | tail -60 || true
[ -d "$archive" ] || { say "the archive failed; see the errors above"; exit 1; }

echo "== stamping entitlements"
# Each bundle gets its target's CODE_SIGN_ENTITLEMENTS, ad hoc: the export re-signs with the
# distribution certificate and keeps what the profile allows. Innermost bundles first.
/usr/bin/python3 - "$src" "$archive" "$src/.rux-build/settings.json" <<'PY' || { say "stamping entitlements failed"; exit 1; }
import json, os, subprocess, sys
src, archive, settings = sys.argv[1:]
ents = {}
for t in json.load(open(settings)):
    b = t["buildSettings"]
    if b.get("WRAPPER_NAME") and b.get("CODE_SIGN_ENTITLEMENTS"):
        p = os.path.realpath(os.path.join(b.get("PROJECT_DIR", src), b["CODE_SIGN_ENTITLEMENTS"]))
        if not p.startswith(os.path.realpath(src) + "/"):
            sys.exit(f"{t['target']}: entitlements outside the repo: {p}")
        ents[b["WRAPPER_NAME"]] = p
bundles = []
for root, dirs, _ in os.walk(os.path.join(archive, "Products")):
    for d in dirs:
        if d.endswith((".app", ".appex")):
            bundles.append(os.path.join(root, d))
for b in sorted(bundles, key=lambda p: -p.count("/")):
    name = os.path.basename(b)
    args = ["codesign", "-f", "-s", "-"]
    if name in ents:
        args += ["--entitlements", ents[name]]
    print(f"{name}: {os.path.relpath(ents[name], src) if name in ents else 'no entitlements'}")
    subprocess.run(args + [b], check=True, capture_output=True)
PY

echo "== signing and uploading to App Store Connect"
cat > "$RUX_WORK/export.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>method</key><string>app-store-connect</string>
<key>destination</key><string>upload</string>
<key>signingStyle</key><string>automatic</string>
<key>teamID</key><string>$team</string>
<key>manageAppVersionAndBuildNumber</key><true/>
<key>testFlightInternalTestingOnly</key><false/>
</dict></plist>
EOF
xcodebuild -exportArchive -archivePath "$archive" -exportPath "$RUX_WORK/export" -exportOptionsPlist "$RUX_WORK/export.plist" "${auth[@]}" 2>&1 \
  | grep -v 'SimService\|Logging connecton\|^\s*$\|IDEDistributionLogging' | tail -25 | tee "$RUX_WORK/export.log" || true
grep -q 'EXPORT SUCCEEDED\|Upload succeeded\|Uploaded' "$RUX_WORK/export.log" || { say "the upload failed; see the output above"; exit 1; }

info=$(/usr/bin/python3 - "$RUX_WORK/export/DistributionSummary.plist" <<'PY' 2>/dev/null || true
import plistlib, sys
d = plistlib.load(open(sys.argv[1], "rb"))
for name, items in d.items():
    for it in items:
        print(f"{name}: version {it.get('versionNumber', '?')} ({it.get('buildNumber', '?')})"); break
    break
PY
)
{
  echo "Uploaded $scheme to TestFlight${info:+: $info}${RUX_GIT_COMMIT:+, from ${RUX_GIT_COMMIT:0:8}}."
  echo "App Store Connect processes it for 5-15 minutes; then it's in TestFlight for internal testers."
} > "$RUX_RESULT"
cat "$RUX_RESULT"
