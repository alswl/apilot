# #300 Core/API BYOK verification

The scope correction followed the initial candidate `eecd52eaa5fab6cdc5fc3ac3a2571fb500219116`. The connection-check fix followed configurable-provider candidate `f2d6872340303832a646355ffaedf699a5414ff8`. Verify the commit containing this guide. DeepSeek and deepseek-flash are the approved live verification sample.

## Runtime and outbound data limits

- The macOS Keychain uses a BYOK namespace per Apilot profile. The configuration database stores the normalized provider, endpoint, model, compatibility settings, and a separate credential reference. The configuration API returns public settings and status only.
- The signed macOS arm64 App runs standalone Pi 0.84.1 from `Contents/Resources/pi-runtime/pi` with `PATH=/usr/bin:/bin`. It checks the version in an empty private directory. A missing or incorrect bundled runtime returns `runtime_unavailable` without falling back to Homebrew. A bare development host uses the pinned `/opt/homebrew/bin/pi` 0.84.1 and `/opt/homebrew/bin/node` v26.15.0.
- Pi runs with an allowlisted environment and isolated HOME, TMPDIR, XDG, agent, and session directories. It uses `--offline --no-approve --no-tools --no-extensions --no-skills --no-prompt-templates --no-themes --no-context-files --no-session --thinking off --provider apilot-byok --model apilot-chat --system-prompt <fixed-system-instruction> --print`. The synthetic or normalized user prompt is sent on stdin.
- Pi receives a random, one-use loopback grant. The host checks the exact approved messages and constructs HTTPS using the chosen model ID. The local alias avoids interpreting model configuration as Pi selection syntax. The private temporary directory stays local. The host retrieves the credential from Keychain and adds it only to the approved origin's Authorization header. The transport disables environment proxies and redirects, verifies TLS, and limits inference to one upstream request, 40 seconds, and 256 output tokens. The configured limit field is either `max_tokens` or `max_completion_tokens`. Generic providers default to the former and official OpenAI to the latter. Only the combination of the DeepSeek provider identifier and its official HTTPS origin adds `reasoning_effort: none`. [DeepSeek Chat Completions](https://api-docs.deepseek.com/api/create-chat-completion/)
- First setup accepts an OpenAI Chat Completions-compatible provider, HTTPS base URL, credential, and nonempty model ID. The host normalizes the host, port, and trailing slash. It rejects userinfo, queries, fragments, ambiguous paths, and nonpublic outbound addresses. The request keeps the configured base path and appends `/chat/completions`. An empty path on the official OpenAI origin defaults to `/v1`. Include `/v1` in other compatible base URLs when required. Changing the provider or base URL requires a new credential. The existing reference stays with the original target.
- The process environment is isolated and Pi runs with the current user's permissions. Packaging verifies the official arm64 release archive SHA-256, preserves its resource tree, signs the executable and its native modules, and seals the parent App. The runtime needs no external Node installation. [Upstream release](https://github.com/earendil-works/pi/releases/tag/v0.84.1)
- `connection_check` uses a fixed synthetic prompt. `task_state` reads one authorized Obsidian task and sends only current and desired `open`/`done` values. Titles, bodies, object IDs, paths, notes, attachments, and connector data stay local. Connector data is rejected because a usable outbound authorization binding is unavailable. The proposal must exactly match the desired state and goes to #302 for review. Recovery and source writes use the existing #302 entry points.

## Unix API

| Method | Path | Result |
|---|---|---|
| GET | `/v1/workbench/byok/config` | `unconfigured`, `configured`, `credential_invalid`, or `configuration_invalid`, plus the latest run |
| PUT | `/v1/workbench/byok/config` | Set provider, endpoint, model, and write-only credential. Optional `token_limit_field` overrides the compatibility default. Use the same route to replace an invalid credential |
| DELETE | `/v1/workbench/byok/config` | Remove the current profile's credential and configuration. Cancel an active run first |
| POST | `/v1/workbench/byok/runs` | Explicitly authorize outbound data and receive the active run ID |
| GET / DELETE | `/v1/workbench/byok/runs/{id}` | Read or cancel the current run |
| GET | `/v1/workbench/events` | SSE change notifications. Read status again after an event |

