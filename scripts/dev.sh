#!/usr/bin/env bash
# make dev: the authority on this host at http://127.0.0.1:7700, live-reloading.
#   - web/ (the /next app): Vite's dev server on 127.0.0.1:5173; the authority forwards /next/ to it
#     (RUX_NEXT_DEV, internal/rux/next_dev.go), so :7700/next/ hot-reloads as you edit.
#   - Go: gow rebuilds and restarts the authority whenever a .go file changes.
# It uses the same ~/.rux state as your usual authority, so it stops that one first (start it again
# afterwards with: rux authority start). Ctrl+C stops both halves. Needs gow: make dev-install.
set -euo pipefail
cd "$(dirname "$0")/.."

VITE_PORT="${VITE_PORT:-5173}"
GOW="$(command -v gow || true)"
[ -n "$GOW" ] || GOW="$(go env GOBIN)/gow"
[ -x "$GOW" ] || GOW="$(go env GOPATH)/bin/gow"
if [ ! -x "$GOW" ]; then
  echo "dev: gow isn't installed. Run: make dev-install" >&2
  exit 1
fi
[ -d web/node_modules ] || (cd web && npm install)

if command -v rux >/dev/null && rux authority status >/dev/null 2>&1; then
  echo "dev: stopping the running authority (it holds :7700 and ~/.rux)"
  rux authority stop || true
fi

# Each half runs in its own process group (job control), so stopping it also stops what it started:
# Vite's node, and gow's go run and the authority binary it runs.
set -m
pids=()
cleanup() {
  trap - EXIT INT TERM
  for p in ${pids[@]+"${pids[@]}"}; do kill -TERM -- "-$p" 2>/dev/null || true; done
  wait 2>/dev/null || true
}
trap cleanup EXIT INT TERM

# Background jobs must not read the terminal (it would stop them): stdin is /dev/null, gow's
# hotkeys are off. gow watches only the Go source (not web/node_modules).
(cd web && exec npx vite --host 127.0.0.1 --port "$VITE_PORT" --strictPort --clearScreen false </dev/null) &
pids+=($!)

echo "dev: http://127.0.0.1:7700/next/ (web from Vite on :$VITE_PORT, Go restarted by gow)"
RUX_NEXT_DEV="http://127.0.0.1:$VITE_PORT" "$GOW" -r=false -e=go,mod -w=cmd -w=internal -w=go.mod \
  run ./cmd/rux authority start --foreground "$@" </dev/null &
pids+=($!)

# Until either half exits (macOS's bash 3.2 has no wait -n); the trap then stops the other.
while kill -0 "${pids[0]}" 2>/dev/null && kill -0 "${pids[1]}" 2>/dev/null; do sleep 1; done
