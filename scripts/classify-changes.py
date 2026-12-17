#!/usr/bin/env python3
"""Conservative change classification. Diff errors always require full checks."""
import argparse
import os
from pathlib import PurePosixPath
import subprocess

DOC_ROOTS = {'README.md', 'GLOSSARY.md', 'LICENSE', 'LICENSE.md'}
DOC_SUFFIXES = {'.md', '.png', '.jpg', '.jpeg', '.svg', '.webp'}

def requires_full(paths, event, baseline_available):
    if event in ('tag', 'workflow_dispatch') or not baseline_available or not paths:
        return True
    return any(path not in DOC_ROOTS and not (
        path.startswith('docs/')
        and PurePosixPath(path).suffix.lower() in DOC_SUFFIXES
    ) for path in paths)

def requires_pi_smoke(paths, event, baseline_available):
    if event != 'pull_request':
        return False
    return not baseline_available or any(
        path in {'packaging/darwin/pi_runtime.py', 'packaging/darwin/finalize-connectors.py', 'scripts/verify-built-app.py'}
        or path in {'.tool-versions', 'Makefile', 'hack/project.mk', 'core/go.mod', 'desktop/go.mod',
                    'scripts/prepare-mygo.py', 'scripts/verify-macos-target.py', 'scripts/verify-build-revision.py'}
        or path.startswith(('packaging/darwin/pi/', 'packaging/mygo/'))
        for path in paths
    )

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--event', default=os.environ.get('GITHUB_EVENT_NAME', ''))
    parser.add_argument('--base', default='')
    args = parser.parse_args()
    event = 'tag' if os.environ.get('GITHUB_REF', '').startswith('refs/tags/') else args.event
    paths = []
    valid = False
    if args.base and set(args.base) != {'0'}:
        try:
            base = args.base
            if event == 'pull_request':
                base = subprocess.check_output(['git', 'merge-base', '--', base, 'HEAD'], text=True).strip()
            raw = subprocess.check_output(['git', 'diff', '--no-renames', '--name-only', '-z', base, 'HEAD', '--'])
            paths = [os.fsdecode(p) for p in raw.split(b'\0') if p]
            valid = True
        except subprocess.CalledProcessError:
            pass
    full = requires_full(paths, event, valid)
    pi_smoke = requires_pi_smoke(paths, event, valid)
    result = f'full={str(full).lower()}\npi_smoke={str(pi_smoke).lower()}\n'
    print(result, end='')
    if output := os.environ.get('GITHUB_OUTPUT'):
        with open(output, 'a') as f:
            f.write(result)

if __name__ == '__main__':
    main()