`configured` means settings exist. Connectivity is verified by `succeeded/connection_verified`. The host requires bounded SSE with valid text deltas, `stop`, and a complete `[DONE]`, and checks that Pi exits normally with the same nonempty reply. The wording may vary. Error frames, empty streams, and truncation report `failed/invalid_response`. Task proposals still strictly match approved `open` or `done`. Rejected credentials report `failed/credential_invalid`. The API excludes raw errors and model text. While a successfully written outbound request is in flight, a running status can carry the redacted code `sending`. Run status lasts for the host process, while settings and credentials survive restart. [DeepSeek Chat Completions](https://api-docs.deepseek.com/api/create-chat-completion/)

## Local tests

```sh
export PATH=/opt/homebrew/opt/go/bin:$PATH GOTOOLCHAIN=local
APILOT_TEST_PI=1 go -C core test ./pkg/dal ./pkg/server ./pkg/integrations -run '^TestWorkbenchBYOK(AcceptsCompatibleProvider|TargetNormalization|ProviderMigration|CompletionStream|UnixAPI|PiHTTPFixture)$' -count=1 -v
APILOT_TEST_PI=1 go -C core test -race ./pkg/server ./pkg/integrations -run '^TestWorkbenchBYOK(CompletionStream|UnixAPI|PiHTTPFixture)$' -count=1
APILOT_TEST_PI=1 make GOTOOLCHAIN=local TEST_FLAGS=-count=1 test-core
make GOTOOLCHAIN=local check-openapi
make GOTOOLCHAIN=local TEST_FLAGS=-count=1 test-connectors
```

The fixtures use real Pi and a loopback TLS HTTP server. They reproduce the original rejection of an alternate HTTPS base URL and model and cover two provider request shapes, provider-specific parameters, credential binding on origin changes, invalid credentials, redirect rejection, migration, cancellation, timeout, status events, outbound limits, redaction, cleanup, and #302 pending review. The fixture uses synthetic credentials and a temporary credential backend. The connection-check regression uses a 17-character synthetic reply and verifies that complete streams pass while HTTP 200 empty streams, error frames, missing termination, and token-limit truncation fail. The original windowless live sample produced valid SSE but hit the old marker check. The corrected candidate needs an independent live provider run.

## Verify the signed runtime

Build with `make MYGO_BUILD_FLAGS='-skip-dmg -skip-notarize' app`. Use `APILOT_PI_ARCHIVE` to supply a local copy of the official asset, or let the build fetch the pinned release asset. Both paths require archive SHA-256 `683c84261f40b870b4a7ccf181a48ad6ecd71853b0112d1bb617539530c6121d`. The runtime provenance file records each native file's pre- and post-signing SHA-256. The build verifies the version with only system directories on PATH.

```sh
app="$(pwd)/build/darwin-arm64/Apilot.app"
codesign --verify --deep --strict "$app"
python3 packaging/darwin/pi_runtime.py "$app"
scratch=$(mktemp -d)
go -C core test -c -o "$scratch/pi-fixture.test" ./pkg/integrations
env -i PATH=/usr/bin:/bin HOME="$scratch" APILOT_TEST_PI=1 \
  APILOT_TEST_PI_APP="$app/Contents/MacOS/Apilot" \
  "$scratch/pi-fixture.test" -test.run '^TestWorkbenchBYOKPiHTTPFixture$' -test.v
```

The fixture exercises the installed Pi executable and upstream request boundary using local TLS and synthetic data. Release review must verify redistribution obligations for the upstream standalone runtime and its statically linked components. See the notices inside the bundle.

## Independent live verification

Use the executable from the fixed candidate App. Set `apilot_candidate` to its absolute `Contents/MacOS/Apilot` path. Create a disposable profile and launch the windowless host. Use that profile's Workbench Unix socket to verify Keychain storage, isolation, and outbound inference.

```sh
apilot_test_profile=$(mktemp -d /tmp/apilot-byok-real.XXXXXX)
printf '%s\n' "$apilot_test_profile"
PATH=/usr/bin:/bin APILOT_DATA_DIR="$apilot_test_profile" "$apilot_candidate" --serve
```

In a second terminal, set `apilot_test_profile` to the printed path and derive the matching socket.

```sh
apilot_http_socket=$(python3 - "$apilot_test_profile" <<'PY'
import hashlib, os, sys
profile = os.path.abspath(sys.argv[1])
print(os.path.join(os.path.expanduser("~/Library/Caches"), "apilot", hashlib.sha256(profile.encode()).hexdigest()[:10], "http.sock"))
PY
)
```

The Python prompt reads the key without echo and sends it to the local API via stdin. It exits when a safe terminal is unavailable.

```sh
python3 - "$apilot_http_socket" <<'PY'
import getpass, json, subprocess, sys, warnings
warnings.simplefilter("error", getpass.GetPassWarning)
key = getpass.getpass("Isolated DeepSeek test key: ")
payload = json.dumps({"provider": "deepseek", "endpoint": "https://api.deepseek.com", "model": "deepseek-flash", "credential": key})
subprocess.run(["curl", "--silent", "--show-error", "--fail-with-body", "--unix-socket", sys.argv[1],
                "--request", "PUT", "--header", "Content-Type: application/json", "--data-binary", "@-",
                "http://apilot/v1/workbench/byok/config"], input=payload, text=True, check=True)
PY
curl --silent --show-error --fail-with-body --unix-socket "$apilot_http_socket" \
  --header 'Content-Type: application/json' --data-binary '{"purpose":"connection_check","allow_egress":true}' \
  http://apilot/v1/workbench/byok/runs
```

Set `apilot_run_id` to the response ID and poll for `succeeded/connection_verified`. Record the redacted response, candidate commit, Pi version, and time. Clear the test configuration, check for `unconfigured`, and stop the host.

```sh
curl -fsS --unix-socket "$apilot_http_socket" "http://apilot/v1/workbench/byok/runs/$apilot_run_id"
curl -fsS --unix-socket "$apilot_http_socket" -X DELETE http://apilot/v1/workbench/byok/config
```
