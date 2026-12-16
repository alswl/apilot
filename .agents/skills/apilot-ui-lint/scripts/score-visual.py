"""Compare measured visual properties across pages with a fixed review plan."""
import argparse
from collections import defaultdict
import json
import math
from pathlib import Path
import struct
import subprocess

DEFAULT = Path(__file__).resolve().parents[1] / "references/visual-plan.json"
SIZES = ((1190, 730), (860, 580), (680, 580))


def unique(pairs):
    result = {}
    for key, value in pairs:
        if not key.strip() or key in result:
            raise ValueError(f"empty or duplicate key: {key}")
        result[key] = value
    return result


def read(path):
    return json.loads(path.read_text(), object_pairs_hook=unique)


def measure_fill(path, width, height, probe, scene):
    """Read the solid fill of a single control in a calibrated 2x content area."""
    if probe == "segment":
        x, y, w, h = {
            "gallery": (0, 0, 1200, 120),
            "task-edit": (0, 220, 1100, 110),
            "observer-edit": (0, 690, 1100, 110),
        }.get(scene, (380, 110, 930, 104))
    elif probe == "navigation":
        x, y, w, h = 16, 104, 340, height * 2 - 170
    elif probe == "settings-navigation":
        x, y, w, h = 0, 0, 320, height * 2
    elif probe == "send":
        y = height * 2 - 260 if scene == "brief" else 180
        x, w, h = width, width, height * 2 - 60 - y
    else:
        raise ValueError("unknown visual probe")
    with path.open("rb") as stream:
        header = stream.read(24)
    if (header[:8] != b"\x89PNG\r\n\x1a\n" or
            header[16:] != struct.pack(">II", width * 2, height * 2)):
        raise ValueError("unexpected 2x capture size")
    pixels = subprocess.check_output(
        ["magick", str(path.resolve()), "-crop", f"{w}x{h}+{x}+{y}", "+repage",
         "-depth", "8", "rgb:-"], stderr=subprocess.PIPE, timeout=15)
    if len(pixels) != w * h * 3:
        raise ValueError("incomplete crop")
    candidates = []
    for color in ("B5472E", "F7D9CF", "FBF6F4"):
        rgb = bytes.fromhex(color)
        counts = [pixels[i:i+w*3].count(rgb) for i in range(0, len(pixels), w*3)]
        rows = [i for i, count in enumerate(counts) if count >= 6]
        if sum(counts) < 1000 or not rows:
            continue
        if rows[0] == 0 or rows[-1] == h-1 or rows[-1] - rows[0] + 1 != len(rows):
            raise ValueError("clipped or disjoint selection")
        candidates.append({"fill": "#" + color, "solid_height_px": len(rows)})
    if len(candidates) != 1:
        raise ValueError("ambiguous fill, measure manually")
    return candidates[0]


