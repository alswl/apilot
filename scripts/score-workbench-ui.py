#!/usr/bin/env python3
"""Preserve the repository CLI for the self-contained UI lint scorer."""
from pathlib import Path
import runpy


if __name__ == "__main__":
    scorer = Path(__file__).resolve().parents[1] / ".agents/skills/apilot-ui-lint/scripts/score-workbench-ui.py"
    runpy.run_path(str(scorer), run_name="__main__")
