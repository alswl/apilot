# Implementation Plan: Tasks List and Saved Views

**Source baseline**: `b09ff0fd785cb293f9401646438cca719fbca89c`  
**Feature directory**: `docs/specs/217-task-view`  
**Spec**: [spec.md](spec.md)  
**Delivery sequence**: [tasks.md](tasks.md)

## Summary

Separate temporary List browsing from saved View editing at the native Tasks boundary. Reuse the existing query paths, per-view draft maps, persistent view configuration and macOS components. Persist the last Tasks subpanel alongside the last View selection. Verify query parity and obtain independent sign-off on the fixed candidate before capturing native baseline screenshots, implementing native changes or running native acceptance.

## Technical Context

- **Language and platform**: Go Core and Desktop modules, MyGo Workbench on macOS, local Workbench HTTP socket and Cobra CLI.
- **Storage**: Hosted Desktop uses profile-local `task-views.v2.json` and `workbench-location.json`. The legacy reader accepts `task-views.json`.
- **Testing**: Existing Go service, server, CLI and Desktop suites. Use synthetic connector fixtures and an isolated profile for later manual runs.
- **Scope**: Tasks navigation, session isolation and saved-view editing. Existing unified query semantics and public contracts are the expected baseline.

## Constitution Check

The public engineering standards keep MyGo rendering and platform callbacks in Desktop, keep state projection rules independent of widget events, and preserve thin API and CLI adapters. Review the plan against the public [engineering standards](../../standards/README.md) and [verification sequence](../../dev/delivery.md). This review covers the public tree. The linked constitution and shared agent context were outside the review scope.

## Project Structure

| Area | Existing paths and entry points |
|---|---|
| Core | `core/pkg/services/workbench_task_query.go` — `Service.QueryWorkbenchTasks`, `validateWorkbenchQuery`, `prepareWorkbenchQuery`, `calculateWorkbenchQuery` |
| API | `core/pkg/server/workbench_http.go` — `registerWorkbenchHTTP`, `POST /v1/workbench/task-query`. `api/openapi.yaml` — `queryWorkbenchTasks` |
| CLI | `core/cmd/apilot/workbench_task_query.go` — `init` registers `query FILE\|-` and delegates to `workbenchJSONFile` |
| Native entry | `desktop/internal/ui/workbench/workbench.go` — `tasks`, `taskListControls`, `taskListResults`. `layout.go` uses the same controls in the hosted shell. `commands.go` — `navigate` and the `view.save` action |
| View editing | `desktop/internal/ui/workbench/task_views.go` — `viewState`, `restoreView`, `selectTaskView`, `taskViewStrip`, `saveCurrentTaskView`. `task_query_session.go` — `taskQueryDraft`, `changeTaskQuery`, `scheduleCustomQuery`, `invalidateTaskQuery`, `saveCustomQuery` |
| Display and management | `desktop/internal/ui/workbench/task_query_controls.go` — `queryTabButtons`, `applyQueryTabAction`, `customQueryDisplay`. `task_layout_fields.go` — `effectiveTaskQueryDisplay`. `task_query_fields_ui.go` — `previewQueryField` |
| Persistence | `desktop/internal/ui/workbench/task_query_storage.go` — `bootTaskQueryConfig`, `updateTaskQueryConfig`, `writeTaskQueryConfig`. `task_view_storage.go` — `saveNamedTaskView`. `location.go` — `loadHostedNavigation`, `restoreLocation`, `rememberLocation` |

Desktop filenames after the first in each row are in `desktop/internal/ui/workbench/`.

## Phase 0 - Research and Core / API / CLI Gate

The fixed source already supplies unified query handling. Expect no changes to Core, API, CLI, generated clients or migrations. Verify that expectation before native work.

1. On the fixed baseline, run the relevant Core service, server and CLI packages. Build the actual CLI and use `TestWorkbenchTaskQuerySyntaxConnectors` in `core/pkg/server/workbench_query_syntax_integration_test.go` with `APILOT_QUERY_FIXTURE_CLI` set so its CLI assertions run.
2. Compare a direct service call, the HTTP endpoint and the CLI's file and stdin forms on one seeded snapshot. Use the same request for all entry points, including timezone and revision/date/token for continuation cases. The integration test already exposes the local fixture via `APILOT_QUERY_FIXTURE_SERVE=1`; compare against a direct service assertion on that same fixture instance. If needed after implementation authorization, extend the fixture harness to log the direct result for each captured input.
3. Check ordered task IDs, totals, grouping and pagination, and compare protocol errors for invalid syntax and invalidated continuation. Cover existing syntax, CEL and literal keyword cases. Record exact input, executable and revision, commands, raw output, HTTP status and CLI exit status. Use no live connector data.
4. Freeze the candidate by immutable revision and attach the evidence. Obtain explicit sign-off from an independent reviewer on that revision and parity evidence. If a discrepancy appears, first rule out fixture, transport or snapshot drift. Document a reproducible product discrepancy and obtain a separate scope decision before changing the contract or shared code. Any replacement candidate repeats the verification and independent sign-off. Native work starts only after the gate passes.

Example capture commands for the later verification run. Resolve the fixture profile and socket from the harness readiness line. Record the real invocations and output in the evidence.

```sh
go -C core test ./pkg/services ./pkg/server ./cmd/apilot
go -C core build -o "$query_fixture_cli" ./cmd/apilot
APILOT_QUERY_FIXTURE_CLI="$query_fixture_cli" APILOT_QUERY_FIXTURE_SERVE=1 \
  go -C core test ./pkg/server -run '^TestWorkbenchTaskQuerySyntaxConnectors$' -count=1 -v
curl -sS -i --unix-socket "$query_fixture_socket" -H 'Content-Type: application/json' \
  --data-binary @"$query_fixture_input" http://localhost/v1/workbench/task-query
APILOT_DATA_DIR="$query_fixture_profile" "$query_fixture_cli" workbench task query "$query_fixture_input" --json
APILOT_DATA_DIR="$query_fixture_profile" "$query_fixture_cli" workbench task query - --json < "$query_fixture_input"
```

