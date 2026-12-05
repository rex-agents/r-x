#!/usr/bin/env bash
# make dev-tui: rux tui-next from this checkout (go run, so it's always the current code),
# against the development authority that make dev runs (~/.rux-dev, :7800), never the release's.
# It needs make dev running: unlike the release CLI, it won't start an authority itself (that
# would take the release's ports). Extra arguments go to tui-next: make dev-tui ARGS=Code.
set -euo pipefail
cd "$(dirname "$0")/.."

RUX_HOME="${RUX_HOME:-$HOME/.rux-dev}"
export RUX_HOME="${RUX_HOME/#\~/$HOME}"
if [ "$RUX_HOME" = "$HOME/.rux" ]; then
  echo "dev-tui: RUX_HOME is the release's home ($RUX_HOME); use the dev one" >&2
  exit 1
fi

url="$(cat "$RUX_HOME/authority.url" 2>/dev/null || true)"
if [ -z "$url" ] || ! curl -fsS -o /dev/null --max-time 3 "$url/api/me"; then
  echo "dev-tui: no development authority answers in $RUX_HOME${url:+ ($url)}. Start it first: make dev" >&2
  exit 1
fi

echo "dev-tui: rux tui-next against $url (home $RUX_HOME)"
RUX_AUTHORITY_URL="$url" exec go run ./cmd/rux tui-next "$@"
