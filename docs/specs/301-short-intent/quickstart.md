# #301 Short-intent integration verification

Core/API connects a user-triggered short intent to #300 Pi inference and the #302 operation control entry point. Verify the commit containing this guide. The original integration started from BYOK candidate `d94475517955a5a9f4a9e3ff31a4f80c53553737` and the separate #302 stale-approval fix `f1a8bc9b986e9f0f744459f5fe58107d2a76070a`.

## Contract

In a BYOK-configured profile, submit `purpose: short_intent`, `allow_egress: true`, `delegation_id`, `object_id`, and `intent` to `POST /v1/workbench/byok/runs`. The first scope supports one selected, authorized, writable Obsidian task. Common short English and Chinese expressions can complete or reopen it.

- Complete, for example `Could you mark this task as done?` or `请把这项任务标记为已完成。`.
- Reopen, for example `Please reopen this task.` or `请重新打开这个任务。`.
- The two synthetic English examples from the previous candidate remain supported.

The host accepts only a complete match for a bounded action phrase. It normalizes the phrase and sends that meaning with the current `open`/`done` state to Pi. Pi returns `complete`, `reopen`, or `clarify`. Outbound requests exclude the original phrasing, target-state field, title, body, path, and object ID. The host checks the returned action against the interpreted intent, authorization, and source revision. A missing target or key fact, ambiguity, contradiction, compound request, or extra content returns `needs_input`, a question and choices, and zero source writes. Localized choices include `完成选中的任务`, `重开选中的任务`, and `取消`. Explicit authorization violations return HTTP 403.

Poll `GET /v1/workbench/byok/runs/{id}`. Successful inference returns `proposal_id`. The audit shows the provider, endpoint, model, state read, and approved outbound fields. Inference success means the operation control entry point received the proposal. Use `GET /v1/workbench/agent-delegations/{delegation_id}/proposals/{proposal_id}` to see the durable audit, action, impact, digest, and item results.

The first reversible, single-object action can execute under #302's low-impact rule. The second write in the same delegation enters `review` before a host decision via `/decision`. If the ledger changes, get a new digest via `/revision` before confirming. Item outcomes are `not_started`, `pending_verification`, `failed`, or `succeeded`. Success requires source readback. Existing `/reconcile`, `/recovery`, and manual entry points retain their semantics.

## Independent synthetic acceptance

```sh
export PATH=/opt/homebrew/opt/go/bin:$PATH GOTOOLCHAIN=local GOPROXY=off
go -C core test ./pkg/services -run '^TestWorkbench(EverydayReopenIntent|ShortIntentGrammar)$' -count=1 -v
APILOT_TEST_PI=1 go -C core test ./pkg/server -run '^TestWorkbenchBYOKUnixAPI$/^ShortIntent$' -count=1 -v
go -C core test -race ./pkg/services -run '^TestWorkbenchAgentControl(Vault|ConnectorPartial)$' -count=1 -v
```

Grammar tests cover supported and refused phrases. The Unix API fixture uses real Pi, a loopback TLS provider, and an isolated Obsidian note. It checks normalized English and Chinese completion and reopening, reviewed recovery, and independent disk readback. Missing targets, ambiguity, compound actions, private text, and contradictory model results produce zero writes. #302 tests cover stale approval, cancellation races, stable request IDs, restart recovery, and partial success. Bare Go tests use the pinned Pi and Node described in the [BYOK guide](../300-byok-core/quickstart.md). The packaged arm64 App uses its bundled runtime.

## Windowless live DeepSeek verification

1. Start the candidate executable with `--serve` and a new private `APILOT_DATA_DIR`. Use the [BYOK guide](../300-byok-core/quickstart.md) to locate the socket and enter the approved real-provider test credential without echo.
2. Run `python3 docs/specs/301-short-intent/obsidian_fixture.py` in a separate terminal. It creates one synthetic Markdown task and a loopback TLS bridge in a new temporary directory. It needs Python 3 and `/usr/bin/openssl`. Keep it running. Its `connection_file` contains synthetic bridge configuration and `note` locates the independent source readback.
3. Set `apilot_http_socket`, `connection_file`, and `note` to those paths. Register and select the synthetic task.

