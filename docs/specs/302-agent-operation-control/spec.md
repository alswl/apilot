# Feature Specification — Agent operation control

**Status** #302 Core/API first batch approved. #300 and #301 use their respective entry gates.

**Inputs** Acceptance scope for alswl/issues #302, #300, and #301.

## User Scenarios & Testing

### User Story 1 — Review and execute a delegation (P1)
A user requests a writable task action. For a high-impact proposal, the user sees the objects, changes, counts, and recovery capability and can approve, narrow, or cancel. Review counts added actions cumulatively within a delegation. Independent acceptance verifies one source write and readback and zero writes for pre-approval cancellation and expired approval.

### User Story 2 — Determine results and recover (P2)
A user sees each result as succeeded, failed, or unverified, with evidence, and can request recovery for a verified reversible action. Independent acceptance simulates remote partial success and lost connectivity, then verifies per-item results by source readback. It also verifies completion followed by reopening and requires new review with the differences when the source changed in between.

### User Story 3 — Trigger a short intent (P3)
A user explicitly initiates a two- or three-step intent. The assistant reads approved facts, runs inference, and submits a write through operation control, which reads the result back. Missing intent or key facts require user clarification or confirmation. Independent acceptance includes one complete intent and one that waits for missing facts.

### Edge Cases

- Restart, replay, concurrent approval and cancellation, permission revocation, an object leaving scope, and source revision changes.
- Repeated actions on the same object across steps, action counts rising despite object deduplication, and a remote response lacking locatable evidence.
- A source field is readable but unwritable, or local reads are permitted while egress is denied. Inference failure preserves source state.

## Requirements

### Functional Requirements

- **FR-001** Inventory existing actions by source, object, count, permission, impact, recovery, agent coverage, and connector restrictions.
- **FR-002** Route agent writes through one entry point. Assess action, object, count, impact, and reversibility. Show the proposed changes, impact scope, and recovery capability for high-impact writes, and permit approval, narrowing, and cancellation. Successful pre-approval cancellation causes zero source mutations.
- **FR-003** Count dispatched and queued actions cumulatively within the delegation. The first authorized, reversible, single-object task-state action may auto-execute if its version is stable. Review the second write, actions crossing objects or sources, and higher-impact actions before execution. Accept approval only from a trusted user action and bind it to actions, objects, proposal revision, and digest for five minutes. Narrowing creates a new revision and invalidates the prior approval. Make replay idempotent and revalidate permissions, scope, and source facts before dispatch. Material changes require new review.
- **FR-004** Audit the proposal, user decision, and per-item source evidence. Separate remote successes, failures, and unverified results. Use readback to resolve uncertainty. Show source drift during recovery and respect existing permissions.
- **FR-005** Connect one real inference service and model with a user-provided key in the first batch. By default send only authorized data needed for the intent, within source and connector restrictions. Show inference and blockers in the status bar and redact errors and evidence.
- **FR-006** Start short intents only on user action. Read facts, run real inference, submit through the shared entry point, and write and read back from a real source. Ask the user when intent or key facts are unclear.
- **FR-007** Preserve existing workflows and source capabilities. Reuse an existing source's write and readback and block agent writes when capabilities are unknown or exceeded.

### Key Entities

Delegation, proposal revision, approval, operation item, result evidence, recovery proposal, source authorization, and inference configuration.

## Success Criteria

### Measurable Outcomes

- **SC-001** Complete a real write, independent readback, and one supported recovery on an existing source.
- **SC-002** Demonstrate zero unauthorized writes for cancellation, insufficient permission, expired review, and an outdated approval after scope expansion.
- **SC-003** Distinguish success, failure, and unverified results in one three-item fault scenario. Restart or replay causes no duplicate mutations on executed items.
- **SC-004** A real model completes a short two- or three-step intent. Every outbound field is approved. User-visible errors and evidence contain zero credentials or restricted content. Verify no writes and visible status for ambiguous intent.

## Assumptions

The first controlled real source is an Obsidian-format test vault. GitHub Issues Connector fault coverage uses a synthetic fixture. Live remote acceptance requires authorization. The current actions are open and done, and administrative actions stay on the existing user paths.
