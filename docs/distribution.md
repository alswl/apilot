# Distribution

`make app` builds the App, bundles the standalone CLI, signs ad hoc, and creates
`build/darwin-arm64/apilot-VERSION-arm64.dmg` using MyGo's native disk-image builder.
The image contains apilot and an Applications shortcut with a Finder drag layout.
Use this local build for development verification. Ad-hoc signing requires no
Apple signing credentials.
`packaging/darwin/package-downloads.sh` verifies signatures and the image checksum, then
exports DMG, App ZIP, CLI archive, provenance and SHA256SUMS into `dist/`.
It requires a clean checkout and checks the Go VCS revision and clean-build
flag in the App, bundled CLI, GitHub Issues helper and standalone CLI before
and after archiving. Development packages use `packaging/darwin/build-dev.sh`,
which builds the fixed commit in an independent local checkout so Go's VCS
metadata cannot come from the enclosing checkout of a linked worktree.

`desktop/mygo.json` is the shared configuration. `make app` stages the CLI under
`desktop/resources/darwin-GOARCH/bin/`, then explicitly selects that MyGo build target;
resources from other targets are excluded. Current download packaging remains
macOS arm64. Linux/Windows application builds are not yet supported. The
packaging checks read macOS 12.0 deployment metadata and the Go 1.26.11 /
jsonv2 / CGO settings from the App, CLI and GitHub Issues helper.

The bundled Pi 0.84.1 runtime has a separate macOS 13.0 minimum. On macOS 12,
Pi-backed provider connection checks and task inference return
`runtime_unavailable`. The workbench, direct assistant chat and local
clarification remain available. Packaging checks the pinned archive checksum,
bundled binary integrity and signatures on every supported build host. Hosts
below macOS 13 skip the dynamic Pi version probe after static verification, and
macOS 13 or later requires that probe to pass. Native macOS 12 acceptance
requires a separate run on that OS.

## Install and first launch

Open the DMG, drag Apilot to Applications, eject the image, and open the installed
App. It resides in the menu bar and opens the Workbench window on demand. In
Settings → Command Line, link the bundled CLI to `~/.local/bin/apilot`. The
installer requires no administrator password and never overwrites an existing
file or a different symlink. Installation is disabled while running from the
DMG or an App Translocation path. Move the App to `/Applications` or
`~/Applications` before installing the link.

If needed, add `export PATH="$HOME/.local/bin:$PATH"` to `~/.zshrc` and open a
new terminal. Verify the connection with `apilot status --json`. The CLI
requires a running local service. Apilot starts it when needed, or you can run
it in the foreground without opening a window. Quit the existing App first
if it owns the same data directory.

```sh
"/Applications/Apilot.app/Contents/MacOS/Apilot" --serve
```

For GitHub access through a proxy, set `HTTPS_PROXY` in the environment that
starts the App or Core service. Use `NO_PROXY` to bypass it for selected hosts.
Go's HTTP transport also supports the lowercase forms. Core and the bundled
GitHub Issues helper use these options for device authorization and API requests.
Set them before starting the service. Setting them on the CLI alone has no
effect because it connects to the running service.

Remove the link to uninstall the CLI. Moving or deleting the App breaks the
link. Reinstall it after relocating the bundle.

## Developer ID signing and notarization

A Developer ID Application certificate can sign multiple apps belonging to the
same team; apilot keeps the independent bundle identifier `com.alswl.apilot`.
Do not revoke an existing certificate to add this app. Use a repository-scoped
secret copy of the certificate and keep access limited to trusted maintainers.
Apple notarization requires Developer ID signing, hardened runtime and timestamps:
[Apple's distribution requirements](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution).

Configure these GitHub repository Secrets through GitHub Settings → Secrets and
variables → Actions (never commit or paste private keys into an issue/chat):

| Secret | Value |
| --- | --- |
| `APPLE_CERTIFICATE_P12_BASE64` | Base64 of a Developer ID Application certificate exported with its private key as password-protected `.p12` |
| `APPLE_CERTIFICATE_PASSWORD` | Export password |
| `APPLE_SIGNING_IDENTITY` | Full `Developer ID Application: Name (TEAMID)` identity |
| `APPLE_API_KEY_P8_BASE64` | Base64 of an App Store Connect **team** API private key |
| `APPLE_API_KEY_ID` | API key ID |
| `APPLE_API_ISSUER_ID` | Team API issuer UUID |

After configuring all six, set repository Variable `APPLE_SIGNING_ENABLED=true`.
When false/unset, downloads remain ad hoc and metadata says `notarized: false`.
When enabled, a missing/invalid secret or failed notarization fails the signed build;
it never silently publishes an unsigned replacement.

## Development artifacts and tagged releases

Each push to `master` produces an ad-hoc signed macOS arm64 development package.
For routine acceptance, use the artifact from the exact commit's successful
[Build macOS run](https://github.com/alswl/apilot/actions/workflows/build.yml?query=branch%3Amaster).
The App and CLI report `<base>-dev.g<short-sha>`. Record the full commit from
`build-info.json` and the run URL with the acceptance result. Actions artifacts
are retained for seven days. A manual run on `master` with `notarize=false`
also builds the development package.

Pushed `v*` tags publish GitHub Releases. The tag must match `desktop/mygo.json`.
Those builds use signing and notarization when enabled. A manual run with
`notarize=true` produces a signed Actions artifact for temporary verification.
The macOS packaging job has a 15-minute signing step limit.

`packaging/darwin/sign-release.sh` imports the certificate and stores notarytool
credentials in a temporary keychain. MyGo builds the App and signs its bundled
CLI. The packaging step signs the GitHub Issues helper in
`Contents/Helpers/connectors`, writes its manifest in
`Contents/Resources/connectors` using the signed helper's SHA-256, and seals the
App. The bundle inventory permits only GitHub Issues in those directories.

The packaging step builds and signs the DMG, submits it once to Apple, and
staples the image and original App. The standalone CLI archive uses the signed
CLI inside that image. The App ZIP uses the stapled original bundle. Verification
checks the bundle and helper signatures, the Connector manifest and the image.
The release script restores the keychain search list and packaging config on
exit.

Published downloads are Developer ID signed and notarized when their
`build-info.json` reports `signing: developer-id` and `notarized: true`.
Local development builds use ad-hoc signing. Prerelease labels remain visible in the
App and CLI; signed bundles use the numeric base version in Apple's version keys.
Check each download's metadata and
`SHA256SUMS`; do not infer signing from its filename.

## Brand assets

Committed masters and their provenance live in [design/brand](../design/brand/README.md).
`make icons` renders the App and menu marks with pinned Go dependencies;
normal builds need no image-generation service.
