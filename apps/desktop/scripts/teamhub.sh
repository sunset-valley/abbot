#!/bin/sh
# Runs the bundled teamhub CLI with the Node built into Linger.
dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
app="$dir/../../../../MacOS/Linger"
[ -x "$app" ] || app="$dir/../../../../linger"
[ -x "$app" ] || app="${LINGER_NODE:-node}"
script="$dir/teamhub.js"
ELECTRON_RUN_AS_NODE=1 exec "$app" --use-env-proxy "$script" "$@"
