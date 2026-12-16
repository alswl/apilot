"""Score paired workbench decision buttons from light and dark interaction probes."""
import json
import re
import sys
from collections import defaultdict


def luminance(rgb):
    channels = [int(rgb[i:i+2], 16) / 255 for i in (0, 2, 4)]
    linear = [v / 12.92 if v <= 0.04045 else ((v + 0.055) / 1.055)**2.4
              for v in channels]
    return sum(a * b for a, b in zip(linear, (0.2126, 0.7152, 0.0722)))


def contrast(pair):
    low, high = sorted(map(luminance, pair))
    return (high + .05) / (low + .05)


def evaluate(rows):
    groups = defaultdict(list)
    for row in rows:
        groups[row["page"]].append(row)
    if not groups:
        raise ValueError("empty sample")
    pages = {}
    for page, group in groups.items():
        if len(group) != 4:
            raise ValueError(f"{page}: expected two buttons in two themes")
        roles = set()
        for dark in (False, True):
            pair = [r for r in group if r["dark"] is dark]
            if len(pair) != 2 or sorted(r["expected"] for r in pair) not in (
                    ["Action", "Confirm"], ["Action", "Destructive"]):
                raise ValueError(f"{page}: incomplete role pair")
            for r in pair:
                roles.add((r["label"], r["expected"], r["source"], r["actual"]))
                if (not r["label"] or not r["source"] or len(r["states"]) != 4
                        or any(len(s) != 2 or any(not re.fullmatch("[0-9a-fA-F]{6}", c)
                               for c in s) for s in r["states"])
                        or any(type(r[k]) is not bool for k in ("enabledClick", "disabledClick"))):
                    raise ValueError(f"{page}: invalid sample")
        if len(roles) != 2:
            raise ValueError(f"{page}: theme samples differ")
        minimum = min(contrast(s) for r in group for s in r["states"][:3])
        checks = {
            "role": all(r["expected"] == r["actual"] for r in group),
            "geometry": all(r["width"] >= 64 and abs(r["height"] - 30) <= 1 for r in group)
                        and max(r["height"] for r in group) - min(r["height"] for r in group) <= .5,
            "contrast": minimum >= 4.5,
            "feedback": all(len({tuple(s) for s in r["states"][:3]}) == 3 for r in group),
            "activation": all(r["enabledClick"] and not r["disabledClick"]
                              and r["states"][3] != r["states"][0] for r in group),
        }
        pages[page] = dict(score=20 * sum(checks.values()), checks=checks,
                           minContrast=round(minimum, 3))
    return dict(total=round(sum(p["score"] for p in pages.values()) / len(pages), 2),
                samples=len(rows), pages=pages)


if __name__ == "__main__":
    with open(sys.argv[1], encoding="utf-8") as stream:
        print(json.dumps(evaluate(json.load(stream)), indent=2, ensure_ascii=False))
