---
name: apilot-ui-lint
description: Review Apilot's macOS workbench, score cross-page visual consistency, pane scrolling, component reuse and native frames, and report rubric scores and version comparisons. Invoke explicitly with $apilot-ui-lint or an explicit request to run the workbench UI lint.
---

# Apilot UI lint

Run on explicit request. Use the bundled [rubric](references/rubric.md), [weights](references/checks.json) and measurement plans. Run all command examples from the directory containing this SKILL.md. Scoring requires Python 3 and the relevant evidence. Pixel measurements also require ImageMagick. No repository checkout is required to score supplied reports. Keep unavailable observations pending.

Keep terminal output text-only. Never render screenshots, contact sheets, or image previews inline. Give direct links or absolute paths to the original evidence files. Keep private captures local.

When paired with `ui-optimize`, use the same native samples for diagnosis and scoring. Record the [interaction and layout evidence](references/rubric.md#原生操作取证) before editing and replay affected scenes after the fix. Keep the existing Apilot theme, window plan and scoring weights.

1. Record the commit, reviewed surface and fixture or live mode. Record the evidence source, language, appearance, viewport and any fixture overrides. Keep engineering checks separate from UI scores.
2. Use the real desktop UI for placement, clipping, discoverability and focus verification. Reproduce the relevant workflows in both languages at the planned sizes (1190 × 730, 860 × 580 and 680 × 580 pt for the main window, with [per-window overrides](references/visual-pages.json)). Cite screenshots, a recording, or reproducible steps with observed results. Go tests can support a finding; they cannot establish native visual behavior by themselves.
3. Score each reviewed page, tab and window separately using the [per-page procedure](references/page-scores.md) and [page scorer](scripts/score-pages.py). Always return the component ranking with sample counts, the frame measurement matrix, and evidence for gaps. For a page-only consistency request, lead with these results and omit unrelated acceptance checks. Keep reports outside the repository.
4. For UI consistency, revisions and full reviews, compare controls with the same purpose across pages using the [visual measurement procedure](references/visual-consistency.md) and [visual scorer](scripts/score-visual.py). Show the visual total first, immediately followed by a table with one independently scored row for every page, tab or window in scope, including unchanged and pending rows. Use the [26-page plan](references/visual-pages.json) for workbench-wide sampling. Include measured roles, passed/expected, coverage and score, then detail defects by role and property. For Connections, also run the [heatmap alignment check](scripts/check-heatmap.py) and report failures or missing states beside the page score. For metric-only requests, limit checks to the requested metric.
5. For layout, scrolling and full UI reviews, apply the [pane scrolling checks](references/scrolling.md) and [scroll scorer](scripts/score-scroll.py). Report the scrolling total followed by each page and any scrolling blockers. Require observed native interactions.
6. For a full review, generate a report skeleton with `python3 scripts/score-workbench-ui.py --template > /tmp/apilot-ui-review.json`. Fill every check. Leave an unavailable test as `not_verified` with the reason. Use `not_applicable` only where the rubric allows it, with a rationale.
7. Score the full report with `python3 scripts/score-workbench-ui.py /tmp/apilot-ui-review.json`. Return the input report path and the scored output with the score, evidence coverage, verdict and check IDs requiring work. Keep the report outside the repository unless the user requests a committed artifact.
8. For UI revisions and before/after reviews, follow the [comparison report template](references/comparison.md). Lead with the requested score comparison, then show one row per changed page and dimension. Keep visual consistency, rubric scores, component adoption and test results separate. Use distinct input and output paths for each version. When there is no comparable baseline, show current values and explicitly mark missing comparisons.

## Button reviews

For button changes, follow the [button checks](references/buttons.md) and run the [decision pair scorer](scripts/score-buttons.py) on equivalent before and after samples. Report the button subtotal first, then each decision group, raw dimensions, contrast minimum and untested cases. Keep this score separate from full-page scores. Review icon-only controls, keyboard and assistive technology separately.

Always include [in-page sizing](references/buttons.md#intrinsic-sizing-in-page-layouts) in a button review. Declare intentional equal-width groups before sampling and verify label clipping separately. For workbench-wide button reviews run [score-button-layout.py](scripts/score-button-layout.py) on matching native snapshots of all planned scenes. Report the page-weighted score, passed scenes and one row per page, with navigation-only coverage called out. For every failure give the command, width before and after and window size. A passing isolated control score cannot clear an in-page failure.
