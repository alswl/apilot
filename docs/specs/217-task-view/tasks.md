# Tasks: Tasks List and Saved Views

**Inputs**: [spec.md](spec.md) and [plan.md](plan.md)  
**Source baseline**: `b09ff0fd785cb293f9401646438cca719fbca89c`  
**Status**: Desktop implementation and self-tests complete for T005–T014. Independent native acceptance is tracked separately.

## Phase 1 - Setup and Core / API / CLI Evidence

- [ ] T001 Run the Core service, server and CLI packages on the baseline. Locate fixture and route coverage in `core/pkg/server/workbench_query_syntax_integration_test.go` and `core/cmd/apilot/workbench_routes_test.go`.
- [ ] T002 Run the same-input comparison against a single synthetic snapshot using `core/pkg/services/workbench_task_query.go`, the route in `core/pkg/server/workbench_http.go` and the CLI in `core/cmd/apilot/workbench_task_query.go`. Retain exact request JSON, actual CLI file and stdin commands and their stdout, stderr and exit statuses, HTTP responses and direct-service results.
- [ ] T003 Record the parity result against `api/openapi.yaml` and obtain independent sign-off on the immutable candidate and evidence. For a mismatch, diagnose the fixture and adapters, seek a separate decision on confirmed product discrepancies, and repeat T001–T003 for any replacement candidate. Close this gate before native work.

## Phase 2 - Native Foundation

- [ ] T004 Capture the native before set on the signed-off baseline using the scenarios in [plan.md](plan.md#phase-2---native-verification-and-evidence). Seed A and B and List inputs using synthetic data from `desktop/internal/ui/workbench/fixtures/tasks_extended.json` or a reproducible equivalent. Retain the seed and environment for the after set.

## Phase 3 - User Story 1: Independent List (P1)

**Goal**: Find tasks without affecting saved View editing.  
**Independent test**: Round-trip a temporary query, sort and second page through View and verify List results and the saved View independently.

- [X] T005 [US1] Add the native subpanel selector to `desktop/internal/ui/workbench/workbench.go` and wire the hosted path in `desktop/internal/ui/workbench/layout.go`. Reuse native controls and gate View actions in `desktop/internal/ui/workbench/commands.go`.
- [X] T006 [US1] Isolate List criteria, query mode, sort and paging from the View selection, drafts and results in `desktop/internal/ui/workbench/task_state.go`, `desktop/internal/ui/workbench/task_query_session.go` and `desktop/internal/ui/workbench/task_pagination.go`. Invalidate outgoing requests at ownership changes and verify that the restored List page uses List's own criteria.
- [X] T007 [US1] Add round-trip and late-result regression coverage using `desktop/internal/ui/workbench/task_pagination_test.go` and `desktop/internal/ui/workbench/task_query_test.go`.

## Phase 4 - User Story 2: Named View Editing (P1)

**Goal**: Preview and maintain separate A/B drafts and commit them explicitly.  
**Independent test**: Edit A and B, switch among A, B and List, save A, discard B, and compare both views with their original saved settings.

- [X] T008 [US2] Use the existing named and built-in View tabs in `desktop/internal/ui/workbench/task_views.go`. Unify baseline comparison across legacy and Core-backed settings, mark dirty tabs and retain independent draft previews through transitions in `desktop/internal/ui/workbench/task_query_session.go`.
- [X] T009 [US2] Preserve management in `desktop/internal/ui/workbench/task_query_controls.go`. Complete selected-view save and discard, including Fields, list and board display, and consistent post-save cleanup across `desktop/internal/ui/workbench/task_view_storage.go` and `desktop/internal/ui/workbench/task_query_storage.go`. Preserve conflict feedback and Reload View.
- [X] T010 [US2] Exercise A/B isolation, save-only-current, discard, invalid previews, stale revisions and interrupted writes using `desktop/internal/ui/workbench/task_views_test.go` and `desktop/internal/ui/workbench/task_query_interruption_test.go`. Include legacy and v2 examples and preserve runtime display fallback.

## Phase 5 - User Story 3: Restore and Delete (P2)

**Goal**: Restore the last Tasks panel and valid View, and fall back after deletion.  
**Independent test**: Relaunch with each panel last used, with one saved and one unsaved view edit. Delete the selected view and verify the default on re-entry and relaunch.

- [X] T011 [US3] Persist the optional panel alongside the View ID in `desktop/internal/ui/workbench/location.go` and preserve top-level navigation behavior in `desktop/internal/ui/workbench/commands.go`. Restore view configuration from saved data at startup.
- [X] T012 [US3] Finish successful deletion cleanup and fallback in `desktop/internal/ui/workbench/task_query_controls.go` and `desktop/internal/ui/workbench/task_views.go`. Preserve the original selection and draft on delete failure.
- [X] T013 [US3] Extend `desktop/internal/ui/workbench/location_test.go` and `desktop/internal/ui/workbench/task_views_test.go` for both panel restore cases, legacy location, invalid values, deleted ID, saved-versus-unsaved relaunch and location-write failure after deletion.

## Final Phase - Cross-Cutting Acceptance

- [X] T014 Run `go -C desktop test ./internal/ui/workbench` and the `check-workbench` target in `Makefile`. Verify focus, shortcuts, fields, management and result isolation in both native entry paths.
- [ ] T015 Capture the after set from the same scenario seed and window settings as T004. Pair before and after screenshots for List return, A/B save and discard, restart and delete fallback, with state assertions and action logs per [plan.md](plan.md#phase-2---native-verification-and-evidence).

## Dependencies and Execution Order

- T001 → T002 → T003 is the gate for T004 and every subsequent native task.
- T004 → T005 → T006 establishes the shared states. T007 verifies US1. T008 → T009 → T010 completes US2 on the same state boundary.
- T011 depends on T006 and can proceed alongside T008 once the location inputs are stable and shared navigation edits are coordinated. T012 follows T009, and T013 requires T011 and T012. The final phase follows all story checks.
- After the state boundary lands, US1 paging coverage can proceed alongside independent US2 storage-failure coverage once its storage semantics land. For US3, legacy-location fixtures can be prepared while delete cleanup is being implemented. Coordinate changes to shared files before parallel work.

## Implementation Strategy

Deliver and verify the List round trip first, then A/B editing, then restore and deletion. US1 is the first demonstrable slice. The feature is ready for release review after all three stories and the paired native evidence pass.
