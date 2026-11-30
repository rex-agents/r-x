#!/usr/bin/env bash
# rox-simd acceptance test (docs/research/rox-simd-spec.md, "Tests and acceptance").
#
# Run it by hand on a Mac with Xcode, or inside a macOS Xcode guest, as the logged-in GUI user, with nothing
# else driving the simulator:
#
#   scripts/simd-acceptance.sh [DEVICE]        # DEVICE: a name or udid (default "iPhone 17")
#
# It starts its own rox-simd server on a private socket and port, so a running launchd agent doesn't matter.
# Env: SIMD (the rox-simd binary; default tools/rox-simd/build/rox-simd, built with make if missing),
#      PORT (default 7791), OUT (results directory; default a new temp dir), KEEP_BOOTED=1 (skip shutdown).
# Writes $OUT/report.md and $OUT/results.json, plus frames and screenshots. Exits non-zero if a step fails.
set -uo pipefail

cd "$(dirname "$0")/.."
DEVICE=${1:-iPhone 17}
SIMD=${SIMD:-tools/rox-simd/build/rox-simd}
PORT=${PORT:-7791}
OUT=${OUT:-$(mktemp -d /tmp/simd-acceptance.XXXXXX)}
mkdir -p "$OUT"
SOCK="$OUT/sock"
FAILED=0

if [[ ! -x $SIMD ]]; then make rox-simd >/dev/null || exit 1; fi

log() { printf '%s\n' "$*" | tee -a "$OUT/report.md"; }
pass() { log "- ✅ $*"; }
fail() { log "- ❌ $*"; FAILED=1; }
call() { "$SIMD" call --socket "$SOCK" "$1"; }
# json EXPR < response: evaluates a Python expression over the parsed response `d`.
json() { python3 -c "import json,sys; d=json.load(sys.stdin); print($1)"; }
cpu_secs() { ps -o time= -p "$1" | awk -F: '{ s = 0; for (i = 1; i <= NF; i++) s = s * 60 + $i; print s }'; }
now() { python3 -c 'import time; print(time.time())'; }

"$SIMD" serve --socket "$SOCK" --listen "127.0.0.1:$PORT" 2>"$OUT/server.log" &
SERVER=$!
trap 'kill $SERVER 2>/dev/null' EXIT
for _ in $(seq 300); do [[ -S $SOCK ]] && break; sleep 0.1; done

: >"$OUT/report.md"
log "# rox-simd acceptance, $(date -u +%Y-%m-%dT%H:%M:%SZ)"
log ""
log "- macOS $(sw_vers -productVersion) ($(sw_vers -buildVersion)), $(xcodebuild -version | tr '\n' ' ')"
log "- $(sysctl -n machdep.cpu.brand_string), $(sysctl -n hw.ncpu) CPUs, $(( $(sysctl -n hw.memsize) / 1073741824 )) GiB"
log "- $("$SIMD" version)"
log ""
log '```'
"$SIMD" check | tee -a "$OUT/report.md"
log '```'
log ""

# 1. Boot and wait.
log "## 1. Boot"
r=$(call "{\"op\":\"boot\",\"name\":\"$DEVICE\",\"timeout\":240}")
if [[ $(json 'd["ok"]' <<<"$r") == True ]]; then
  UDID=$(json 'd["udid"]' <<<"$r")
  pass "booted $DEVICE ($UDID) in $(json 'd["elapsed_ms"]' <<<"$r") ms, settled: $(json 'd["settled"]' <<<"$r")"
else
  fail "boot: $r"
  exit 1
fi
SIZE=$(call '{"op":"devices"}' | json "[(x['w'], x['h'], x['scale']) for x in d['devices'] if x['udid']=='$UDID'][0]")
log "- screen (w, h, scale): $SIZE"

# 2. Home screen snapshot: app icons are buttons.
log "## 2. Home screen"
call "{\"op\":\"button\",\"udid\":\"$UDID\",\"button\":\"home\"}" >/dev/null
sleep 1
r=$(call "{\"op\":\"snapshot\",\"udid\":\"$UDID\"}")
echo "$r" >"$OUT/home.json"
n=$(json "len([e for e in d.get('elements', []) if e['role']=='button' and e.get('label')])" <<<"$r")
if [[ $n -ge 4 && $(json "any(e.get('label')=='Settings' and e['role']=='button' for e in d['elements'])" <<<"$r") == True ]]; then
  pass "snapshot of $(json 'd["app"].get("bundle")' <<<"$r") lists $n labelled buttons, Settings among them ($(json 'd["elapsed_ms"]' <<<"$r") ms)"
