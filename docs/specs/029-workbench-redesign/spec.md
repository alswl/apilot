# Feature Specification — Workbench Redesign

**Feature branch** `029-workbench-redesign`

**Status** Proposed for engineering review

**Related work** Related to alswl/issues#29. Planning source PR #9.

**Design input** [Frozen offline sample](../../mockups/workbench-29/index.html), five-file SHA-256 digest `38b06f4d29cfb18860f524ba1ad050565882943853f46579219dbfef748f4cec`. Reported independent evidence is 10/11 on the first pass and 6/6 on the targeted retest after the first-run fix. These are browser sample results.

## Accepted Native Desktop Scope

The approved native mock screenshots `14-essential-filters.png` and `15-project-view.png` establish the scope of this desktop delivery. They are local review evidence. The earlier offline sample remains design history.

- Tasks has List and View entries. Both reclaim the Now briefing space. Now keeps its own page.
- List opens to Open. Search, status counts, Source, Labels, Assignee and Sort operate on the existing Workbench query contract. The list uses two-line task summaries. Clear conditions individually or together.
- View retains persisted selection and existing named definitions, with horizontal tabs, New view, search, actual counts and View settings. Table and Board use existing view drafts and persistence. Board cards show source identity and a readable title. All existing columns remain accessible.
- List and View retain independent session context. Verify query, order and page across List to View to List and when leaving task detail.
- Existing connection, read-only, confirmed write, failure and incomplete result behavior remains in scope for regression checks. The mock-only Release board, expanded filter experiments, onboarding redesign, new Now activity and automation overlay are outside this delivery.