## Phase 1 - Design and Contracts

### Native state ownership

| Owner | State and lifetime |
|---|---|
| Tasks navigation | Optional `tasks_panel` beside existing `page` and `task_view` in the location file. Persist the last panel and last valid View ID independently. Missing or unknown panel means List. Missing or invalid View ID resolves to the existing default. |
| List | One process-local session for temporary conditions, query mode, sort and paging. Include a separate slot for query results and transient browsing where necessary for isolation. List starts from its own defaults and has no saved-view identity. |
| View | Stable selected ID and the existing per-ID layout and query draft maps. Restore draft first, then saved record, then built-in defaults. Browsing positions remain separate from editable settings. |
| Saved view | Existing `savedTaskView.State` and `savedTaskView.Query`. Legacy State holds filters, columns, table layout and `Board`. Core-backed Query holds List and Board display settings, Fields selection/order, widths and dependencies. Workspace field definitions stay in `taskQueryConfig.Fields`. |

Use a single transition at the Tasks subpanel boundary to snapshot outgoing state and install incoming state. Reuse the query controls and resolution paths with the active owner's inputs. Preserve List page through the criteria transition and refresh on its own query. Cancel or invalidate outgoing query work on tab, subpanel and relevant top-level transitions. Include owner identity in result acceptance or advance the existing sequence on every ownership change. Check async lookup, field preview and keyboard actions that currently depend on the active view.

Derive unsaved indication for each View tab from its editable state versus the saved or built-in baseline. Cover both legacy state and Core-backed query/layout edits. Exclude page, selection and scroll. Keep runtime native-field fallbacks separate from saved display values. Retain existing shared sort, sum and slice behavior across list and board displays and existing list-only widths. Reuse native View strip and controls, including accessible names and focus behavior. Scope save and view management to View.

### Persistence and failure semantics

- Continue reading v2 records. When v2 is absent, retain `bootTaskQueryConfig` migration from the legacy file, preserving IDs, names, order and State. Keep `legacy-v1` and CEL support. Add only the optional location key.
- On save, validate the active preview where required and commit only the selected record, using the revision lock and atomic replacement. Adopt the committed baseline and clear the selected draft only after success. Discard resets the active view to its baseline and cancels stale preview work. Other view drafts and List state remain available.
- Validation, lock or pre-replacement write failure keeps the draft and reports the issue. Revision conflict adopts the current file baseline, blocks overwrite and retains edits until the existing **Reload View** action. That action resolves the current view against the adopted configuration. A post-replacement directory-sync failure follows existing readback behavior. If the committed revision is confirmed, show the warning and use the committed baseline.
- Delete the active record before changing selection. On success clear its query, layout, conversion, effective result and browsing entries, suppress outgoing snapshot for that ID, select the existing default, and update location. On failure keep the selected tab and its draft. If location write fails after deletion, resolve the stale ID at startup.
- Preserve create, save as, duplicate, rename, reorder, delete and legacy conversion semantics. Keep field-definition management and its reference checks on their existing path.

## Phase 2 - Native Verification and Evidence

After independent Core/API/CLI sign-off, capture the before set on the fixed baseline before native edits. Use the same fixture snapshot, profile seed, view IDs, names, saved conditions and layout, window size, appearance, locale and scale for both builds. Reset the fixture before each run. Use A with one query and list display, B with a different query and board display, and a third query in List with at least two pages and a distinct sort. Record candidate revisions and scenario steps.

| Scenario | Acceptance and paired evidence |
|---|---|
| List round trip | Record temporary List query, sort and page, switch to View A and back, then record the restored List. Confirm the List query drives results and leaves A's saved settings and selected View untouched. |
| A/B save and discard | Edit both views and capture their preview and dirty states. Save A, discard B, and verify the saved values, the reopened results and the resulting indicators. Switch rapidly while queries are pending. |
| Relaunch | Run both last-subpanel cases. Record the saved edit and a deliberately unsaved edit before shutdown, then the restored panel, the remembered View selection and its saved configuration after relaunch. |
| Delete | Record the active named tab before deletion and the default tab immediately after, then re-enter Tasks or relaunch. Exercise the failed delete path separately and verify the original tab and draft remain usable. |

Where the baseline lacks the flow, capture the corresponding current surface and record the baseline behavior. Use screenshots for visual hierarchy and state feedback, and pair them with action logs and assertions for state, persistence and asynchronous isolation. Run targeted Desktop tests and `make check-workbench` after implementation, then native walkthroughs.

## Engineering Review Decisions

1. Choose the implementation seam for the List session. A small Desktop-owned snapshot at the shared control boundary is proposed. Review whether the existing query workspace can safely share one cancellable runner or needs separate per-panel request state, especially for lookups and late callbacks.
2. Confirm the fixture evidence adapter for a direct Core result on the live fixture snapshot. Prefer a narrow harness extension if the existing test assertions cannot expose the three-way comparison in one transcript.
3. Confirm the native placement of List / View relative to the existing scrollable View tabs at narrow widths, and how focus returns from task detail and connector navigation. Keep both entry paths covered by the same acceptance cases.

## Design Preparation

The feature directory was resolved manually as `docs/specs/217-task-view`. Standard `setup-plan.sh`, `check-prerequisites.sh`, branch and extension hooks, feature metadata and agent-context updates were skipped. The three documents carry the research, model, interface and walkthrough sections directly. See the [specification quality checklist](checklists/requirements.md) for the document check.
