# Tasks — Agent operation control

## Format

`Tnnn [P] [USn]` identifies the task, optional parallel work, and user story. The first #302 Core/API batch is approved. #300, #301, and desktop UI have their own entry gates. Paths identify implementation or verification entry points.

## Phase 1 — Setup

- [ ] T001 Confirm the G1 source, recovery, and review policy and record it in docs/specs/302-agent-operation-control/plan.md.
- [ ] T002 [P] Check Pi version, interface, and isolation candidates and record G2 POC conclusions in docs/specs/302-agent-operation-control/plan.md.

## Phase 2 — Foundational

- [ ] T003 Check the capability inventory and runtime permission mapping against core/pkg/common/workbench_connector.go.
- [ ] T004 Persist delegations, proposals, actions, decisions, and dispatch rights in core/pkg/dal/migrations/ and proposed core/pkg/dal/workbench_agent_control.go. Enforce uniqueness and restart state.

## Phase 3 — US1 review and execution

- [ ] T005 [US1] Implement assessment, cumulative ledger, revision, trusted approval, narrowing, cancellation, and revalidation in proposed core/pkg/services/workbench_agent_control.go. Connect core/pkg/services/workbench_task_operation.go.
- [ ] T006 [US1] Connect the host review interface and trusted user channel in core/pkg/server/workbench_http.go. Preserve the manual write path.
- [ ] T007 [US1] In core/pkg/server/workbench_http_test.go verify cancellation with zero writes, stale approval, unauthorized and changed permissions, idempotency, approval/cancellation races, and one controlled write with independent readback.

## Phase 4 — US2 results and recovery

- [ ] T008 [US2] Project per-item results and recover original request IDs in core/pkg/services/workbench_operation_reconcile.go. Check persistent dispatch rights in core/pkg/services/workbench_operation_execute.go.
- [ ] T009 [US2] Add recovery proposals in proposed core/pkg/services/workbench_agent_control.go, checking source drift and showing redacted differences.
- [ ] T010 [US2] Inject partial success, crashes, and missing evidence in core/pkg/services/workbench_operation_reconcile_test.go. Verify zero duplicate mutations and controlled-source completion/reopening readback.

## Phase 5 — US3 BYOK and short intent

- [ ] T011 [US3] After G2 POC and authorization, connect a model and credential reference in proposed core/pkg/config/agent_provider.go and core/pkg/integrations/agent_inference.go. Enforce data filtering, safeguards, status events, and redaction.
- [ ] T012 [US3] Wire user initiation, bounded reads, inference, ambiguity handling, and the shared proposal path in proposed core/pkg/services/workbench_agent_intent.go.
- [ ] T013 [US3] Run Core/API checks in core/pkg/server/workbench_http_test.go and summarize single-model inference, short-intent writeback, restrictions, and redaction in docs/specs/302-agent-operation-control/trace.md.
- [ ] T014 [US3] Independently replay T013, freeze the candidate, and record the UI baseline in docs/specs/302-agent-operation-control/trace.md.
- [ ] T015 [US3] After baseline approval, connect status, review, cancellation, differences, and outcomes through core/pkg/presentation/ and desktop/internal/ui/workbench/task_operations.go.
- [ ] T016 [US3] Independently accept the workflow and status in desktop/internal/ui/workbench/task_operations.go and record the candidate and discrepancies in docs/specs/302-agent-operation-control/trace.md.

## Phase 6 — Cross-Cutting

- [ ] T017 Run core/cmd/apilot/workbench_integration_test.go and Connector regressions. Record compatibility, verification scope, and open checks in docs/specs/302-agent-operation-control/trace.md.

## Dependencies & Execution Order

T001 → T003 → T004 → T005 → T006 → T007 gives single-source review. T007 → T008 → T009 → T010 verifies results and recovery. T002 can run in parallel with #302. T011 depends on G2 and authorization, with files independent of #302. T012 depends on T011 and T006. T013 waits for T010 and T012, then T014 → T015 → T016. Run T017 on both the Core and UI candidates as applicable.

## Implementation Strategy

Start with single-source synthetic control, then a controlled source write, then partial success and recovery, and finally short-intent composition. Synthetic acceptance design and Pi research can run in parallel under the isolated worktree's single-writer arrangement.

## #302 first batch delivery

T004–T010 cover host state actions using existing executors, a persistent SQLite ledger, and Unix APIs. The isolated Obsidian vault verifies completion, cancellation, readback, and reviewed recovery. Only known registered GitHub Issues Connector state actions are reviewable, verified here with a fault fixture. T011–T016 were outside this batch.
