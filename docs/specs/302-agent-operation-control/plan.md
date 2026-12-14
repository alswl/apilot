# Implementation Plan — Agent operation control

## Summary

#302 host operation control is the foundation. Core/API is approved for the first batch. #300 submits inference proposals to the same entry point, and #301 composes them after Core acceptance. Verify completion, reopening, and readback in an isolated Obsidian-format vault. Use the existing-protocol GitHub Issues Connector fixture for partial success. Live remote sources and test authorization require separate approval.

## Technical Context

At the baseline, Core and desktop go.mod files declare Go 1.27.3. Core uses Cobra, Chi/Huma, and SQLite. Desktop uses MyGo. Go retains task-operations and receipt/reconcile. The Connector keeps its existing protocol. Reuse the Go service, HTTP, and Connector fixtures. The first batch covers the selected source and one inverse action. Measure time from review to dispatch and submission to readback. Decide thresholds once runtime evidence is available.

## Constitution Check

The repository constitution is a template. Follow the [engineering standards](../../standards/README.md), [database standards](../../standards/database.md), and [delivery guidance](../../dev/delivery.md). Keep business rules in services, persistence in DAL, entry points thin, and view state independent of MyGo. Review persistence and migration during implementation. Preserve the noninteractive CLI and manual-write contracts.

## Project Structure

### Documentation

This directory contains the specification, plan, tasks, inventory, trace, and requirements checklist. The plan carries research candidates, data model, contracts, and acceptance steps.

### Source Code

Keep the existing boundaries in `core/pkg/{server,services,dal,common,config,integrations}`, `core/pkg/presentation`, `desktop/internal/ui/workbench`, and `connectors/protocol`. Tasks list proposed file locations.

## Phase 0 — Candidates and review gates

- **G1 #302** Approve source, allowed actions, count and impact thresholds, recovery scope, and the trusted user channel. One confirmation covers one frozen proposal for five minutes. The first reversible, single-object Obsidian state action can auto-execute when permission and version are known and stable. Require review for the second write, multiple objects or sources, and GitHub Issues Connector state actions. Reject unknown identity, permission, or capability. Start with synthetic service checks and accept against a controlled Obsidian note. Remote tests need separate authorization and explicit scope.
- **G2 #300** The design candidate was OpenAI Chat Completions with an OpenAI model to be selected. Candidate runtime options were an isolated Pi process launched by Apilot or an existing Harness entry point. No Pi wiring or LLM settings were located at baseline. Package, version, pinning, invocation, permissions, lifecycle, cancellation, and tool restrictions were unknown. The POC must prove launch, bounded requests, timeout, cancellation, enforced data limits, redaction, and recorded versions. Pause live integration if tool and outbound controls cannot be enforced.
- **Credentials and outbound data** Store endpoint, model, and a credential reference. Use the existing GitHub Keychain, explicit-file backend, and HTTP redaction as precedents. Use a separate provider namespace and prefer host-managed credentials. If Pi requires a credential, prove request-only authority and process isolation in the POC. Require an HTTPS target, control redirects, and intersect source authorization, connector restrictions, allowed fields, and fields required for the intent. Use synthetic content and isolated credentials for the first real probe. Exclude task bodies, attachments, environment, notes, and connector credentials by default. Bound time, size, steps, and tool capability. Treat model output as an untrusted proposal. Events, errors, and evidence carry redacted typed fields.
- **G3 #301** Run Core self-tests for both prerequisites. Fix the composition commit, API/schema, Pi version, provider/model, and source configuration summary and record evidence and constraints. After independent acceptance, freeze the UI baseline and authorize implementation. Validate status bar, review, cancellation, per-item receipts, and readback separately after UI implementation.

## Phase 1 — Data, contract, and execution

- **Delegation and proposal** The host creates the delegation ID and maintains local user context and an append-only cumulative ledger. Freeze normalized actions, source and object, before/after values, baseline version, impact, recovery, object count, and cumulative action count in each proposal revision. Deduplicate by source and object and count actions separately. Executed and in-flight actions count toward later review. Narrowing creates a revision and invalidates the approval.
- **Trusted confirmation and cancellation** Bind the user, delegation, revision, and digest in a trusted host channel for five minutes. Agents may propose. A transaction arbitrates approval, cancellation, and dispatch rights. Pending review cannot enter the executable queue. Successful cancellation prevents dispatch. Once dispatch wins, return started or unverified state. Restart recovery also checks persistent authorization.
- **Admission and idempotency** After acquiring dispatch rights, recheck identity, scope, capabilities, baseline, and cumulative budget per item. Meaningful drift invalidates approval and requires review of affected remaining items. Derive stable request IDs from delegation, revision, and item. Reuse fingerprint conflict detection and receipt/reconcile with a persistent uniqueness check and state comparison. Review occurs before the existing Submit call because it schedules execution. The agent cannot access the legacy write path.
- **Results and recovery** Keep each decision and reason, actor, request ID, source locator, and redacted differences. Count only matching independent readback as success. Count a verified rejection as failure and unresolved results as unverified. Preserve uncertainty when the source cannot be confirmed and avoid blind retry. Restart reuses original operation state. Existing GitHub create recovery skips items lacking an issue ID. Recovery uses a fresh proposal and ID, rereads the source, and compares it with the previous verified state. Show drift and require new review. Single-item reversal offers no multi-item transaction guarantee.
- **Contract** Seven host endpoints on the existing Unix socket expose proposal, review, approval, narrowing, cancellation, and outcome projection. See the trace. The local user and private profile define the socket trust boundary. The agent receives an in-process Go capability bound to the delegation for limited reads and typed proposals. Dispatch still follows `POST /task-operations` semantics. Existing GET receipt and POST reconcile continue to serve compatible callers. Connector mutate/reconcile are unchanged.
- **Acceptance** Synthetic sources cover cancellation, insufficient permission, approval races, and restart. The fault fixture distinguishes success, failure, and uncertainty across three items and records invocation counts and readback. Complete, read back, reopen, and read back a controlled note. Change the source between operations to test drift. After G2 use a real model with synthetic data. At G3 freeze the composition candidate and replay explicit and ambiguous short intents, then independently accept Core and UI in that order.

## Complexity Tracking

The host adds delegation and review state to preserve cumulative counts, trusted confirmation, and restart arbitration. Existing executors and receipts retain their responsibilities. #302 synthetic contracts and inventory, #300 synthetic outbound contracts and Pi research, and #301 runtime-independent acceptance design can proceed in parallel. Real Pi POC, #300/#301 implementation, and desktop UI require the relevant authorization.