else
  fail "home snapshot: $(head -c 400 <<<"$r")"
fi

# 3. Settings → General → About.
log "## 3. Settings"
call "{\"op\":\"terminate\",\"udid\":\"$UDID\",\"bundle\":\"com.apple.Preferences\"}" >/dev/null 2>&1
r=$(call "{\"op\":\"launch\",\"udid\":\"$UDID\",\"bundle\":\"com.apple.Preferences\"}")
log "- launch: $r"
# A cold launch can take a while in a VM: wait until Settings is the app in front.
for _ in $(seq 15); do
  [[ $(call "{\"op\":\"snapshot\",\"udid\":\"$UDID\"}" | json 'd.get("app", {}).get("bundle")') == com.apple.Preferences ]] && break
  sleep 1
done
# Settings reopens on the page it was on: go back to its root first.
center() { json "' '.join(str(v) for v in [(e['frame']['x'] + e['frame']['w'] // 2, e['frame']['y'] + e['frame']['h'] // 2) for e in d.get('elements', []) if $1][0])" 2>/dev/null; }
for _ in 1 2 3 4; do
  r=$(call "{\"op\":\"snapshot\",\"udid\":\"$UDID\"}")
  back=$(center "e.get('identifier') == 'BackButton'" <<<"$r")
  [[ -z $back ]] && break
  read -r X Y <<<"$back"
  call "{\"op\":\"tap\",\"udid\":\"$UDID\",\"x\":$X,\"y\":$Y}" >/dev/null
  sleep 1
done
xy=$(center "e.get('label') == 'General' and e['role'] == 'button'" <<<"$r")
if [[ -z $xy ]]; then
  fail "no General in Settings: $(head -c 400 <<<"$r")"
else
  read -r X Y <<<"$xy"
  call "{\"op\":\"tap\",\"udid\":\"$UDID\",\"x\":$X,\"y\":$Y}" >/dev/null
  sleep 1
  t0=$(now)
  r=$(call "{\"op\":\"snapshot\",\"udid\":\"$UDID\"}")
  t1=$(now)
  echo "$r" >"$OUT/general.json"
  if [[ $(json "any(e.get('label')=='About' for e in d.get('elements', []))" <<<"$r") == True ]]; then
    pass "tapped General at ($X, $Y); About is present (snapshot $(json 'd["elapsed_ms"]' <<<"$r") ms in the server, $(python3 -c "print(round(($t1-$t0)*1000))") ms end to end)"
  else
    fail "About missing after tapping General at ($X, $Y): $(head -c 400 <<<"$r")"
  fi
fi

# 4. Stream for 10 s while swiping: fps and bytes per second, and the server's CPU.
log "## 4. Stream"
swipes() {
  local end=$(($(date +%s) + $1))
  while [[ $(date +%s) -lt $end ]]; do
    call "{\"op\":\"swipe\",\"udid\":\"$UDID\",\"x1\":600,\"y1\":2000,\"x2\":600,\"y2\":900,\"seconds\":0.4}" >/dev/null
    call "{\"op\":\"swipe\",\"udid\":\"$UDID\",\"x1\":600,\"y1\":900,\"x2\":600,\"y2\":2000,\"seconds\":0.4}" >/dev/null
  done
}
log ""
log "| stream | fps | bytes/s | capture→client p50 / p95 ms | rox-simd CPU (% of a core) |"
log "|---|---|---|---|---|"
for q in "format=jpeg&fps=30" "format=jpeg&fps=30&max_width=600" "format=h264&fps=30" "format=jpeg&fps=1"; do
  c0=$(cpu_secs $SERVER); w0=$(now)
  if [[ $q == *fps=1 ]]; then
    # Idle: still screen, 1 fps cap.
    r=$("$SIMD" watch --listen "127.0.0.1:$PORT" --udid "$UDID" --seconds 10 --query "$q")
  else
    swipes 10 &
    SWIPES=$!
    r=$("$SIMD" watch --listen "127.0.0.1:$PORT" --udid "$UDID" --seconds 10 --query "$q" --dump "$OUT/frame-${q//[&=]/_}.bin")
    wait $SWIPES
  fi
  c1=$(cpu_secs $SERVER); w1=$(now)
  cpu=$(python3 -c "print(round(($c1-$c0)/($w1-$w0)*100))")
  log "| $q | $(json 'round(d["fps"], 1)' <<<"$r") | $(json 'int(d["bytes_per_s"])' <<<"$r") | $(json 'round(d["delay_ms_p50"], 1)' <<<"$r") / $(json 'round(d["delay_ms_p95"], 1)' <<<"$r") | $cpu |"
  echo "$r" >"$OUT/stream-${q//[&=]/_}.json"
