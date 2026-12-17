#!/bin/bash
# Build a commit-stamped development package in an independent local checkout.
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$(pwd -P)
if [ "$(git rev-parse --show-toplevel)" != "$root" ] || [ -n "$(git status --porcelain)" ]; then
  echo 'Development packaging requires a clean checkout.' >&2
  exit 1
fi

revision=$(git rev-parse HEAD)
version=$(python3 - "$(git rev-parse --short=12 "$revision")" <<'PY'
import json, re, sys
from pathlib import Path

config = json.loads(Path('desktop/mygo.json').read_text())
base = re.split(r'[-+]', config['version'], maxsplit=1)[0]
assert re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+', base), 'Expected a semantic version'
print(f'{base}-dev.g{sys.argv[1]}')
PY
)
case "${APILOT_DIST_DIR:-dist}" in
  /*) output_dir=$APILOT_DIST_DIR ;;
  *) output_dir="$root/${APILOT_DIST_DIR:-dist}" ;;
esac

# Go 1.26 recognizes a Git directory, but not a linked worktree's .git file.
# Use a local clone, with its own .git directory and object store.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR
mkdir -p "$root/tmp"
work=$(mktemp -d "$root/tmp/apilot-dev-source.XXXXXX")
trap 'rm -rf "$work"' EXIT
git clone --no-local --no-checkout --no-tags -- "$root" "$work/source"
git -C "$work/source" checkout --detach "$revision"
cd "$work/source"
test -d .git
test "$(git rev-parse HEAD)" = "$revision"
test -z "$(git status --porcelain)"

export GOTOOLCHAIN=local GOEXPERIMENT=jsonv2
export GOFLAGS="${GOFLAGS:--mod=readonly -trimpath} -buildvcs=true"
export APILOT_BUILD_VERSION="$version" APILOT_DIST_DIR="$output_dir"
make app MYGO_BUILD_FLAGS=-skip-notarize
packaging/darwin/package-downloads.sh "$version" "$revision"
