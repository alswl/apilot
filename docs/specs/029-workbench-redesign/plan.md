# Implementation Plan — Workbench Redesign

**Branch** `029-workbench-redesign`

**Baseline** `95c9c56d35d12b26f867e3d5af8ebdf92e22c87f`

**Input** [Specification](spec.md) and [frozen sample](../../mockups/workbench-29/index.html)

**Gate** Core/API and native baseline completed before desktop implementation. Independent candidate GUI acceptance follows the fixed desktop commit. See the accepted native scope in [spec.md](spec.md#accepted-native-desktop-scope).

## Summary

Recompose the existing macOS Workbench around a title-first task list, three window levels, on-demand detail, and explicit return paths. Reuse existing query, view, source and operation behavior through the current native stack. Validate Core and API independently before capturing the native baseline. Any demonstrated contract gap gets its own scoped proposal and independent signature before desktop changes.

The implementation reuses the existing hosted List query session, Core snapshot continuation, view store and operation receipts. List result counts use an all-status aggregate on the same Core revision, preserving the selected query and facets. Open includes to do, in progress and unknown. Done includes completed and cancelled. Board retains the configured grouping and carries the current layout and query as a draft until saved. The old pinned MyGo and compatible Lobe module support the native controls.

## Technical Context

| Area | Current choice |
| --- | --- |
| Language and runtime | Go as pinned by both modules at baseline, with native MyGo in the desktop module |
| Backend | Existing Core services and SQLite, generated Workbench client and current local socket transport |
| Desktop state | Existing task view and query configuration stores, session-level browse and focus owners |
| Platforms | Native macOS, system typography, appearance and keyboard behavior |
| Testing | Core, OpenAPI, connector and desktop checks; disposable native fixtures and independent GUI review |
| Constraints | Keep public API/CLI and persisted formats compatible. Scope edits by story. Use synthetic evidence and isolated app data |
| Workload | Mixed sources, legacy and custom queries, permission changes, stale pages and pinned views. Review visible rows and command access at three window sizes |

## Constitution Check

The checked-in constitution is an unfilled template. Apply the repository's [engineering standards](../../standards/README.md), [macOS UI standard](../../standards/apilot-macos-ui.md), [database standard](../../standards/database.md) and [delivery order](../../dev/delivery.md). Keep native rendering in `desktop/internal/`, existing Core ownership and thin adapters. Keep new decision logic independent of MyGo types where practical, using existing presentation helpers first. Preserve native components and accessibility semantics. Recheck these boundaries after design review and after implementation. The plan introduces no new runtime, dependency or migration.

## Project Structure

### Documentation (this feature)

- [Specification](spec.md) and [requirements checklist](checklists/requirements.md)
- [Research and decisions](research.md)
- [State and compatibility model](data-model.md)
- [Existing contracts and test inputs](contracts/workbench.md)
- [Native verification guide](quickstart.md)
- [Dependency-ordered tasks](tasks.md)

### Source Code (repository root)

| Area | Current anchors |
| --- | --- |
| Window, Tasks and return paths | `desktop/internal/ui/workbench/layout.go`, `task_page.go`, `task_panels.go`, `task_navigation.go`, `task_pagination.go` |
| View/query behavior | `desktop/internal/ui/workbench/task_views.go`, `task_query_session.go`, `task_query_storage.go`, `task_query_results_ui.go`, `task_board.go` |
| Connections, operation and Now behavior | `desktop/internal/ui/workbench/connector_connections.go`, `task_operations.go`, `now_reviews.go`, `scheduled_tasks.go` |
| Verification only unless gap is approved | `api/openapi.yaml`, `core/pkg/services/`, `core/pkg/server/` and `core/pkg/integrations/` |

## Phases and Approval Gates

1. **Engineering review** — Resolve the decision table in research and record acceptance owners. Agree on scope, compatibility and observable outcomes. No implementation begins at this gate.
2. **Independent Core/API sign-off** — Run the contract positive controls against the fixed baseline, including reuse-only behavior. Record input, result and commit with Core reviewer approval. If a gap is demonstrated, return it to review, deliver and sign off the smallest Core/API change independently, and re-run compatibility controls before any native baseline or UI work.
3. **Native before baseline** — Capture the current UI from the pinned baseline with disposable data and the same test matrix planned for the after run. Record original task visibility, row density, tab and keyboard behavior, and current layout at each width.
4. **Implementation** — Stage changes by story after the baseline. Keep the original data model, task operations and connector lifecycle. Retain the existing route for rollback until the candidate is independently accepted if an existing low-cost layout selection can support both. Otherwise roll back the desktop change as a unit.
5. **Independent native after review** — Compare before and after screenshots and reproduce the user flows on macOS, including VoiceOver and empty, failed and pending states. Log approval separately from the browser evidence.

## Compatibility and Rollback

Use the same saved view store and record shape, retain stable identifiers and both query engines, and preserve unknown or unavailable conditions through inspection. Verify old data in the candidate and candidate-saved compatible data on the previous binary using an isolated copy. Keep sync history, source permissions, credentials and task receipts intact. Details and downgrade tests are in [data-model.md](data-model.md). Revert the desktop redesign or select the retained layout if approved. A rollback changes presentation. Confirmed source writes remain source writes.

## Complexity Tracking

Prefer rearranging existing native controls and their state owners. A new renderer, storage layer, query engine or shared navigation framework has no identified need. Escalate a real contract shortfall or incompatible persisted field to engineering review before expanding the task.