done
log ""
[[ -n $(curl -s "127.0.0.1:$PORT/stats" | json 'd["streams"] or ""') ]] && fail "an encoder is still running after its viewers left" ||
  pass "no encoder running after the last viewer left"
c0=$(cpu_secs $SERVER); sleep 5; c1=$(cpu_secs $SERVER)
log "- rox-simd CPU with no viewers: $(python3 -c "print(round(($c1-$c0)/5*100, 1))") % of a core"

# 5. Safari: type into the address bar, press enter.
log "## 5. Safari"
call "{\"op\":\"launch\",\"udid\":\"$UDID\",\"bundle\":\"com.apple.mobilesafari\"}" >/dev/null
sleep 2
# Safari's bar animates in after a launch: look for the address field for a few seconds.
for _ in $(seq 8); do
  r=$(call "{\"op\":\"snapshot\",\"udid\":\"$UDID\",\"interactive_only\":true}")
  xy=$(center "e['role'] == 'textfield'" <<<"$r")
  [[ -n $xy ]] && break
  sleep 1
done
if [[ -z $xy ]]; then
  fail "no address field in Safari: $(head -c 400 <<<"$r")"
else
  read -r X Y <<<"$xy"
  call "{\"op\":\"tap\",\"udid\":\"$UDID\",\"x\":$X,\"y\":$Y}" >/dev/null
  sleep 1.5
  # Latency: type a letter into the focused field and time the frame that shows it.
  r=$("$SIMD" watch --listen "127.0.0.1:$PORT" --udid "$UDID" --query "format=jpeg&fps=30&max_width=600" --latency key --trials 10)
  log "- key → frame at the client (input, iOS redraw, capture, encode, delivery): $(json 'd["touch_to_frame_ms"]' <<<"$r") ms"
  # Clear whatever the probe left in the field (Safari autocompletes "a" to apple.com).
  call "{\"op\":\"key\",\"udid\":\"$UDID\",\"name\":\"a\",\"modifiers\":[\"cmd\"]}" >/dev/null
  call "{\"op\":\"key\",\"udid\":\"$UDID\",\"name\":\"backspace\"}" >/dev/null
  r=$(call "{\"op\":\"text\",\"udid\":\"$UDID\",\"text\":\"naïve\"}")
  [[ $(json 'd["error"]["code"]' <<<"$r") == bad_request ]] && pass "untypable text refused: $(json 'd["error"]["message"]' <<<"$r")" || fail "naïve: $r"
  call "{\"op\":\"text\",\"udid\":\"$UDID\",\"text\":\"example.com\"}" >/dev/null
  call "{\"op\":\"key\",\"udid\":\"$UDID\",\"name\":\"enter\"}" >/dev/null
  sleep 6
  r=$(call "{\"op\":\"screenshot\",\"udid\":\"$UDID\",\"format\":\"png\"}")
  cp "$(json 'd["path"]' <<<"$r")" "$OUT/safari.png" 2>/dev/null
  r=$(call "{\"op\":\"snapshot\",\"udid\":\"$UDID\"}")
  echo "$r" >"$OUT/safari.json"
  if grep -q 'example.com' <<<"$r"; then pass "typed example.com and pressed enter; the page shows it (safari.png)"; else fail "example.com not on screen: $(head -c 400 <<<"$r")"; fi
fi

# 6. Shutdown.
log "## 6. Shutdown"
if [[ ${KEEP_BOOTED:-} == 1 ]]; then
  log "- skipped (KEEP_BOOTED=1)"
else
  r=$(call "{\"op\":\"shutdown\",\"udid\":\"$UDID\"}")
  [[ $(json 'd["ok"]' <<<"$r") == True ]] && pass "shut down" || fail "shutdown: $r"
fi

log ""
log "Results in $OUT. $([[ $FAILED == 0 ]] && echo 'All steps passed.' || echo 'Some steps FAILED.')"
exit $FAILED
