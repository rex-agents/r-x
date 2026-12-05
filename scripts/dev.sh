#!/usr/bin/env bash
# make dev: a development authority from this checkout, live-reloading, beside the installed one.
#   - Its own home (RUX_HOME, default ~/.rux-dev): its own workspaces, threads, members, keys and
#     authority.url/socket, so the release keeps ~/.rux and keeps running.
#   - Its own ports (DEV_PORT, default 7800): web app :7800, runner :7801, review hosts :7802 and
#     :7803, quorum :7810. The release keeps 7700, 7701, 7702, 7703 and 7710.
#   - web/ (the /next app): Vite's dev server (VITE_PORT, default 5173); the authority forwards
#     /next/ to it (RUX_NEXT_DEV, internal/rux/next_dev.go), so :7800/next/ hot-reloads.
#   - Go: gow rebuilds and restarts the authority whenever a .go file changes.
# Shared with the release: ~/.rux/harness.json (the coding agents' settings) and rox's guests.
# Talk to the dev authority from a shell with RUX_HOME=~/.rux-dev rux ...
# Ctrl+C stops both halves. Extra arguments go to the authority. Needs gow: make dev-install.
set -euo pipefail
cd "$(dirname "$0")/.."

RUX_HOME="${RUX_HOME:-$HOME/.rux-dev}"
export RUX_HOME="${RUX_HOME/#\~/$HOME}" # make dev DEV_HOME=~/x passes the ~ through unexpanded
DEV_PORT="${DEV_PORT:-7800}"
VITE_PORT="${VITE_PORT:-5173}"
if [ "$RUX_HOME" = "$HOME/.rux" ]; then
  echo "dev: RUX_HOME is the release's home ($RUX_HOME); use another directory" >&2
  exit 1
fi
mkdir -p "$RUX_HOME"

GOW="$(command -v gow || true)"
[ -n "$GOW" ] || GOW="$(go env GOBIN)/gow"
[ -x "$GOW" ] || GOW="$(go env GOPATH)/bin/gow"
if [ ! -x "$GOW" ]; then
  echo "dev: gow isn't installed. Run: make dev-install" >&2
  exit 1
fi
[ -d web/node_modules ] || (cd web && npm install)

busy() { lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1; }
for p in "$DEV_PORT" $((DEV_PORT + 1)) $((DEV_PORT + 2)) $((DEV_PORT + 3)) $((DEV_PORT + 10)) "$VITE_PORT"; do
  if busy "$p"; then
    echo "dev: port $p is in use (another make dev?). Pick other ports: make dev DEV_PORT=7900 VITE_PORT=5174" >&2
    exit 1
  fi
done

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

# The runner that container and Linux VM guests run: go run's binary lives in Go's build cache
# with no rux-linux-ARCH beside it, and a development build has no release to download one from,
# so build it into the dev home and serve it with --runner-bin. A second gow rebuilds it on every
# Go change; the authority sees the new binary and upgrades connected runners.
RUNNER_ARCH="$(go env GOARCH)"
RUNNER="$RUX_HOME/bin/rux-linux-$RUNNER_ARCH"
mkdir -p "$RUX_HOME/bin"
echo "dev: building the guest runner ($RUNNER)"
GOOS=linux GOARCH="$RUNNER_ARCH" CGO_ENABLED=0 go build -o "$RUNNER" ./cmd/rux
(GOOS=linux GOARCH="$RUNNER_ARCH" CGO_ENABLED=0 exec "$GOW" -r=false -e=go,mod -w=cmd -w=internal -w=go.mod \
  build -o "$RUNNER" ./cmd/rux </dev/null) &
pids+=($!)

echo "dev: http://127.0.0.1:$DEV_PORT/next/ (home $RUX_HOME; web from Vite on :$VITE_PORT, Go restarted by gow)"
echo "dev: the CLI against it: RUX_HOME=$RUX_HOME rux ..."
RUX_NEXT_DEV="http://127.0.0.1:$VITE_PORT" "$GOW" -r=false -e=go,mod -w=cmd -w=internal -w=go.mod \
  run ./cmd/rux authority start --foreground --runner-bin "$RUNNER" \
    --listen "127.0.0.1:$DEV_PORT" --runner-listen "0.0.0.0:$((DEV_PORT + 1))" \
    --review-listen "127.0.0.1:$((DEV_PORT + 2))" --review-public-listen "127.0.0.1:$((DEV_PORT + 3))" \
    --quorum-listen "127.0.0.1:$((DEV_PORT + 10))" \
    "$@" </dev/null &
pids+=($!)

# Until any part exits (macOS's bash 3.2 has no wait -n); the trap then stops the others.
alive() { for p in "${pids[@]}"; do kill -0 "$p" 2>/dev/null || return 1; done; }
while alive; do sleep 1; done
