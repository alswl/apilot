"""Score reviewed component roles and v16 light-mode native frame samples."""
import argparse
import json
from pathlib import Path
import re
import struct
import subprocess

SIZES = ((1190, 730), (860, 580), (680, 580))
CHECKS = ("title_bar", "sidebar_width", "status_bar", "sidebar_color", "selection")


def template():
    sample = json.loads((Path(__file__).resolve().parents[1] /
                         "references/page-roles.json").read_text())
    pages = {}
    for name, roles in sample["roles"].items():
        pages[name] = {"evidence": "", "roles": dict.fromkeys(roles, "unverified")}
    return {"commit": "", "build": "", "pages": pages, "frames": sample["frames"]}


def measure(path, width, height):
    with path.open("rb") as stream:
        header = stream.read(24)
    w, h = width * 2, height * 2
    if (header[:8] != b"\x89PNG\r\n\x1a\n" or
            header[16:] != struct.pack(">II", w, h)):
        raise ValueError(f"expected {w}x{h} PNG")
    data = subprocess.check_output(
        ["magick", str(path.resolve()), "-depth", "8", "rgb:-"],
        stderr=subprocess.PIPE, timeout=15)
    if len(data) != w * h * 3:
        raise ValueError("unexpected RGB size")

    def pixel(x, y):
        i = (x + w * y) * 3
        return data[i:i + 3].hex()

    side, border = "fbf5f4", "d2c2c7"
    rows = range(102, h - 62)
    selected = [y for y in rows if pixel(36, y) == "f7d9cf"]
    return {
        "title_bar": pixel(5, 99) == "ffffff" and pixel(5, 100) == pixel(5, 101) == border,
        "sidebar_width": (pixel(375, 120) == side and pixel(376, 120) ==
                          pixel(377, 120) == border and pixel(378, 120) == "ffffff"),
        "status_bar": (pixel(5, h-63) == side and pixel(5, h-62) ==
                       pixel(5, h-61) == border and pixel(5, h-60) == "fcf9f7"),
        "sidebar_color": all(pixel(5, y) == side for y in rows),
        "selection": len(selected) == 62 and selected[-1] - selected[0] == 61,
    }


def frame_scores(directory, scene):
    counts = dict.fromkeys(CHECKS, 0)
    results, missing = {}, {}
    for locale in ("zh-Hans", "en"):
        for width, height in SIZES:
            name = f"{locale}-{width}-{scene}.png"
            try:
                if not directory:
                    raise ValueError("no capture directory")
                checks = measure(directory / name, width, height)
            except (OSError, ValueError, subprocess.SubprocessError) as err:
                missing[name] = str(err)
                continue
            results[name] = checks
            for key, ok in checks.items():
                counts[key] += ok
    return {"verified": len(results), "expected": 6, "passes": counts,
            "score": None if missing else round(sum(counts.values()) * 100 / 30, 1),
            "samples": results, "missing": missing}


def unique(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("duplicate page, role or field")
    return obj


def score(report, directory):
    if not re.fullmatch("[0-9a-f]{40}", report["commit"]) or not report["build"].strip():
        raise ValueError("record commit and build")
    ranking = []
    for name, page in report["pages"].items():
        roles = page["roles"]
        if not name.strip() or not page["evidence"].strip() or not isinstance(roles, dict):
            raise ValueError(f"{name}: provide evidence or explain missing samples")
        if any(not key.strip() for key in roles) or set(roles.values()) - {
                "shared", "native", "custom", "unverified"}:
            raise ValueError(f"{name}: invalid role or status")
        shared = list(roles.values()).count("shared")
        complete = roles and "unverified" not in roles.values()
        ranking.append({"page": name, "shared": shared, "sample": len(roles),
                        "score": round(100 * shared / len(roles), 1) if complete else None,
                        "roles": roles, "evidence": page["evidence"]})
    ranking.sort(key=lambda row: (row["score"] is None, -(row["score"] or 0)))
    verified = [row["shared"] / row["sample"] for row in ranking
                if row["score"] is not None]
    passed = sum(value >= 0.8 for value in verified)
    complete = bool(ranking) and len(verified) == len(ranking)
    summary = {
        "total_score": round(100 * sum(verified) / len(verified), 1) if complete else None,
        "minimum_verified": round(100 * min(verified), 1) if verified else None,
        "threshold": 80, "pages": len(ranking), "passed": passed,
        "below": len(verified) - passed, "pending": len(ranking) - len(verified),
        "verdict": "failed" if passed < len(verified) else "passed" if complete else "pending",
    }
    return {"summary": summary, "commit": report["commit"], "build": report["build"], "ranking": ranking,
            "capture_dir": str(directory.resolve()) if directory else None,
            "frames": {name: frame_scores(directory, scene)
                       for name, scene in report["frames"].items()}}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--template", action="store_true")
    source.add_argument("report", nargs="?", type=Path)
    parser.add_argument("--captures", type=Path)
    args = parser.parse_args()
    try:
        result = template() if args.template else score(
            json.loads(args.report.read_text(), object_pairs_hook=unique), args.captures)
    except (OSError, ValueError, KeyError, TypeError, AttributeError) as error:
        parser.error(str(error))
    print(json.dumps(result, ensure_ascii=False, indent=2))
