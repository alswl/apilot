#!/usr/bin/env python3
"""Verify the minimum system and toolchain of shipped Go executables."""
from pathlib import Path
import re
import subprocess
import sys


def verify(path):
    target = subprocess.check_output(['/usr/bin/vtool', '-show-build', path], text=True)
    info = subprocess.check_output(['go', 'version', '-m', path], text=True)
    if not re.search(r'^\s*minos\s+12\.0(?:\.0)?\s*$', target, re.M):
        raise ValueError(f'{path}: expected macOS 12.0 deployment target\n{target}')
    if (not info.splitlines()[0].endswith(': go1.26.11-X:jsonv2')
            or not all(f'\tbuild\t{setting}\n' in info for setting in
                       ('GOOS=darwin', 'CGO_ENABLED=1', 'GOEXPERIMENT=jsonv2'))):
        raise ValueError(f'{path}: expected Go 1.26.11, jsonv2 and CGO\n{info}')
    sdk = re.search(r'^\s*sdk\s+(\S+)', target, re.M)
    if not sdk:
        raise ValueError(f'{path}: missing SDK in Mach-O load command')
    print(f'{path}: macOS minos 12.0, SDK {sdk[1]}, Go 1.26.11 with jsonv2 and CGO')


if __name__ == '__main__':
    try:
        for path in map(Path, sys.argv[1:]):
            verify(path)
    except (OSError, ValueError, subprocess.CalledProcessError) as err:
        raise SystemExit(f'verify-macos-target: {err}') from None
