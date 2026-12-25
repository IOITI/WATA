#!/bin/bash
# WATA's Go programs (cmd/), built for the server into bin/ (or the folder given), with what each is made of
# (bin/manifest.json).
# package.sh and CI run it before the image is built: the image copies bin/, and the server never compiles.
# Go is the one of the PATH, else the newest of ~/sdk; its version is go.mod's, no other, so that the same
# code gives the same programs wherever they are built.
set -euo pipefail

cd "$(dirname "$0")"
WANTED="go$(sed -n 's/^go //p' go.mod)"

find_go() {
    local found
    for found in "$(command -v go || true)" "$HOME/sdk/$WANTED/bin/go"; do
        if [ -x "$found" ] && [ "$(GOTOOLCHAIN=local "$found" env GOVERSION 2>/dev/null)" = "$WANTED" ]; then
            echo "$found"
            return
        fi
    done
    echo "Error: $WANTED is needed (https://go.dev/dl, unpacked in ~/sdk/$WANTED), and is neither on the PATH nor there." >&2
    return 1
}

GO="$(find_go)"
export GOTOOLCHAIN=local
PATH="$(dirname "$GO"):$PATH" "$GO" run ./internal/tools/programs -o "${1:-bin}"
