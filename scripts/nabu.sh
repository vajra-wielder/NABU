#!/usr/bin/env bash
# Runs NABU from this source code, with the Go pinned in requisites/
# (fetched once if missing): no Go to install, nothing on the PATH.
#   scripts/nabu.sh protect
#   scripts/nabu.sh prepare --full-text --rebuild
# It works on the NABU-test folder beside the source code, as the tests do.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"
GO=""
for g in requisites/toolchains/go1.24.7/bin/go requisites/toolchains/go1.24.7/bin/go.exe; do
	[ -x "$g" ] && GO=$ROOT/$g && break
done
if [ -z "$GO" ]; then
	echo "Go for building NABU is not here yet: fetching it once (about 75 MB)..."
	scripts/fetch-requisites.sh
	for g in requisites/toolchains/go1.24.7/bin/go requisites/toolchains/go1.24.7/bin/go.exe; do
		[ -x "$g" ] && GO=$ROOT/$g && break
	done
fi
[ -n "$GO" ] || { echo "Could not get Go: see scripts/fetch-requisites.sh"; exit 1; }
# A built program, rebuilt only when the source changed (go build caches).
BIN=$ROOT/dist/dev/nabu
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) BIN=$BIN.exe ;; esac
mkdir -p "$ROOT/dist/dev"
GOTOOLCHAIN=local CGO_ENABLED=0 "$GO" build -o "$BIN" ./cmd/nabu
exec "$BIN" "$@"
