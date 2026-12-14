# Review trace and consistency checks

Baseline `52d1ecc6b938392498d1aa1e9dbda6c5f75d1dff`. The design uses the supplied acceptance scope for alswl/issues.

| Requirement | Design coverage | Tasks |
|---|---|---|
| FR-001 | Inventory of eight families and four writable source classes | T003 |
| FR-002 / SC-002 | Shared entry point, impact assessment, preview, approval, narrowing, and cancellation | T004–T007 |
| FR-003 | Cumulative ledger, trusted confirmation, idempotency, and revalidation | T004–T008 |
| FR-004 / SC-001 / SC-003 | Independent readback, per-item audit, recovery, and drift | T007–T010 |
| FR-005 / SC-004 | G2, minimum egress, credential handling, status, and redaction | T002, T011, T013, T015–T016 |
| FR-006 / SC-004 | G3, short-intent control, and the Core/API and UI sequence | T012–T016 |
| FR-007 | Local compatibility, source capabilities, protocol, and regression | T001, T003, T006–T007, T017 |

| ID | Priority | Review question | Exit condition |
|---|---|---|---|
| U1 | High | Trusted user channel, expiry, count threshold, and allowed actions | G1 defines identity, conservative defaults, frozen scope, and atomic arbitration |
| U2 | High | Pi runtime boundary, model, credentials, and data egress | G2 approves POC and controlled live input and fixes runtime version and isolation evidence |
| U3 | Medium | Real source, remote test permission, and independent reviewer | Select an isolated source and inverse action, then record reproducible evidence in G3 |
| U4 | Medium | Capability denominator for dynamic connector instances | Read capabilities and mapping in the test scope and demonstrate denial for disabled, unauthorized, or unknown capabilities |

Static analysis covered 7/7 functional requirements, 4/4 success criteria, and 17/17 tasks, with no duplicate requirements, unmapped tasks, or conflicting designs found. Four review questions remain as gates for later phases. The constitution is a template. Layering, compatibility, and verification order were checked against the repository's engineering standards.

## Spec Kit workflow notes

The design follows the repository spec, plan, tasks, and checklist templates in this directory. Branch and commit hooks, feature.json writes, and context updates were skipped. An explicit directory replaced the branch- and feature.json-dependent setup command. Read-only prerequisite checks used command-scoped FEATURE_DIRECTORY and FEATURE for task and analysis stages. Research, model, API, and acceptance are incorporated in the plan. The checkout's specs symlink points outside the product tree, so these documents and evidence links use docs/specs. The design pass did not change product code or run runtime checks.

## #302 Core/API first batch

The approved first Core batch uses the baseline and six reviewed design files. Allowed actions are open/done on Obsidian and the registered GitHub Issues Connector. The host accepts only authorized objects. Connector actions require current scope membership, writable setup, an available action, and the source version. Approval, cancellation, revisions, and dispatch intent persist per local profile. Manual task-operations remain available. The agent capability does not receive the Unix socket or the service instance. Pi host socket isolation requires separate evaluation.

The host uses the existing Workbench Unix socket. OpenAPI and the generated client document the routes and types.

| Method | Relative to /v1/workbench | Behavior |
|---|---|---|
| POST | /agent-delegations | Create the host-authorized scope from object_ids |
| PUT | /agent-delegations/{delegation_id}/proposals/{proposal_id} | Submit typed actions. Replaying the same proposal_id reuses the result |
| GET | Same proposal path | Return revision, digest, impact, cumulative count, before/after state, reversibility, and per-item results |
| POST | Proposal path /decision | Approve or cancel with digest and approve |
| POST | Proposal path /revision | Refresh the source baseline or narrow scope with digest and actions |
| POST | Proposal path /reconcile | Read back uncertain items using the original operation IDs |
| POST | Proposal path /recovery | Draft a new recovery proposal with request_id and recovery_id |

Manual and `apilot workbench task operation submit/show/reconcile` paths remain available. The agent uses the host-issued Go capability `WorkbenchAgentAccess` with only `ReadTask` and `Propose`. No CLI subcommand was added in this batch. Changed source permission or version blocks affected unsubmitted writes. Affected later items in a batch require a new proposal and confirmation.

The independent replay uses Homebrew Go 1.27.4 with temporary directories for synthetic data and the disposable profile.

```sh
export PATH=/opt/homebrew/opt/go/bin:$PATH GOTOOLCHAIN=local
go -C core test ./pkg/services ./pkg/server ./cmd/apilot -run '^Test(WorkbenchAgentControl(Vault|ConnectorPartial|HTTP)|WorkbenchHTTPObsidianOperationReplay|WorkbenchCLIOperationRoutes)$' -count=1 -v
make GOTOOLCHAIN=local test-core
make GOTOOLCHAIN=local check-openapi
make GOTOOLCHAIN=local test-connectors
```

Live-source verification is limited to an isolated Obsidian-format note and loopback test bridge. Pending review can be read without entering the operation queue. Results use `succeeded`, `failed`, `pending_verification`, and `not_started`. Recovery compares verified and current source revisions and shows drift and the proposed state. A Connector fixture verifies a rejection, a successful readback, and a write whose response was lost, then resolves the uncertain result using the original operation ID. Remote providers, UI, Pi, and short intents are outside this batch.

## Cumulative approval correction

A GET proposal response with `review_stale` indicates that its frozen range differs from the current delegation ledger. Submit the old digest to `POST /revision` to get a new range and digest, then confirm with the new digest. The host rechecks the ledger under lock. Approval of the old scope returns HTTP 409 / `STALE_REVISION`. Moving from granted dispatch rights to submitted keeps the same scope. Existing receipts and cancellation remain queryable.
