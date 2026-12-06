# Feature Specification: Tasks List and Saved Views

**Feature directory**: `docs/specs/217-task-view`  
**Source baseline**: `b09ff0fd785cb293f9401646438cca719fbca89c`  
**Status**: Draft for engineering review  
**Input**: Captain work package `apilot217-design-01`

## User Scenarios & Testing

### User Story 1 - Find tasks without changing a saved view (Priority: P1)

A user opens Tasks to find something quickly and can return to that search after visiting a saved view.

**Independent test**: Start with no Tasks panel history. In List, apply a temporary query, sort and go to a second page. Open View, select a named view, then return to List. Verify the same List query, sort and page and the same saved View configuration.

1. **Given** no recorded Tasks subpanel, **when** the user enters Tasks, **then** List opens.
2. **Given** List and View have different conditions, **when** the user returns from View to List in the same process, **then** List shows its own conditions and uses them for its results.
3. **Given** List has been changed, **when** the user opens View again, **then** the previous View selection and its configuration are intact.

### User Story 2 - Preview, save and discard a named view (Priority: P1)

A user maintains named views by trying queries and display options before committing them.

**Independent test**: Start with two named views A and B. Edit the query, Fields and list or board display, switch tabs, save A and discard B. Verify the two saved configurations separately.

1. **Given** A and B have saved configurations, **when** the user edits each in turn, **then** each shows its edits in the preview and indicates unsaved changes. Returning to either tab restores its own draft.
2. **Given** both have drafts, **when** the user saves A, **then** only A's saved settings change and B's draft remains available.
3. **Given** B has a draft, **when** the user discards it, **then** B shows its saved query and display and its unsaved indicator clears.
4. **Given** the user is maintaining views, **when** they use the existing management actions, **then** built-in tabs and the existing named-view controls remain available.

### User Story 3 - Resume Tasks and recover from deletion (Priority: P2)

A user can return to the last Tasks subpanel and, when using View, the last valid selection.

**Independent test**: Leave Tasks on View B with unsaved edits, re-enter Tasks, then restart. Repeat with List as the last panel. Delete the active saved view and reopen Tasks.

1. **Given** Tasks was last open on a known subpanel, **when** the user re-enters Tasks or relaunches, **then** Tasks opens that subpanel and View remembers its last valid selection independently.
2. **Given** B was dirty at shutdown, **when** the user relaunches and opens B, **then** it shows its saved configuration. A view saved before shutdown shows the newly saved values.
3. **Given** B is selected, **when** deletion succeeds, **then** View selects the existing default tab and later navigation does not restore B.

### Edge Cases

- A previous location record with a saved View ID and no Tasks subpanel opens List on entry. Opening View restores the recorded ID if valid. Unknown subpanels fall back to List and invalid or deleted View IDs fall back to the default tab.
- Invalid query input or a failed save leaves edits available with diagnostic feedback. A configuration conflict uses the existing warning and recovery entry point and cannot silently overwrite another window's changes.
- A failed deletion leaves the current tab and draft available. If the deletion succeeds and remembering the location fails, a subsequent launch tolerates the stale ID.
- Existing view configurations remain usable, including legacy saves and unavailable source-specific display fields.

## Requirements

### Functional Requirements

- **FR-001**: Tasks MUST offer native List and View subpanels. The initial Tasks entry MUST use List in the absence of recorded subpanel history.
- **FR-002**: List MUST preserve its temporary conditions, sort and page on a same-process List → View → List round trip and use its own query on return. Its changes MUST leave View query, Fields, layout and selection independent, and View changes MUST leave List browsing state independent.
- **FR-003**: View MUST provide a named tab for each saved view alongside existing built-in tabs and preserve existing management actions.
- **FR-004**: Each saved view MUST retain its query, Fields display configuration, list and board settings, and selected display mode. Workspace field definitions continue through the existing management flow.
- **FR-005**: View MUST preview changes as users edit, indicate unsaved state per view, and retain separate drafts during tab, panel and top-level navigation in the same process.
- **FR-006**: Explicit save MUST commit the current view's edits only. Discard MUST return the current view to saved settings. Relaunch MUST restore saved settings and clear process-local drafts.
- **FR-007**: Tasks MUST remember its most recent subpanel and View MUST remember its latest valid view. A successful active-view deletion MUST return to the default view.
- **FR-008**: Save and delete failures MUST give feedback and preserve usable editing state. Existing conflict recovery and saved-configuration compatibility MUST be preserved.
- **FR-009**: Existing unified query behavior MUST remain available through the native UI and existing programmatic and command-line entry points.

### Key Entities

- **Tasks location** records the last subpanel and most recent View selection.
- **List session** holds temporary conditions, sort and browsing position during the process.
- **Saved view** has a stable identity, a display name, a query and display settings.
- **View draft** holds the pending edits for one view during the process. Saving or discarding that view resolves its draft.

## Success Criteria

- **SC-001**: A two-panel round trip preserves all three List properties under test (conditions, sort and page) and leaves the selected View and its query, Fields and layout unchanged.
- **SC-002**: Two independently edited views retain their own previews and dirty states through tab and panel switches. Saving A changes one saved record and discarding B restores all of B's saved settings.
- **SC-003**: Both last-panel cases restore correctly after relaunch. A saved edit survives, an unsaved edit is absent, and a deleted selected view falls back to the default.
- **SC-004**: Existing saved configurations open and existing management paths remain usable. Injected save and delete failures preserve the active edits.

## Assumptions

- List's temporary settings are process-local. The user's last navigation choices can survive a restart.
- Fields in the per-view workflow means display selection and order, plus width where supported.
- Pages, scroll positions and selection within a view are browsing state. A changed page alone does not create a pending view edit.
