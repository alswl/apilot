# Engineering standards

Use the Go CLI and server guides for fixed layers, downward dependencies, thin entry points and per-command `init()` registration. The table below records platform choices without waiving those structural rules.

| Source | Pinned commit | Local files |
| --- | --- | --- |
| [alswl/guides](https://github.com/alswl/guides) | `e34c0006b2b79aad61dfd1a6e3a881ff7372cac7` | [Go CLI](guides/go-cli-guides.md), [Go service principles](guides/go-server-guides.md), [macOS UI](guides/macos-app-ui-guide.md), [macOS UI 中文](guides/macos-app-ui-guide.zh-CN.md), [information modeling](guides/fe-page-guide-antd.md) |

The copies preserve upstream wording and attribution. Links to editions or demos outside this selection point to that pinned upstream commit. To update, compare the selected files at a new commit, repeat those link adaptations, and review the exceptions below. No standalone license file was present in the pinned source.

| Topic | apilot convention |
| --- | --- |
| Package layout | Application code uses the fixed `pkg/config`, `pkg/server`, `pkg/services`, `pkg/managers`, `pkg/dal`, `pkg/integrations`, `pkg/common` layers. The framework-independent presentation package is `core/pkg/presentation`; MyGo UI remains in `desktop/internal/`. |
| Entry points | Both `main.go` files only call `os.Exit(Execute())`. Each CLI command/subcommand has its own file under `core/cmd/apilot/` and registers with its parent in `init()`. |
| Business rules | Commands call services; server adapters call the Application Service. Services depend on a constructor-injected storage interface; DAL owns SQL. Files are grouped by entity within each layer. |
| UI | MyGo rendering and platform callbacks stay in UI; drafts/state projections must not depend on MyGo. |
| Desktop layout | Keep UI and `mygo.json` under the `desktop/` Go module, and service/CLI packages under the `core/` Go module; use MyGo `resources/<goos>-<goarch>/` overlays for target executables. Brand masters live in `design/`, platform distribution in `packaging/<goos>/`. OS syscalls stay in platform adapters, outside business rules. |
| HTTP API paths | Versioned business routes use `/v{version}/{module}/{resource}`. The module segment follows business ownership, for example `/v1/workbench/tasks`. |
| Storage/configuration | Existing SQLite migrations, macOS data paths and environment patches; no ORM, HTTP server or Viper migration. Use the [Apilot database standard](database.md) for table naming and schema ownership. |
| Tests/checks | Standard Go tests, race, formatting and vet. No additional assertion/lint dependency is required. |
| Version | `pkg/common.Version` and `mygo.json` must agree; packaging verifies actual binaries. |
| Automation | Existing noninteractive CLI contract takes precedence over generic confirmation examples. |

Only the domain modeling principles from the information-page guide apply; Ant Design/Web/TUI stacks and demos are outside this project.

## Product design and user documentation

Use the [Apilot macOS UI standard](apilot-macos-ui.md) for workbench structure, typography, colors, component states and design review. It applies the pinned macOS guide to the local app. The project-owned [Soft Color guide](guides/apilot-home-soft-color.md) records the approved v9 A task home styling and visual regression cases.

For workbench changes, follow the [workbench design skill](../../.agents/skills/apilot-workbench-ui-design/SKILL.md) and run `make check-workbench`. CI checks fixture references, launch examples, literal translations, icon labels, keybinding profiles and the framework's empty-state guidance. Use [the manual UI lint skill](../../.agents/skills/apilot-workbench-ui-lint/SKILL.md) for a scored desktop review.

For user-facing instructions, follow the [software user manual guide](guides/software-user-manual-guide.md) or its [Chinese edition](guides/software-user-manual-guide.zh-CN.md), imported from the same guides commit.

## Shared Makefile toolkit

`hack/makefile-go/` is an unchanged copy of [alswl/makefile-go](https://github.com/alswl/makefile-go) at `79641c287e33c87873c839145763f74d262dd5e1` (no standalone license file in that source). `hack/build.mk` delegates build/download/clean to its build module; the root Makefile uses its help module. Project variables and desktop packaging remain in the project adapter. The upstream mutating lint, test layout, install, version bump, generation and container targets are not exposed as project commands. Compare the full copied directory when updating; keep project adaptations outside it.
