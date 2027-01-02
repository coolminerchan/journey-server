#!/bin/sh
# Keep the lock in the foreground Node process. A second start or maintenance
# command exits 73 without touching the world, even during initialization.
set -eu
umask 077
CDPATH='' cd -P -- "$(dirname -- "$0")"
for tool in node python3 flock; do
    if ! command -v "$tool" >/dev/null 2>&1; then
        echo "Missing $tool. See docs/linux.md" >&2
        exit 1
    fi
done
node -e 'if (Number(process.versions.node.split(".")[0]) < 24) process.exit(1)' || {
    echo "Node.js 24 or newer is required" >&2
    exit 1
}
python3 -I -B -S -c 'import sqlite3,sys; sys.exit(sys.version_info < (3, 11))' || {
    echo "Python 3.11 or newer with sqlite3 is required" >&2
    exit 1
}
exec flock --exclusive --nonblock --conflict-exit-code 73 --no-fork . node resources/app/linux-server.mjs "$@"
