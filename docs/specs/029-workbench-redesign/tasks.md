# Tasks — Workbench Redesign

All tasks are pending engineering review. `[P]` means independent work in the listed wave after its prerequisites complete. Native code paths below indicate existing owners and review targets.

## Phase 1 — Engineering Review

- [ ] T001 Record the owner's D1–D4 decisions, scope and acceptance owners in `docs/specs/029-workbench-redesign/research.md`. No subsequent phase starts without this sign-off.

## Phase 2 — Core/API and Native Baseline

- [ ] T002 [P] Run and record query, pagination, detail and write receipt positive controls using `core/pkg/server/workbench_http_test.go`, `core/pkg/services/workbench_task_query_test.go` and `docs/specs/029-workbench-redesign/contracts/workbench.md`. Depends on T001.
- [ ] T003 [P] Run and record connection, sync and Now positive controls using `core/pkg/services/workbench_sync_test.go`, `core/pkg/server/workbench_github_api_test.go` and the synthetic inputs in `docs/specs/029-workbench-redesign/contracts/workbench.md`. Depends on T001.
- [ ] T004 Obtain independent Core/API sign-off for T002–T003, even for reuse-only. Record commands, results and reviewer against `docs/specs/029-workbench-redesign/contracts/workbench.md`. For a demonstrated gap, obtain a scoped review, deliver any approved correction independently and re-sign before proceeding.
- [ ] T005 After T004, capture the native before matrix, inventory all affected entry points and record density and focus in the review evidence defined by `docs/specs/029-workbench-redesign/quickstart.md`. Use disposable data and the pinned baseline.
- [ ] T006 Freeze acceptance inputs and the rollback method after T005, using `docs/specs/029-workbench-redesign/data-model.md` and `docs/specs/029-workbench-redesign/quickstart.md`.

## Phase 3 — US1 Find a Task and Return (P1)

Independent check: page-2 query survives open, resize and close in both detail forms. A confirmed completion retains To do, and read-only tasks only offer available access.

- [ ] T007 [US1] Recompose the native Tasks surface and title-first list in `desktop/internal/ui/workbench/layout.go` and `desktop/internal/ui/workbench/task_page.go`. Preserve existing entry points and native table behavior. Depends on T006.
- [ ] T008 [US1] Bind Inspector and compact routing, page restoration and focus fallback using `desktop/internal/ui/workbench/task_panels.go`, `task_navigation.go` and `task_pagination.go` in that directory. Verify pointer, keyboard, resize and stale selection. Depends on T007.
- [ ] T009 [US1] Present source access and confirmed, pending and failed results in `desktop/internal/ui/workbench/task_operations.go` and wire the confirmed completion result to the existing Tasks surface. Verify the one-item filter case and original-source entry in `docs/specs/029-workbench-redesign/quickstart.md`. Depends on T008.

## Phase 4 — US2 Edit a Named View (P1)

Independent check: save and discard after leaving QA Rollout, compare effective query inputs and inspect compatibility after reopening.

- [ ] T010 [US2] Put named views and All tasks under one native Tasks navigation in `desktop/internal/ui/workbench/task_views.go` and `layout.go` in that directory. Preserve existing view IDs and save paths. Depends on T009.
- [ ] T011 [US2] Bring draft actions near the heading, reuse per-view session state in `desktop/internal/ui/workbench/task_query_session.go` and `task_views.go`, and confirm persistence and failed-save behavior. Depends on T010.
- [ ] T012 [US2] Apply the approved Board and compound filter behavior in `desktop/internal/ui/workbench/task_board.go`, `task_query_controls.go` and `task_query_results_ui.go`. Verify query equivalence, diagnostics, paging, status coverage and keyboard navigation with the D2/D3 fixtures. Depends on T011. Defer only scope expressly deferred by D2.

## Phase 5 — US3 Connect and Recover (P1)

Independent check: import two tasks from the fresh Tasks path and retry the exact failed instance from a filtered page-2 context.

- [ ] T013 [P] [US3] Prepare connector-side native projections for first-sync progress, confirmed count and per-instance recovery in `desktop/internal/ui/workbench/connector_connections.go`, reusing existing Obsidian configuration and sync controls. Depends on T006.
- [ ] T014 [US3] Wire the Tasks empty and failure paths, connection return and import result navigation in `desktop/internal/ui/workbench/task_page.go` and `connector_connections.go` in that directory. Verify empty, pending, failed, stale and recovered states. Depends on T012–T013.

## Phase 6 — US4 Now and Scheduled Tasks (P2)

Independent check: same-number review requests open different PRs, and Scheduled tasks returns focus and the named view draft.

- [ ] T015 [P] [US4] Verify and preserve repository-qualified row identity and destinations in `desktop/internal/ui/workbench/now_reviews.go` and `now_reviews_test.go` in that directory, using both #42 PRs and an Issue decoy. Depends on T006.
- [ ] T016 [US4] Apply D4's native scheduled entry and restore caller selection, focus and draft in `desktop/internal/ui/workbench/scheduled_tasks.go` and `layout.go` in that directory. Depends on T014–T015.

## Phase 7 — Independent GUI and Compatibility Sign-off

- [ ] T017 [P] Verify upgrade and downgrade with copied legacy and current saved views and connector records using `docs/specs/029-workbench-redesign/data-model.md`. Depends on T016.
- [ ] T018 [P] Run applicable desktop, packaging and lifecycle checks defined in `docs/specs/029-workbench-redesign/quickstart.md`. Depends on T016.
- [ ] T019 Independently reproduce native GUI flows and produce paired before/after evidence for all three geometries, both appearances, and both languages. Record VoiceOver, density, focus, Board and compound query results using `docs/specs/029-workbench-redesign/quickstart.md`. Depends on T005 and T017–T018.
- [ ] T020 Obtain GUI reviewer and owner disposition on evidence, rollback and remaining issues in `docs/specs/029-workbench-redesign/quickstart.md`. Depends on T019.

## Dependencies and Execution Order

- Gate order is T001 → T002/T003 → T004 → T005 → T006 → implementation → T017/T018 → T019 → T020.
- After T006, separate owners can run T007–T012 for the shared Tasks path, T013 for connection projections, and T015 for Now. They work in disjoint files in this wave.
- T014 joins the completed Tasks and connection changes. T016 follows it to keep shared shell integration serialized. Verification T017 and T018 may then run independently on disposable data.
- Start with the US1 browse and return slice. Review US2 and US3 independently against their own fixtures before the final shell integration. Preserve the approved minimum Board scope and ship only after the independent GUI gate.
