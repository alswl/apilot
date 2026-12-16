"""Measure row and column drift in Apilot 2x heatmap captures."""
import itertools
import json
from pathlib import Path
import struct
import subprocess
import sys


def spans(positions):
    result = []
    for _, group in itertools.groupby(enumerate(positions), lambda pair: pair[1] - pair[0]):
        run = [index for _, index in group]
        result.append((run[0], run[-1]))
    return result


def measure(path):
    with path.open("rb") as stream:
        width, height = struct.unpack(">II", stream.read(24)[16:])
    if (width, height) not in {(2380, 1460), (1720, 1160), (1360, 1160)}:
        raise ValueError("expected 2x workbench content capture")
    data = subprocess.check_output(["magick", str(path.resolve()), "-depth", "8", "rgb:-"], timeout=15)
    if len(data) != width * height * 3:
        raise ValueError("unexpected image size")
    left, right = 500, width - 24
    content = [data[(y * width + left)*3:(y * width + right)*3] for y in range(height)]
    bands = spans(y for y, line in enumerate(content) if line.count(b"\xff"*3) < right-left)
    rows = []
    for top, bottom in bands:
        if not 34 <= bottom-top+1 <= 38:
            continue
        # Project all rows to include both filled cells and hollow placeholders.
        occupied = [x for x in range(right-left) if any(
            line[x*3:x*3+3] != b"\xff"*3 for line in content[top:bottom+1])]
        columns = spans(occupied)
        if len(columns) == 24:
            rows.append((top, bottom, columns))
    if len(rows) != 7:
        raise ValueError(f"expected seven 24-cell rows, found {len(rows)}")
    edges = [[edge for pair in columns for edge in pair] for _, _, columns in rows]
    drift = max(max(group)-min(group) for group in zip(*edges))
    gaps = [b[0]-a[1]-1 for a, b in zip(rows, rows[1:])]
    return {"edge_drift_px": drift, "row_gaps_px": gaps,
            "passed": drift <= 1 and all(abs(gap-6) <= 1 for gap in gaps)}


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("usage: check-heatmap.py CAPTURE_DIRECTORY")
    results = {}
    for locale in ("zh-Hans", "en"):
        for width in (680, 860, 1190):
            for scene in ("sync", "selected", "missing"):
                name = f"{locale}-{width}-{scene}.png"
                try:
                    results[name] = measure(Path(sys.argv[1]) / name)
                except (OSError, ValueError, struct.error, subprocess.SubprocessError) as error:
                    results[name] = {"passed": None, "error": str(error)}
    states = [row["passed"] for row in results.values()]
    print(json.dumps({"passed": states.count(True), "failed": states.count(False),
                      "pending": states.count(None), "samples": results}, indent=2))
