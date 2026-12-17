#!/usr/bin/env python3
"""Stage and verify the pinned macOS arm64 Pi runtime."""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.request

HERE = Path(__file__).resolve().parent
VERSION = "0.84.1"
SHA256 = "683c84261f40b870b4a7ccf181a48ad6ecd71853b0112d1bb617539530c6121d"
URL = f"https://github.com/earendil-works/pi/releases/download/v{VERSION}/pi-darwin-arm64.tar.gz"
NATIVE = (
    "native/darwin/prebuilds/darwin-arm64/darwin-modifiers.node",
    "node_modules/@mariozechner/clipboard-darwin-arm64/clipboard.darwin-arm64.node",
    "node_modules/@mariozechner/clipboard/clipboard.darwin-arm64.node",
    "pi",
)
NOTICES = ("PI-LICENSE.txt", "BUN-LICENSE.md", "NOTICE.txt")


def digest(path):
    sha256 = hashlib.sha256()
    with path.open("rb") as file:
        for chunk in iter(lambda: file.read(1 << 20), b""):
            sha256.update(chunk)
    return sha256.hexdigest()


def extract(archive, destination):
    if digest(archive) != SHA256:
        raise ValueError("Pi archive SHA-256 does not match the pinned release")
    with tarfile.open(archive, "r:gz") as bundle:
        for member in bundle:
            parts = PurePosixPath(member.name).parts
            if not parts or parts[0] != "pi" or ".." in parts or not (member.isdir() or member.isfile()):
                raise ValueError(f"Invalid Pi archive member: {member.name}")
            path = destination.joinpath(*parts[1:])
            if member.isdir():
                path.mkdir(parents=True, exist_ok=True)
            else:
                path.parent.mkdir(parents=True, exist_ok=True)
                with path.open("xb") as output, bundle.extractfile(member) as source:
                    shutil.copyfileobj(source, output)
                path.chmod(0o755 if parts[1:] == ("pi",) else 0o644)


def verify(runtime):
    data = json.loads((runtime / "apilot-runtime.json").read_text())
    if (data["version"], data["archive_sha256"], data["url"]) != (VERSION, SHA256, URL):
        raise ValueError("Unexpected Pi provenance")
    if set(data["signed_sha256"]) != set(NATIVE):
        raise ValueError("Unexpected Pi native inventory")
    if sorted(p.relative_to(runtime).as_posix() for p in runtime.rglob("*.node")) != sorted(NATIVE[:-1]):
        raise ValueError("Unexpected native modules")
    for name in NATIVE:
        path = runtime / name
        if path.is_symlink() or digest(path) != data["signed_sha256"][name]:
            raise ValueError(f"Pi binary changed: {name}")
        subprocess.run(["/usr/bin/lipo", path, "-verify_arch", "arm64"], check=True)
        subprocess.run(["/usr/bin/codesign", "--verify", "--strict", path], check=True)
    for name in NOTICES:
        if digest(runtime / name) != digest(HERE / "pi" / name):
            raise ValueError(f"Pi notice changed: {name}")
    if sys.platform == "darwin":
        macos = subprocess.check_output(
            ["/usr/sbin/sysctl", "-n", "kern.osproductversion"], text=True, timeout=8,
        ).strip()
        if not re.fullmatch(r"[0-9]+(?:\.[0-9]+)*", macos):
            raise ValueError("Could not verify the macOS product version")
        if int(macos.split(".", 1)[0]) < 13:
            print(f"Pi --version skipped on macOS {macos} (requires 13.0); static integrity and signature checks passed.")
            return
    with tempfile.TemporaryDirectory(prefix="apilot-pi-version-") as work:
        env = {"PATH": "/usr/bin:/bin", "HOME": work, "TMPDIR": work, "PI_OFFLINE": "1", "PI_TELEMETRY": "0"}
        version = subprocess.check_output([runtime / "pi", "--version"], cwd=work, env=env, text=True, timeout=8)
        if version.strip() != VERSION:
            raise ValueError("Unexpected bundled Pi version")


def install(runtime, sign, production):
    runtime.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory(prefix="apilot-pi-archive-") as work:
        override = os.environ.get("APILOT_PI_ARCHIVE")
        archive = Path(override) if override else Path(work) / "pi-darwin-arm64.tar.gz"
        if not override:
            with urllib.request.urlopen(URL, timeout=60) as response, archive.open("xb") as output:
                shutil.copyfileobj(response, output)
        extract(archive, runtime)
    for name in NOTICES:
        shutil.copyfile(HERE / "pi" / name, runtime / name)
    before = {}
    after = {}
    for name in NATIVE:
        path = runtime / name
        before[name] = digest(path)
        flags = ["--entitlements", HERE / "pi" / "jit.plist"] if production and name == "pi" else []
        subprocess.run([*sign, *flags, path], check=True)
        after[name] = digest(path)
    (runtime / "apilot-runtime.json").write_text(json.dumps({
        "version": VERSION, "archive_sha256": SHA256, "url": URL, "upstream_sha256": before, "signed_sha256": after,
    }, indent=2) + "\n")
    verify(runtime)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("app", type=Path)
    args = parser.parse_args()
    verify(args.app.resolve() / "Contents/Resources/pi-runtime")
