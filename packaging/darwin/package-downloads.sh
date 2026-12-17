#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."

app_path=build/darwin-arm64/Apilot.app
output_dir=${APILOT_DIST_DIR:-dist}
version=${1:-$(python3 -c 'import json; print(json.load(open("desktop/mygo.json"))["version"])')}
revision=${2:-$(git rev-parse HEAD)}
case "$version" in
  *-dev.g*)
    if [ "${version##*-dev.g}" != "$(git rev-parse --short=12 "$revision")" ]; then
      echo "Development package version $version does not match commit $revision." >&2
      exit 1
    fi
    ;;
esac
if [ "$(uname -s)" != Darwin ] || [ "$(uname -m)" != arm64 ]; then
  echo 'Packaging requires macOS arm64.' >&2
  exit 1
fi

test -d "$app_path"
test -x bin/apilot
python3 scripts/verify-build-revision.py --clean --revision "$revision" "$app_path/Contents/MacOS/Apilot" \
  "$app_path/Contents/Resources/bin/apilot" "$app_path/Contents/Helpers/connectors/apilot-github-issues" bin/apilot
codesign --verify --deep --strict "$app_path"
python3 scripts/verify-bundled-connectors.py "$app_path" --arch arm64
python3 packaging/darwin/pi_runtime.py "$app_path"
lipo "$app_path/Contents/Resources/bin/apilot" -verify_arch arm64
python3 scripts/verify-macos-target.py "$app_path/Contents/MacOS/Apilot" \
  "$app_path/Contents/Resources/bin/apilot" "$app_path/Contents/Helpers/connectors/apilot-github-issues" bin/apilot
for cli in "$app_path/Contents/Resources/bin/apilot" ./bin/apilot; do
  "$cli" version --json | python3 -c 'import json,sys; assert json.load(sys.stdin)["data"]["app_version"] == sys.argv[1], "CLI version does not match the package"' "$version"
done
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT HUP INT TERM
stage="$work/artifacts"
verify_dir="$work/verify"
mkdir "$stage" "$verify_dir"
# Package the image generated from the sealed App.
dmg_path="build/darwin-arm64/apilot-$version-arm64.dmg"
hdiutil verify "$dmg_path"
cp "$dmg_path" "$stage/apilot-macos-arm64.dmg"
ditto -c -k --sequesterRsrc --keepParent "$app_path" "$stage/apilot-macos-arm64.zip"
tar -C bin -czf "$stage/apilot-cli-macos-arm64.tar.gz" apilot

ditto -x -k "$stage/apilot-macos-arm64.zip" "$verify_dir"
codesign --verify --deep --strict "$verify_dir/Apilot.app"
python3 scripts/verify-bundled-connectors.py "$verify_dir/Apilot.app" --arch arm64
python3 packaging/darwin/pi_runtime.py "$verify_dir/Apilot.app"
tar -xzf "$stage/apilot-cli-macos-arm64.tar.gz" -C "$verify_dir"
test -x "$verify_dir/apilot"
python3 scripts/verify-build-revision.py --clean --revision "$revision" "$verify_dir/Apilot.app/Contents/MacOS/Apilot" \
  "$verify_dir/Apilot.app/Contents/Resources/bin/apilot" \
  "$verify_dir/Apilot.app/Contents/Helpers/connectors/apilot-github-issues" "$verify_dir/apilot"
python3 scripts/verify-macos-target.py "$verify_dir/Apilot.app/Contents/MacOS/Apilot" \
  "$verify_dir/Apilot.app/Contents/Resources/bin/apilot" \
  "$verify_dir/Apilot.app/Contents/Helpers/connectors/apilot-github-issues" "$verify_dir/apilot"
"$verify_dir/apilot" version --json | python3 -c 'import json,sys; assert json.load(sys.stdin)["data"]["app_version"] == sys.argv[1], "Archived CLI version does not match the package"' "$version"
python3 - "$version" "$revision" "$stage" "$verify_dir" <<'PY'
import datetime, hashlib, json, platform, subprocess, sys
from pathlib import Path

def command(*args):
    return subprocess.check_output(args, text=True).strip()

if command('git', 'rev-parse', 'HEAD') != sys.argv[2] or command('git', 'status', '--porcelain'):
    raise SystemExit('Source commit or clean state changed during packaging')
verified = Path(sys.argv[4])
info = {
    'version': sys.argv[1],
    'source_commit': sys.argv[2],
    'source_dirty': False,
    'app_binary_sha256': hashlib.sha256((verified / 'Apilot.app/Contents/MacOS/Apilot').read_bytes()).hexdigest(),
    'bundled_cli_sha256': hashlib.sha256((verified / 'Apilot.app/Contents/Resources/bin/apilot').read_bytes()).hexdigest(),
    'connector_binary_sha256': hashlib.sha256((verified / 'Apilot.app/Contents/Helpers/connectors/apilot-github-issues').read_bytes()).hexdigest(),
    'cli_binary_sha256': hashlib.sha256((verified / 'apilot').read_bytes()).hexdigest(),
    'go_version': command('go', 'version'),
    'platform': platform.platform(),
    'architecture': platform.machine(),
    'built_at': datetime.datetime.now(datetime.timezone.utc).isoformat(),
    'signing': 'developer-id' if 'Authority=Developer ID Application:' in subprocess.run(['codesign', '-dvv', 'build/darwin-arm64/Apilot.app'], capture_output=True, text=True, check=True).stderr else 'ad-hoc',
    'notarized': subprocess.run(['xcrun', 'stapler', 'validate', 'build/darwin-arm64/Apilot.app'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0,
}
(Path(sys.argv[3]) / 'build-info.json').write_text(json.dumps(info, indent=2) + '\n')
PY
(
  cd "$stage"
  shasum -a 256 apilot-macos-arm64.dmg apilot-macos-arm64.zip apilot-cli-macos-arm64.tar.gz build-info.json > SHA256SUMS
  shasum -a 256 --check SHA256SUMS
)

mkdir -p "$output_dir"
for artifact in apilot-macos-arm64.dmg apilot-macos-arm64.zip apilot-cli-macos-arm64.tar.gz build-info.json SHA256SUMS; do
  mv "$stage/$artifact" "$output_dir/$artifact"
done