```sh
api="http://apilot/v1/workbench"
conn_id=$(curl -fsS --unix-socket "$apilot_http_socket" -X PUT \
  -H 'Content-Type: application/json' --data-binary "@$connection_file" "$api/connections" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
# Wait until the connection has synced and exposes one synthetic task.
object_id=
for attempt in $(seq 1 30); do
  object_id=$(curl -fsS --unix-socket "$apilot_http_socket" "$api/tasks?connection=$conn_id" \
    | python3 -c 'import json,sys; items=json.load(sys.stdin)["items"]; print(items[0]["source_object_id"] if len(items)==1 else "")')
  [ -n "$object_id" ] && break
  sleep 1
done
test -n "$object_id"
delegation_id=$(printf '{"object_ids":["%s"]}' "$object_id" \
  | curl -fsS --unix-socket "$apilot_http_socket" -H 'Content-Type: application/json' --data-binary @- "$api/agent-delegations" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
```

4. Explicitly send the first synthetic intent.

```sh
run_id=$(printf '{"purpose":"short_intent","allow_egress":true,"delegation_id":"%s","object_id":"%s","intent":"Could you mark this task as done?"}' "$delegation_id" "$object_id" \
  | curl -fsS --unix-socket "$apilot_http_socket" -H 'Content-Type: application/json' --data-binary @- "$api/byok/runs" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
curl -fsS --unix-socket "$apilot_http_socket" "$api/byok/runs/$run_id"
# After inference succeeds, set proposal_id from the response.
curl -fsS --unix-socket "$apilot_http_socket" "$api/agent-delegations/$delegation_id/proposals/$proposal_id"
cat "$note"
```

5. If a second action is authorized, reuse the delegation and object and send `Please reopen this task.` or `请重新打开这个任务。`. Inspect the proposal and completed note before calling `POST .../proposals/{id}/decision` with `{"digest":"<current digest>","approve":true}`. Poll the receipt and check that the note reopened. To test recovery in the fixture vault, pass the item's `request_id` and a new `recovery_id` to `/recovery` and confirm the returned proposal. If `review_stale` is true, first send the old digest and retained `actions` to `/revision`, then confirm the new digest.
6. Record redacted audit and receipts, the candidate commit, and the time. Clear the isolated profile's BYOK configuration before stopping both processes. A normal fixture shutdown removes the temporary vault.

## macOS Workbench replay

Run `make dev-test SCENE=workbench-delegation` in the candidate checkout. The selector is `^TestDevWorkbenchDelegation`. Use `make dev SCENE=workbench-delegation` interactively. Set `APILOT_DEV_LANGUAGE=en` or `zh-Hans` for the preferred language. This in-memory fixture simulates one authorized Obsidian task and redacted provider state. No credential is required.

1. Open provider settings in the status bar. Enter `Fixture Provider`, `https://provider.example/v1`, and `fixture-model`, then save and test the connection.
2. Select **Delegate task** using the sparkles button in the task detail or the command palette. Send `Update this task.` and observe the clarification choices and unchanged source state. **Complete task** fills the draft. Send it explicitly and check completion readback.
3. In the same delegation, send `Please reopen this task.` or `请重开这项任务。`. Inspect the two-write cumulative scope and the still-complete source. Cancel and check the state again. Resend, confirm, and inspect reopening readback. **Propose recovery** opens a new review.
4. Escape dismisses the active settings dialog or delegation panel. Hiding a panel keeps that window's delegation. **Cancel proposal** is a separate action. Use the settings delete action and its secondary confirmation to clear configuration.

Build and verify the signature using the existing MyGo packaging chain and the configured Go module source or cache.

```sh
export PATH=/opt/homebrew/opt/go/bin:$PATH GOTOOLCHAIN=local
make check-workbench dev-test SCENE=workbench-delegation
make MYGO_BUILD_FLAGS='-skip-dmg -skip-notarize' app
codesign --verify --deep --strict build/darwin-arm64/Apilot.app
make VERIFY_SKIP_BUILD=1 verify-ui verify-lifecycle
```

For live desktop verification, use the same disposable profile and synthetic Obsidian fixture as above. Launch `build/darwin-arm64/Apilot.app/Contents/MacOS/Apilot --workbench --language en` with that profile and trigger each step in the UI. The authorized reviewer configures the test provider through the controlled path or reuses the isolated setup. Compare the UI outcome with the fixture note. Runtime diagnostics are available from the status bar. The signed arm64 App carries Pi 0.84.1 and does not depend on a separate Node or Pi installation.