def selected_tab(path, width, height):
    """Measure the selected fill in the calibrated top strip of native captures."""
    with path.open("rb") as stream:
        header = stream.read(24)
    if (header[:8] != b"\x89PNG\r\n\x1a\n" or
            header[16:] != struct.pack(">II", width * 2, height * 2)):
        raise ValueError("expected a matching 2x native PNG")
    pixels = subprocess.check_output(
        ["magick", str(path.resolve()), "-crop", "640x140+380+102", "+repage",
         "-depth", "8", "rgb:-"], stderr=subprocess.PIPE, timeout=15)
    if len(pixels) != 640 * 140 * 3:
        raise ValueError("incomplete tab crop")
    candidates = []
    for color in ("B5472E", "F7D9CF"):
        rgb = bytes.fromhex(color)
        points = [i // 3 for i in range(0, len(pixels), 3) if pixels[i:i+3] == rgb]
        if len(points) < 1000:
            continue
        top, bottom = points[0] // 640, points[-1] // 640
        if top == 0 or bottom == 139 or len({p // 640 for p in points}) != bottom - top + 1:
            raise ValueError("clipped or disjoint selection")
        candidates.append({"selected.fill": "#" + color,
                           "selected.height_pt": (bottom - top + 1) / 2})
    if len(candidates) != 1:
        raise ValueError("ambiguous selection, measure manually")
    return candidates[0]


def samples(plan):
    if not plan["baseline"].strip() or not plan["roles"]:
        raise ValueError("supply a baseline and roles")
    for role, config in plan["roles"].items():
        if len(config["targets"]) < 2 or not config["checks"]:
            raise ValueError(f"{role}: compare at least two pages with defined checks")
        for page, scenes in config["targets"].items():
            if not isinstance(scenes, list) or not scenes or len(set(scenes)) != len(scenes):
                raise ValueError(f"{page}: supply distinct scenes")
            for scene in scenes:
                if not scene.strip() or "/" in scene:
                    raise ValueError("invalid scene")
                for locale in ("zh-Hans", "en"):
                    window = plan.get("windows", {}).get(scene)
                    for width, height in ([window] if window else SIZES):
                        prefix = locale if window else f"{locale}-{width}"
                        yield role, page, f"{prefix}-{scene}.png", width, height, scene


def template(plan, captures):
    data = {"build": "", "plan": plan, "samples": {}}
    for role, page, name, width, height, scene in samples(plan):
        config = plan["roles"][role]
        row = {"evidence": "", "values": dict.fromkeys(config["checks"])}
        data["samples"].setdefault(role, {}).setdefault(page, {})[name] = row
        if captures and config.get("probe"):
            path = captures / name
            try:
                if config["probe"] == "selected-tab-2x":
                    measured = selected_tab(path, width, height)
                else:
                    measured = measure_fill(path, width, height, config["probe"], scene)
                row["evidence"] = str(path.resolve())
                for key in row["values"]:
                    row["values"][key] = measured.get(key)
            except (OSError, ValueError, subprocess.SubprocessError) as error:
                row["reason"] = str(error)
    return data


def summarize(values):
    passed = values.count(True)
    missing = values.count(None)
    return {"passed": passed, "expected": len(values), "pending": missing,
            "coverage": round(100 * (len(values) - missing) / len(values), 1),
            "score": None if missing else round(100 * passed / len(values), 1),
            "verdict": "failed" if False in values else "pending" if missing else "passed"}


def valid(value):
    if isinstance(value, str):
        return bool(value.strip())
    return type(value) in (int, float) and math.isfinite(value)


def score(plan, data):
    if not data["build"].strip() or data["plan"] != plan:
        raise ValueError("record the build and use the matching baseline")
    groups = {key: defaultdict(list) for key in ("pages", "roles", "properties")}
    issues = []
    total = []
    for role, page, name, _, _, _ in samples(plan):
        row = data["samples"].get(role, {}).get(page, {}).get(name, {})
        for check, expected in plan["roles"][role]["checks"].items():
            value = row.get("values", {}).get(check)
            if not valid(expected) or (value is not None and not valid(value)):
                raise ValueError(f"{check}: supply a finite number or a nonempty string")
            ok = None
            if value is not None and row.get("evidence", "").strip():
                ok = value == expected
            total.append(ok)
            groups["pages"][page].append(ok)
            groups["roles"][role].append(ok)
            groups["properties"][check].append(ok)
            if ok is not True:
                issues.append({"role": role, "page": page, "sample": name, "check": check,
                               "expected": expected, "actual": value,
                               "status": "pending" if ok is None else "failed",
                               "evidence": row.get("evidence"), "reason": row.get("reason")})
    result = {"build": data["build"], "baseline": plan["baseline"],
              "summary": summarize(total)}
    for group, entries in groups.items():
        result[group] = {key: summarize(values) for key, values in entries.items()}
    result["issues"] = issues
    return result


def markdown(result, plan):
    def rating(row):
        return "待验证" if row["score"] is None else str(row["score"])

    total = result["summary"]
    lines = [
        f'## 视觉一致性总分 {rating(total)}',
        "",
        f'{result["baseline"]} · {total["passed"]}/{total["expected"]} · 覆盖率 {total["coverage"]}%',
        "",
        "| 页面 | 采样对象 | 通过 / 计划 | 覆盖率 | 待验证 | 得分 |",
        "|---|---|---:|---:|---:|---:|",
    ]
    for page, row in result["pages"].items():
        roles = [name for name, role in plan["roles"].items() if page in role["targets"]]
        lines.append(f'| {page} | {"、".join(roles)} | {row["passed"]}/{row["expected"]} | '
                     f'{row["coverage"]}% | {row["pending"]} | {rating(row)} |')
    lines.extend(["", result["build"]])
    return "\n".join(lines)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--plan", type=Path, default=DEFAULT)
    parser.add_argument("--captures", type=Path)
    parser.add_argument("--build")
    parser.add_argument("--markdown", action="store_true", help="print total and per-page scores")
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--template", action="store_true")
    source.add_argument("--report", type=Path)
    args = parser.parse_args()
    try:
        plan = read(args.plan)
        if args.template:
            if args.markdown:
                parser.error("--markdown requires --report")
            result = template(plan, args.captures)
            result["build"] = args.build or ""
        else:
            if args.captures or args.build:
                parser.error("--captures and --build require --template")
            result = score(plan, read(args.report))
    except (ValueError, OSError, TypeError, AttributeError, KeyError) as error:
        parser.error(str(error))
    if args.markdown:
        print(markdown(result, plan))
    else:
        print(json.dumps(result, ensure_ascii=False, indent=2, allow_nan=False))
