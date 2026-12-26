"""Check the rendered width of shared controls across the workbench page plan."""
import argparse
import json
import math
import runpy
from collections import Counter
from pathlib import Path

inventory = runpy.run_path(str(Path(__file__).with_name("score-scroll.py")))
SCENES = {
    "新建会话": "chat", "每日简报": "brief", "所有会话": "library",
    "任务列表": "tasks", "视图表格": "table", "视图看板": "board",
    "任务详情": "detail", "连接观测": "sync", "管理连接": "manage logs",
    "定时任务·计划": "auto", "定时任务·执行历史": "history",
    "定时任务·观察器": "observers", "定时任务·需要关注": "attention",
    "用量·模型": "usage", "用量·会话": "sessions", "用量·同步": "syncusage",
    "设置·AI 助理": "settings prompt removal", "定时任务编辑": "task-edit",
    "观察器编辑": "observer-edit", "任务助理弹窗": "assistant",
    "组件预览·控件": "gallery emptygallery examples", "设置·常规": "general",
    "设置·自动化": "automation", "设置·扩展": "extensions",
    "设置·快捷键": "shortcuts", "设置·命令行工具": "cli",
}


def group_measurements(rows):
    """Equal-width constraints apply only to declared peers in one snapshot."""
    groups = {}
    for row in rows:
        x, w, h, want = (row[k] for k in ("X", "W", "H", "Want"))
        if not all(type(v) in (int, float) and math.isfinite(v) for v in (x, w, h, want)) or min(w, h, want) <= 0:
            raise ValueError("invalid measurement")
        if not row["Label"].strip() or row["Kind"] not in {"action", "filter", "icon", "link", "navigation"}:
            raise ValueError("unclassified control")
        if row.get("Clipped") is not None and type(row["Clipped"]) is not bool:
            raise ValueError("Clipped must be true, false or null")
        name = row.get("Group")
        if name is None:
            continue
        if row["Kind"] != "action" or not isinstance(name, str) or not name.strip():
            raise ValueError("Group requires a nonempty name and action buttons only")
        groups.setdefault(name, []).append(row)

    result = {}
    for name, members in groups.items():
        if len(members) < 2:
            raise ValueError(f"{name}: an equal-width group needs at least two actions")
        widths = [row["W"] for row in members]
        result[name] = {"target": max(64, max(row["Want"] for row in members)),
                        "spread": max(widths) - min(widths), "members": members}
    return result


def identities(rows):
    return Counter((r["Kind"], r["Label"], r.get("Group")) for r in rows)


def failures(row, width, group=None):
    kind = row["Kind"]
    x, w, h, want = (row[k] for k in ("X", "W", "H", "Want"))
    errors = []
    if row.get("Clipped"):
        errors.append("clipped")
    if x < -1 or x + w > width + 1:
        errors.append("outside")
    if min(w, h) < 28:
        errors.append("target")
    if kind == "navigation":
        if abs(h - 32) > 1:
            errors.append("row height")
    else:
        if kind == "icon":
            want = 32
        if kind == "action":
            want = group["target"] if group else max(64, want)
            if group and group["spread"] > 1:
                errors.append("unequal")
        tolerance = 1 if kind == "icon" else 3
        if abs(w - want) > tolerance:
            errors.append("stretch" if w > want else "compression")
        if kind in ("action", "icon") and abs(h - 30) > 1:
            errors.append("height")
    return errors


def score(folder, before=None):
    pages = inventory["template"]()["pages"]
    if set(pages) != set(SCENES):
        raise ValueError("update the button scene map for the current inventory")
    results = {}
    for page, plan in pages.items():
        failed, pending, counts, groups = {}, [], Counter(), {}
        clipping = {"measured": 0, "unmeasured": 0, "clipped": 0}
        cases = [f"{case}-{scene}.json" for case in inventory["cases"](plan)
                 for scene in SCENES[page].split()]
        for case in cases:
            path = folder / case
            rows = json.loads(path.read_text()) if path.exists() else None
            if not rows:
                pending.append(case)
                continue
            targets = group_measurements(rows)
            if targets:
                groups[case] = targets
            if before:
                old = json.loads((before / case).read_text())
                group_measurements(old)
                if identities(old) != identities(rows):
                    raise ValueError(f"{case}: changed controls or groups, reconcile samples first")
            width = int(case.split("x", 1)[0].split("-")[-1])
            for row in rows:
                counts[row["Kind"]] += 1
                if row["Kind"] != "icon":
                    clipped = row.get("Clipped")
                    clipping["unmeasured" if clipped is None else "measured"] += 1
                    if clipped:
                        clipping["clipped"] += 1
                reasons = failures(row, width, targets.get(row.get("Group")))
                if reasons:
                    failed.setdefault(case, []).append(dict(row, reasons=reasons))
        passed = len(cases) - len(failed) - len(pending)
        results[page] = dict(score=None if pending else round(100 * passed / len(cases), 2),
                             passed=passed, cases=len(cases), controls=counts,
                             pending=pending, failed=failed, clipping=clipping)
        if groups:
            results[page]["groups"] = groups
    values = [p["score"] for p in results.values()]
    return dict(total=None if None in values else round(sum(values) / len(values), 2),
                pages=results)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("folder", type=Path)
    parser.add_argument("--before", type=Path)
    args = parser.parse_args()
    try:
        result = score(args.folder, args.before)
    except (OSError, ValueError, TypeError, KeyError, AttributeError) as error:
        parser.error(str(error))
    print(json.dumps(result, ensure_ascii=False, indent=2))
