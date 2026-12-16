---
name: apilot-workbench-ui-lint
description: Review Apilot's macOS workbench, score component reuse and native frame consistency per page, and report rubric scores and version comparisons. Invoke explicitly with $apilot-workbench-ui-lint or an explicit request to run the workbench UI lint.
---

# Apilot Workbench UI lint

Run this skill on explicit request. Use the [Apilot UI standard](../../../docs/standards/apilot-macos-ui.md) and the [rubric and report contract](references/rubric.md).

Keep terminal output text-only. Never render screenshots, contact sheets, or image previews inline. Give direct links or absolute paths to the original evidence files. Keep private captures local.

1. Record the commit, reviewed surface and fixture or live mode. Run `make check-workbench` and record its result as supporting evidence.
2. Use the real desktop UI for placement, clipping, discoverability and focus verification. Reproduce the relevant workflows in both languages at the documented viewport sizes. Cite screenshots, a recording, or reproducible steps with observed results. Go tests can support a finding; they cannot establish native visual behavior by themselves.
3. Score each reviewed page, tab and window separately using the [per-page procedure](references/page-scores.md) and [page scorer](scripts/score-pages.py). Always return the component ranking with sample counts, the frame measurement matrix, and evidence for gaps. For a page-only consistency request, lead with these results and omit unrelated acceptance checks. Keep reports outside the repository.
4. For a full review, generate a report skeleton with `python3 scripts/score-workbench-ui.py --template > /tmp/apilot-ui-review.json`. Fill every check. Leave an unavailable test as `not_verified` with the reason. Use `not_applicable` only where the rubric allows it, with a rationale.
5. Score the full report with `python3 scripts/score-workbench-ui.py /tmp/apilot-ui-review.json`. Return the input report path and the scored output with the score, evidence coverage, verdict and check IDs requiring work. Keep the report outside the repository unless the user requests a committed artifact.
6. For UI revisions and before/after reviews, follow the [comparison report template](references/comparison.md). Lead with the requested score comparison, then show one row per changed page and dimension. Keep rubric scores, component adoption and test results separate. Use distinct input and output paths for each version. When there is no comparable baseline, show current values and explicitly mark missing comparisons.