The scenarios below preserve the earlier design exploration. Use [the native acceptance matrix](quickstart.md#accepted-native-candidate) for this candidate.

## User Scenarios & Testing

### User Story 1 — Find a task and return to the same work (P1)

A user opens Tasks to see a title-first list and quickly distinguish state and source. They open an item while retaining their place in the collection.

**Independent test** Open QA Rollout, search Rollout, navigate to page 2, open an Obsidian task and return. Repeat in a wide window and a compact window using both pointer and keyboard.

1. Given a named view on page 2 with a selected item, when the user opens and closes detail, then collection, search, filters, page, selection, scroll anchor and focus are restored while the item still exists.
2. Given a wide window with an Inspector open, when the window becomes compact, then the same item opens in a detail page. Escape closes the nearest active layer and returns focus to the originating list control or a visible fallback.
3. Given a read-only item, when the user opens its source, then they can identify the original note and see a launch error if the source is unavailable. Write actions are unavailable.
4. Given a writable item is the last result in To do, when completion is confirmed, then To do stays selected, the result is visible and the completed item remains reachable.

### User Story 2 — Edit a named view without losing the draft (P1)

A user can adjust the query and presentation of a named collection, inspect another collection and return to their edits.

**Independent test** Change QA Rollout from Table to Board, switch to Needs review, return, discard, repeat and save. Reopen the workspace and inspect the saved result.

1. Given All tasks and the named views appear as peers under Tasks, when changing collections, then each uses the same search and filter area. Layout controls are scoped to named views.
2. Given a draft, when leaving and returning, then edits remain visible. Save and Discard are adjacent to the view name. A failed save retains the draft and explains the failure.
3. Given compound filters, when switching presentation, then matching task identities stay consistent across Table and Board after accounting for paging and grouping. Existing filter meaning survives switching views and saving.

### User Story 3 — Add a source and recover a failed connection (P1)

A new user can connect an Obsidian source from empty Tasks. An existing user can recover a failed instance while retaining their current task context.

**Independent test** From a clean workspace, add a synthetic Obsidian vault with two tasks and return to see both. In a separate seeded workspace, fail one of two similar connections and recover it from page 2 of a query.

1. Given empty Tasks, when the user chooses Add connection and selects an Obsidian vault, then the interface shows first-sync progress, the confirmed imported count and a path back to those tasks.
2. Given a failed sync with retained results, when the user opens the warning, then the exact connection and last successful sync are visible. Retry affects that instance. Return restores the originating query and browsing context.
3. Given a failure before first import, when a user inspects the connection, then actionable diagnostics and retry are available. A successful empty source, a pending first sync and a query with zero matches are recognizably different states.

### User Story 4 — Distinguish review requests and return from scheduled tasks (P2)

A user can tell apart similarly numbered pull requests in Now and inspect scheduled tasks without losing their place.

**Independent test** Open review requests for `apilot/macos #42` and `apilot/connectors #42`. Open Scheduled tasks while a named view has a draft and page selection, then dismiss the surface.

1. Given both review requests appear, when the user opens either, then the repository and object type identify the destination and the matching pull request opens.
2. Given Scheduled tasks is open, when the user dismisses it, then the originating page and session state return with a visible keyboard focus target.

### Edge Cases

- A selected task is removed, becomes inaccessible or moves off the current page after refresh. Keep the query, clamp invalid pages and focus a visible result or the search field.
- Two connectors return the same display name or native number. Use stable task and connection identities for actions and restoration.
- A source write is pending, rejected or needs reconciliation. Keep confirmed state while presenting the receipt or failure. A response arriving after navigation must update its own task.
- Older views may contain advanced expressions, custom fields, an unavailable source or legacy presentation settings. Their original definitions remain readable and recoverable.
- Resizing, changing language or changing appearance while a layer is open must preserve the current object and its available exit.

## Requirements

### Functional Requirements

- **FR-001** Show window tools, sidebar navigation and the active workspace as three legible levels. Tasks includes All tasks and named view peers. The list is the dominant task surface.
- **FR-002** Show complete titles in detail and recognizable titles, status and source in results. Provide an on-demand Inspector at suitable width and a dedicated compact detail page with visible return.
- **FR-003** Keep browsing and focus local to the originating collection. Handle dismissal in layer order and preserve text editing semantics.
- **FR-004** Give each named view an independent draft with explicit Save and Discard. Preserve advanced query and view settings. A layout edit leaves task state untouched.
- **FR-005** Differentiate known source access, confirmed task state and write results. Preserve filters after completion and provide a route to the completed item.
- **FR-006** Offer first-run connection setup from empty Tasks and Connections. Show sync progress, confirmed outcome and navigation to imported tasks.
- **FR-007** Retain readable historical results on transient sync failure where source access is still confirmed. Route warnings by connection identity and preserve the caller on return.
- **FR-008** Include repository context with each Now pull request and retain the originating page when Scheduled tasks is dismissed.
- **FR-009** Keep existing entry points and saved data usable through rollout and rollback. Verify compatibility with existing saved views, configured connections and tasks.
- **FR-010** Verify native density, keyboard focus, appearance and language on the review matrix. Record the owner decisions in [research.md](research.md) before implementing affected behavior.

### Key Entities

- **Task** — Source-scoped item with confirmed state, source locator and capabilities.
- **Named view** — Saved query and presentation. A draft is its session-local proposed revision.
- **Browsing context** — Collection, page, selection, scroll and focus return target.
- **Connection and sync run** — Source instance, permissions and history, with an independently identifiable sync attempt.
- **Review request** — A pull request identified in its repository, with provider context.

## Success Criteria

### Measurable Outcomes

- **SC-001** Complete each independent scenario in [quickstart.md](quickstart.md). At 1150, 860 and 680 review widths, title, state, source and return path remain available with zero clipped required controls.
- **SC-002** Confirm exact page and selection restoration on the page-2 scenario in both detail forms, including keyboard-only exit and visible focus.
- **SC-003** Verify both Save and Discard and compare result IDs under at least two compound queries, including a case with zero matches and one spanning multiple pages.
- **SC-004** From a clean workspace import exactly two tasks. In the failure scenario confirm one exact-instance retry and return to the same query. In the single-result scenario show the completion with To do retained.
- **SC-005** Open each same-number request and verify two distinct destinations. Dismiss Scheduled tasks without losing the task draft or position.
- **SC-006** Independently replay the before and after scenarios in native light and dark appearance and English and Simplified Chinese, with recorded geometry, focus and density.

## Assumptions

The HTML sample establishes in-session flows and candidate spatial choices. Production persistence, write confirmation, and connection lifecycle follow the current application behavior described in the plan. Exact density, Board policy, compound filter presentation and delivery scope require owner review.
