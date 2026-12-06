#!/bin/bash
# Build a commit-stamped development package from a clean checkout.
set -euo pipefail
cd "$(dirname "$0")/../.."

if [ -n "$(git status --porcelain)" ]; then
  echo 'Development packaging requires a clean checkout.' >&2
  exit 1
fi

work=$(mktemp -d)
cp desktop/mygo.json "$work/mygo.json"
cp core/pkg/common/version.go "$work/version.go"
restore_version() {
  cp "$work/mygo.json" desktop/mygo.json
  cp "$work/version.go" core/pkg/common/version.go
}
trap 'restore_version; rm -rf "$work"' EXIT

version=$(python3 - "$(git rev-parse --short=12 HEAD)" <<'PY'
import json, re, sys
from pathlib import Path

config_path = Path('desktop/mygo.json')
source_path = Path('core/pkg/common/version.go')
config = json.loads(config_path.read_text())
source = source_path.read_text()
base = re.split('[-+]', config['version'], maxsplit=1)[0]
assert re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+', base), 'Expected a semantic version'
version = f'{base}-dev.g{sys.argv[1]}'
declaration = f'const Version = "{config["version"]}"'
assert declaration in source, 'App and CLI source versions disagree'

config['version'] = version
config['macos'].setdefault('infoPlist', {}).update({
    'CFBundleVersion': base,
    'CFBundleShortVersionString': base,
})
config_path.write_text(json.dumps(config, indent=2) + '\n')
source_path.write_text(source.replace(declaration, f'const Version = "{version}"', 1))
print(version)
PY
)
make app MYGO_BUILD_FLAGS=-skip-notarize
restore_version
packaging/darwin/package-downloads.sh "$version"
