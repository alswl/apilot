# Research and Decisions — Workbench Redesign

## Evidence

- Baseline `95c9c56d35d12b26f867e3d5af8ebdf92e22c87f`, [user guide](../../workbench.md) and [native standard](../../standards/apilot-macos-ui.md). Observations below come from source and contract inspection. Native baseline measurement is a later gate.
- [Frozen browser sample](../../mockups/workbench-29/index.html), related to alswl/issues#29 and planning source PR #9. Independent reported results are 10/11 followed by 6/6 on the targeted first-run retest. The sample demonstrates navigation and fixture responses. Its page size, animations, timings and controls are evidence for discussion.

| Behavior | Current source and behavior | Proposed choice and alternatives |
| --- | --- | --- |
| Window and detail | `layout.go`, `task_panels.go` and `task_navigation.go` support split controls, return paths and adaptive placement. Existing guidance includes stacked detail. | Prefer list-first, on-demand Inspector at the 1150 reference and a dedicated detail route at the 860 and 680 references. A persistent split takes title space. Stacking consumes vertical room and duplicates focus surfaces. Exact switch uses measured content space, with 1150/860/680 as sample-derived review widths, subject to D1. |
| Collection and layout | `task_views.go` tracks presentation and per-view drafts. `task_board.go` already provides native grouping/cards. The sample switches layout only on named views. | Reuse saved views and Board projection. Promote names to sidebar peers. Consider Table-first incremental delivery or shipping Board with the first slice. Card paging, navigation and status coverage need explicit review under D2. |
| Compound filtering | `task_query_session.go`, `task_query_controls.go` and `task_query_conditions.go` handle Core queries, saved drafts, conditions and diagnostics alongside legacy views. | Keep existing semantics across a shared control area. Consider prominent simple controls with a disclosure or a persistent compound editor. Verify active hidden conditions and meaningful IDs across both layouts under D3. |
| First run and recovery | Existing Obsidian setup, sync status, attempt history and connection actions are available. Built-in Local can exist on a clean profile. The corrected sample made setup reachable directly from empty Tasks. | Route to the existing native source setup, read the first confirmed attempt and offer the resulting task context. A generic Connections empty page leaves a dead end. A separate onboarding service would duplicate lifecycle ownership. |
| Write outcomes | `task_operations.go` uses live submit/reconcile and capability-aware controls. The sample changes fixture state immediately. | Preserve authoritative confirmation, show receipt feedback when a completed item leaves the current filter and keep the query. Automatically switching to Done would discard the user's task context. |
| Now and automation | `now_reviews.go` obtains source-specific review requests. `scheduled_tasks.go` has existing tasks, runs, watchers and events. | Preserve review destination identity and current scheduled commands. Consider a lightweight overlay or preserving the top-level destination with explicit return under D4. Keep usage, settings, task discovery and other documented entry points accessible. |
| Compatibility and release | Saved views and sessions already have distinct lifetimes. | Reuse state formats and isolate desktop changes for rollback. A schema rewrite, cross-device view sync or generalized shell refactor would expand the review without a demonstrated requirement. |

## Owner Decisions Before Implementation

| ID | Decide | Obtain evidence |
| --- | --- | --- |
| D1 | Approve the native density target and the geometry rule for Inspector versus full detail. Decide which secondary columns can collapse. | Same content at 1150×770, 860×580 and 680×556 native points, both appearances and languages. Compare visible complete rows, title wrapping and keyboard/VoiceOver reachability. |
| D2 | Choose Board in the initial slice or a later slice. If included, decide whether Board shares Table paging or follows existing per-lane behavior, and whether movement is browse-only or a separate mutation scope. | Compare actual result IDs, coverage of done/cancelled/unknown tasks, selection after layout change and keyboard traversal. Browse-only is the sample reference. |
| D3 | Choose persistent compound controls or a disclosure with a visible active-condition summary. | Demonstrate existing syntax/CEL, compound AND/OR, zero results and invalid/unavailable fields in both layouts. Show what can be changed without losing the saved definition. |
| D4 | Choose the Scheduled tasks entry and return treatment while preserving every existing scheduled command. | Inventory task/run/watcher/event actions and test nested Escape, focus return and access at 680 points. |

Record the selected outcomes and acceptance owners here before T001 is closed. Source write semantics, read-only behavior and same-number PR identity follow existing contracts independently of these choices.
