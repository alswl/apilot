# Workbench usage

Use the local Workbench Unix API to query recorded usage. The endpoint is
`GET /v1/workbench/usage`. The CLI reads the same response.

```sh
apilot workbench usage --view models --from 2026-12-17T00:00:00Z --to 2026-12-19T00:00:00Z --json
apilot workbench usage --view sessions --from 2026-12-17T00:00:00Z --to 2026-12-19T00:00:00Z --json
apilot workbench usage --view sync --group-by scope --connector fixture \
  --from 2026-12-17T00:00:00Z --to 2026-12-19T00:00:00Z --json
```

Both bounds are required RFC3339 timestamps. The interval includes its first
instant and excludes its last. Each daily bucket is the intersection of the
requested interval with a UTC calendar day. Queries accept at most 90 daily
buckets. `days` and `totals` cover all matching groups before pagination.
`limit` (default 50, max 100) and `offset` page stable group keys. Each
returned group has its complete daily series.

## Models and Sessions

One confirmed request represents one client completion round. Written-request or
HTTP-response evidence confirms dispatch. Tool continuations and automatic titles
count as separate rounds. Existing product inference through Pi uses the same
recorder. Connection probes and requests rejected before reservation are
excluded. A dispatch that cannot be resolved is counted separately in
`dispatch_unknown`. Ledger reservation failure prevents the request from
leaving Core. A crash after reservation can leave an unknown dispatch without
replaying the request. The ledger contains no prompts, replies, endpoints or
credentials.

Models groups by the provider ID and requested model. Sessions groups by
conversation ID, `unassigned` or `deleted`. Deletion detaches the conversation
ID while retaining anonymous counts and model totals for the profile lifetime.

`model_capture_since` is the first activation time for this profile. Coverage
`none` means the interval predates capture, `partial` straddles the start, and
`complete` begins at or after the start. Coverage describes availability of
the recorder. It gives no guarantee that dispatch was confirmed or tokens were
reported. A pre-capture request count is null. A covered interval with no
confirmed sends reports zero. Each token direction returns a nullable subtotal
and `known_samples`. Zero samples yields null, while an explicit provider zero
is a known sample. Compare the sample count with confirmed requests before
interpreting a subtotal. Chat Completions usage is read from valid finish or
trailing usage frames. Core does not ask providers for extra usage fields.

## Sync

Group by `connection` (default) or `scope`. The existing connector, connection,
scope, mode and status filters apply before aggregation. Success and running
retain their existing definitions, all other terminal states count as failed.
A successful run with no changes counts as `no_changes`.

Coverage is `retained_records_only`. An empty day means no matching retained
rows. Sync request count is the subtotal from usage-complete rows, with its
denominator in `requests_known_runs`. `partial_runs` includes any matching row
whose Connector usage is incomplete. Duration is the sum of observed elapsed
milliseconds and its sample count. Missing duration contributes no sample.
Legacy connection attempt JSON is outside this report. The original
`/sync-usage` and `/sync-runs` responses retain their wire contracts.

## Independent fixtures

Run these with a fresh synthetic HOME and APILOT_DATA_DIR. Use the pinned Go
toolchain and pre-populated caches for offline execution.

```sh
go -C core test ./pkg/server -run 'TestWorkbench(UsageCapturesRealConversationRounds|RemainingMVPRunsAndUsage)$' -count=1 -v
go -C core test ./pkg/dal -run '^TestWorkbenchUsageMigrationRollbackAndUTCWindows$' -count=1 -v
go -C core test ./cmd/apilot -run '^TestWorkbenchCLIOperationRoutes$' -count=1
```

The first test sends a synthetic approved conversation through the real Core
sending path and captures tool continuation, title, unknown and reservation
failure cases with an injected transport. Real connector synchronization in
the second fixture emits PAY/OPS runs, including partial and limited reads.
The migration fixture adds exact-boundary, real-zero and missing values,
verifies rollback, and reopens an upgraded synthetic profile. The opt-in
`APILOT_TEST_PI=1` invocation of `TestWorkbenchBYOKUnixAPI` requires the
project-pinned local Pi and Node runtimes and uses synthetic TLS transport.
