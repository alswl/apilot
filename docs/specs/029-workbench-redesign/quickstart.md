# Verification Guide — Workbench Redesign

## Review the Offline Input

Open [index.html](../../mockups/workbench-29/index.html) directly in a browser. Workspace is the default. First run exercises import and Last task exercises confirmation under the To do filter. These interactions use synthetic data. Sample QA results apply to the browser only.

From repository root, verify the sorted checksum listing using the relative paths exactly as shown:

```sh
LC_ALL=C shasum -a 256 docs/mockups/workbench-29/{fixture.js,fixture.json,index.html,workbench.css,workbench.js} | shasum -a 256
```

Expected digest: `38b06f4d29cfb18860f524ba1ad050565882943853f46579219dbfef748f4cec`.

## Accepted Native Candidate

Build the desktop and CLI from the candidate commit. Set `APILOT_DATA_DIR` to a dedicated review profile. Use the same isolated snapshot for baseline and candidate when available.

```sh
mkdir -p scratch/native-desktop-29
go -C desktop build -mod=readonly -o ../scratch/native-desktop-29/apilot-app ./cmd/apilot-app
go -C core build -mod=readonly -o ../scratch/native-desktop-29/apilot ./cmd/apilot
make check-workbench
go -C desktop test -mod=readonly -count=1 ./...
git diff --check
```

Use the existing CLI `workbench task import FILE --json` to seed three synthetic Local collections and 34 tasks. Keep the existing View A (Table) and View B (Board) definitions in the copied profile. Launch the binary with `--workbench --language en` and the isolated profile. Start the service with the same profile if seeding before launch. Do not use production data for the comparison.

| Check | Expected result |
| --- | --- |
| Wide and compact List | At 1150×770 and the native minimum 680×580, verify Open on first entry, real totals and pagination, title with available tags, source/status/time, and reachable Source, Labels, Assignee and Sort. Check selected filters and clear actions. |
| List return | Search for more than one page of results. On page 2 note visible IDs/order. Switch to View then List and compare search, page and order. Open a task, close detail and inspect restored focus. |
| Existing View | View A and View B retain their saved layouts. Check horizontal tabs, New view, query/count and View settings. Toggle layout, move to another tab, return, save or discard, and reopen the copied profile. Browse the last Board column, including empty status columns. |
| Existing behavior | Verify Now itself, a confirmed empty source, incomplete results, a read-only item, and a failed write using isolated existing harnesses. Repeat appearance and language checks independently as applicable. |

The matrix below documents the earlier proposal for reference. Its broader prototype scenarios are outside this candidate unless explicitly carried into the accepted matrix.

## After Engineering Approval

1. Run [Core/API controls](contracts/workbench.md) independently on the baseline. Use repository test harnesses, `make test-core`, `make check-openapi` and `make test-connectors` as applicable. Capture outcomes and the Core review signature before opening the native baseline gate.
2. Capture the pre-change UI from the baseline build with isolated app data. The repository's `make dev SCENE=workbench-events` and `make dev SCENE=task-create-pending` are existing tools for events and pending writes. Use a disposable native fixture or test harness for the full task/connectors scenarios. For packaged checks use `make app` then `make VERIFY_SKIP_BUILD=1 verify-ui verify-lifecycle`.
3. Once the candidate is built, run `make check-workbench` and repeat the same native scenarios independently. Compare evidence from equivalent datasets, sizes, language and appearance. Use the [native manual lint rubric](../../../.agents/skills/apilot-workbench-ui-lint/SKILL.md). Evidence records build SHA, native window dimensions in points, macOS/build identity, configuration and reviewer.

## Native Before and After Review Matrix

At **1150×770, 860×580 and 680×556 points**, capture the default list, opened detail and returned list. Use light/dark and English/Simplified Chinese at each width. Pair screenshots by combination and step. For each run record visible complete rows, clipped controls, which columns collapsed, title wrapping, and focus location after dismissal. Use the existing standard sizes as additional regression cases if the native minimum or recommended geometry differs. The proposed approval criterion is recognizable title/state/source, no clipping of required actions, readable wrapping, and no unexplained loss of list density relative to the baseline. D1 sets the accepted density tradeoff.

| Case | Input and observable result |
| --- | --- |
| Browse and resize | Use a Rollout query with enough matches for two pages. Select a page-2 task, open, resize through all review widths, then close with pointer and keyboard. Inspect page, selection, scroll anchor, focus and input editing. Remove the selected task on a separate run and verify a visible focus fallback. |
| Named view draft | In QA Rollout switch Table/Board, leave and return, discard, then repeat and save. Compare effective query and saved state after restart. Exercise a failed save and preserve draft and message. Follow D2 for Board paging, keyboard traversal, status coverage and any mutation policy. |
| Compound filters | Use keyword + scope + state and an existing mixed AND/OR filter with a zero-match variant. Compare full match sets and page totals across layouts. Confirm an unavailable field and invalid syntax retain their original definition and expose actionable diagnostics. Follow D3 for access to active conditions. |
| Write and read-only | Open a read-only Obsidian note. Complete the last Local To do item and verify filter, empty list and confirmed result. Exercise a pending and denied source write with a fake upstream, then reconcile one uncertain request. Confirm no premature state change. |
| Clean profile | Start without configured external sources, allowing built-in Local. Add the disposable Obsidian vault from empty Tasks. Observe progress, two imported tasks and return. Run failed-before-first-success and confirmed-empty controls. |
| Exact recovery | Seed two same-name scopes with successful snapshots. Fail one and leave the other healthy. Open the warning on page 2, check target identity and last-success data, retry and return to the same query and selected item. |
| Now and Scheduled tasks | Open both same-number PR destinations and inspect repo-qualified source context. Open and dismiss Scheduled tasks over a named view with a draft. Exercise nested Escape, focus and the commands preserved by D4. |
| Compatibility | Reopen older data and rollback on copied data as specified in [data-model.md](data-model.md). Check built-in/legacy entries, native menu, keyboard routes and saved queries. |

Independent GUI approval should record results for each row, the paired screenshots, and any gap requiring owner disposition. Keep local screenshots outside the design branch.
