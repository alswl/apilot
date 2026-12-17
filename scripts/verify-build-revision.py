#!/usr/bin/env python3
"""Require the Go VCS metadata to describe the Git checkout being packaged."""
import argparse
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parents[1]


def git(*args):
    return subprocess.check_output(['git', *args], cwd=ROOT, text=True).strip()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--clean', action='store_true', help='require a clean source checkout')
    parser.add_argument('--revision', help='require this commit in the checkout and binaries')
    parser.add_argument('binaries', nargs='+', type=Path)
    args = parser.parse_args()

    revision = git('rev-parse', 'HEAD')
    if args.revision and args.revision != revision:
        raise ValueError(f'Git HEAD {revision} does not match expected {args.revision}')
    modified = bool(git('status', '--porcelain'))
    if args.clean and modified:
        raise ValueError('Packaging requires a clean Git checkout')
    expected = {'vcs': 'git', 'vcs.revision': revision, 'vcs.modified': str(modified).lower()}
    for binary in args.binaries:
        info = subprocess.check_output(['go', 'version', '-m', binary], text=True)
        settings = dict(line.removeprefix('\tbuild\t').split('=', 1)
                        for line in info.splitlines() if line.startswith('\tbuild\t') and '=' in line)
        for key, value in expected.items():
            if settings.get(key) != value:
                raise ValueError(f'{binary}: {key}={settings.get(key, "missing")}, expected {value}')
        print(f'{binary}: vcs.revision={revision} vcs.modified={expected["vcs.modified"]}')


if __name__ == '__main__':
    try:
        main()
    except (ValueError, OSError, subprocess.CalledProcessError) as err:
        raise SystemExit(f'verify-build-revision: {err}') from None
