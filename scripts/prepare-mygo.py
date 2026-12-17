#!/usr/bin/env python3
"""Materialize the pinned MyGo source with Apilot's Go 1.26 patch."""
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import shutil
import subprocess
import tempfile
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]
MODULE = 'github.com/egoist/mygo'
VERSION = 'v0.8.4-0.20261111042631-b4882ccc2592'
DEST = ROOT / 'tmp/mygo-compat-b4882ccc2592-ff2773b4'
PATCH = ROOT / 'packaging/mygo/go126.patch'
PATCH_SHA = 'ff2773b4e5e5887549e0d56552731c45ddd0ae78a8209f290ace8e30b2257915'
ZIP_SHA = 'b8131b7c2167c3a39773eb7aa508d231f796e695f08e3cfdcb11509c89d782d0'
TREE_SHA = '9065e45d8fbccb744aa60bfdcd160efdffbc5118b5e7fd203955b6a1a3e37109'


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def verify_tree(tree):
    digest = hashlib.sha256()
    for path in sorted(tree.rglob('*')):
        if path.is_symlink():
            raise ValueError(f'Unexpected symlink: {path}')
        if path.is_file():
            digest.update(path.relative_to(tree).as_posix().encode() + b'\0')
            digest.update(hashlib.sha256(path.read_bytes()).digest())
    if digest.hexdigest() != TREE_SHA:
        raise ValueError(f'MyGo compatibility tree failed verification: {tree}')


def extract(archive, tree):
    prefix = f'{MODULE}@{VERSION}/'
    with ZipFile(archive) as bundle:
        for member in bundle.infolist():
            relative = PurePosixPath(member.filename.removeprefix(prefix))
            if not member.filename.startswith(prefix) or relative.is_absolute() or '..' in relative.parts:
                raise ValueError(f'Unexpected module archive path: {member.filename}')
            path = tree / relative
            if member.is_dir():
                path.mkdir(parents=True, exist_ok=True)
            else:
                path.parent.mkdir(parents=True, exist_ok=True)
                with bundle.open(member) as src, path.open('xb') as dst:
                    shutil.copyfileobj(src, dst)


def main():
    env = dict(os.environ, GOTOOLCHAIN='local', GOWORK='off')
    version = subprocess.check_output(['go', 'env', 'GOVERSION'], env=env, text=True).strip()
    if version.split('-X:', 1)[0] != 'go1.26.11':
        raise ValueError(f'Expected Go 1.26.11, got {version}')
    if digest(PATCH) != PATCH_SHA:
        raise ValueError('MyGo compatibility patch failed SHA-256 verification')
    if DEST.is_symlink():
        raise ValueError(f'Unexpected symlink: {DEST}')
    if DEST.is_dir():
        verify_tree(DEST)
        return

    DEST.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='mygo-prepare-', dir=DEST.parent) as work:
        work = Path(work)
        checksums = (ROOT / 'desktop/go.sum').read_text().splitlines()
        (work / 'go.mod').write_text('module apilot.local/mygo-prepare\n\ngo 1.26.11\n')
        (work / 'go.sum').write_text(''.join(
            line + '\n' for line in checksums if line.startswith(f'{MODULE} {VERSION} ')
            or line.startswith(f'{MODULE} {VERSION}/go.mod ')))
        download = subprocess.run(['go', 'mod', 'download', '-json', f'{MODULE}@{VERSION}'],
                                  cwd=work, env=env, capture_output=True, text=True)
        result = json.loads(download.stdout or '{}')
        archive = result.get('Zip')
        # Go fetches the zip before reporting its upstream minimum version.
        # Only that error can be accepted, with both locked Go sums and the zip SHA.
        minimum = f'{MODULE}@{VERSION} requires go >= 1.27.3 (running go 1.26.11; GOTOOLCHAIN=local)'
        if (not archive or (download.returncode and result.get('Error') != minimum)
                or f"{MODULE} {VERSION} {result.get('Sum')}" not in checksums
                or f"{MODULE} {VERSION}/go.mod {result.get('GoModSum')}" not in checksums
                or digest(Path(archive)) != ZIP_SHA):
            raise ValueError('MyGo archive verification failed: ' + (download.stderr.strip() or str(result.get('Error'))))
        tree = work / 'source'
        tree.mkdir()
        extract(archive, tree)
        subprocess.run(['patch', '-t', '-F', '0', '-p1', '-i', PATCH], cwd=tree, check=True)
        subprocess.run(['go', 'mod', 'edit', '-go=1.26.11'], cwd=tree, env=env, check=True)
        verify_tree(tree)
        try:
            tree.rename(DEST)
        except OSError:
            # Another build may have published the same verified tree first.
            if not DEST.is_dir() or DEST.is_symlink():
                raise
            verify_tree(DEST)
    print(f'Prepared MyGo {VERSION} in {DEST.relative_to(ROOT)}')


if __name__ == '__main__':
    try:
        main()
    except (OSError, ValueError, subprocess.CalledProcessError) as err:
        raise SystemExit(f'prepare-mygo: {err}') from None
