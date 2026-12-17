"""Score recorded native scrolling observations by page and viewport."""
import argparse
import json
from pathlib import Path

REFERENCES = Path(__file__).resolve().parents[1] / "references"
CHECKS = ("target", "anchors", "boundary", "reachability", "return")
SIZES = ("1190x730", "860x580", "680x580")


def template():
    inventory = json.loads((REFERENCES / "page-roles.json").read_text())["roles"]
    pages = {}
    for page in inventory:
        sizes = SIZES
        if page.startswith("设置·"):
            sizes = ("750x550", "520x420")
        elif page in ("定时任务编辑", "观察器编辑"):
            sizes = ("580x540", "480x360")
        elif page == "组件预览·控件":
            sizes = ("1040x710", "660x420")
        pages[page] = {"panes": "", "anchors": "", "sizes": list(sizes)}
    return {"build": "", "pages": pages}


def cases(page):
    sizes = page["sizes"]
    if not isinstance(sizes, list) or not sizes or len(set(sizes)) != len(sizes):
        raise ValueError("provide distinct window sizes")
    for locale in ("zh-Hans", "en"):
        for size in sizes:
            yield f"{locale}-{size}"


def observations(plan):
    return {"plan": plan, "observations": {
        name: {case: {"evidence": "", "checks": dict.fromkeys(CHECKS)}
               for case in cases(page)} for name, page in plan["pages"].items()}}


def score(plan, data):
    if not plan["build"].strip() or not plan["pages"] or data["plan"] != plan:
        raise ValueError("supply a build and a matching nonempty plan")
    pages = {}
    issues = []
    ratios = []
    for name, page in plan["pages"].items():
        if not page["panes"].strip() or not page["anchors"].strip():
            raise ValueError(f"{name}: identify the scroll regions and fixed controls")
        passed = failed = pending = 0
        records = data["observations"].get(name, {})
        for case in cases(page):
            row = records.get(case, {})
            for check in CHECKS:
                value = row.get("checks", {}).get(check)
                if value is not None and type(value) is not bool:
                    raise ValueError(f"{name}/{case}/{check}: use true, false or null")
                if not row.get("evidence", "").strip():
                    value = None
                if value is True:
                    passed += 1
                    continue
                if value is False:
                    failed += 1
                else:
                    pending += 1
                issues.append({"page": name, "case": case, "check": check,
                               "status": "failed" if value is False else "pending",
                               "evidence": row.get("evidence", "")})
        count = passed + failed + pending
        if not pending:
            ratios.append(passed / count)
        pages[name] = {"score": None if pending else round(100 * passed / count, 1),
                       "passed": passed, "expected": count, "failed": failed,
                       "pending": pending, "coverage": round(100 * (count-pending) / count, 1)}
    total = sum(row["expected"] for row in pages.values())
    unknown = sum(row["pending"] for row in pages.values())
    return {"build": plan["build"], "summary": {
        "score": None if unknown else round(100 * sum(ratios) / len(pages), 1),
        "pages": len(pages), "complete": len(ratios),
        "coverage": round(100 * (total-unknown) / total, 1),
        "below_80": [name for name, row in pages.items()
                     if not row["pending"] and row["passed"] * 5 < row["expected"] * 4]},
        "pages": pages, "issues": issues}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--plan", type=Path)
    parser.add_argument("--report", type=Path)
    args = parser.parse_args()
    if args.report and not args.plan:
        parser.error("--report requires --plan")
    try:
        if not args.plan:
            result = template()
        else:
            plan = json.loads(args.plan.read_text())
            result = score(plan, json.loads(args.report.read_text())) if args.report else observations(plan)
    except (OSError, ValueError, TypeError, KeyError, AttributeError) as error:
        parser.error(str(error))
    print(json.dumps(result, ensure_ascii=False, indent=2))
