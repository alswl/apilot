# #300 Core/API BYOK 验收

首批从 #302 本地候选 `9919a16405e7976b1c106370da8a3f6e4487987b` 接续。正式候选以本文件所在的 Git 提交为准。

## 运行依赖与外发约束

- macOS 原生 Keychain 按 Apilot profile 使用独立 BYOK namespace。配置数据库只保存规范化 endpoint、model 和 credential ref。配置 API 只返回公开配置和状态。
- 生产依赖本机 `/opt/homebrew/bin/pi` 0.84.1 及 `/opt/homebrew/bin/node` v26.15.0，尚未打包。宿主在空的私有临时工作目录和指定环境中校验这两个版本。运行时版本不符会报告 `runtime_unavailable`。
- Pi 使用隔离的 HOME、TMPDIR、XDG 及 agent/session 目录和固定 PATH。运行环境按白名单创建。固定参数为 `--offline --no-approve --no-tools --no-extensions --no-skills --no-prompt-templates --no-themes --no-context-files --no-session --thinking off --provider apilot-byok --model deepseek-flash --system-prompt <fixed-system-instruction> --print`。合成或枚举化 user prompt 由 stdin 交付。
- Pi 只收到单次随机回环授权。宿主验证 Pi 消息与预期完全一致，并自行构造 HTTPS 请求。Pi 附带的私有临时工作目录不会外发。真实密钥仅在宿主从 Keychain 取出后放入已核准源的 Authorization 请求头。该路径禁用环境代理与重定向，校验 TLS，限制至一次上游请求、40 秒和 256 个输出 token。采用公开的 Chat Completions 标准字段，`reasoning_effort: none` 关闭 DeepSeek 默认思考模式。[DeepSeek Chat Completions](https://api-docs.deepseek.com/api/create-chat-completion/)
- 首期 endpoint 接受 `https://api.deepseek.com` 及其 `/v1` 兼容写法，统一请求 `POST https://api.deepseek.com/chat/completions`。模型限 `deepseek-flash`。这是受信本机运行时的进程环境隔离，进程仍使用当前用户权限。
- `connection_check` 使用固定合成文本。`task_state` 只接受已授权的一个 Obsidian 任务，外发当前与期望的 open/done 枚举。任务标题、正文、对象标识、路径、笔记、附件和 Connector 数据不外发。当前 Connector 缺少可用的外发许可绑定，故拒绝此来源。候选动作必须与期望状态完全一致，宿主只交给 #302 创建待审提案。恢复和来源写入沿用 #302 独立入口。

## Unix API

| 方法 | 路径 | 结果 |
|---|---|---|
| GET | `/v1/workbench/byok/config` | `unconfigured`、`configured`、`credential_invalid` 或 `configuration_invalid` 及当前最近运行 |
| PUT | `/v1/workbench/byok/config` | 提交 endpoint、model 和写入专用 credential。用同一路径更换失效凭据 |
| DELETE | `/v1/workbench/byok/config` | 从当前 profile 删除密钥与配置。活动运行需先取消 |
| POST | `/v1/workbench/byok/runs` | 需明确批准外发，返回一个活动 run ID |
| GET / DELETE | `/v1/workbench/byok/runs/{id}` | 查阅／取消当前 run |
| GET | `/v1/workbench/events` | SSE change 通知，收到通知后重新读取状态 |

`configured` 表示配置存在。真实连通用 `succeeded` 加 `connection_verified` 表示，只在 Pi 严格返回 `M3_PI_CONNECTION_OK` 后出现。失效凭据报告 `failed/credential_invalid`，原始错误和模型文本不进入 API。运行状态随宿主进程保留，配置与凭据可跨进程重启。

## 本地自测

```sh
export PATH=/opt/homebrew/opt/go/bin:$PATH GOTOOLCHAIN=local
APILOT_TEST_PI=1 go -C core test ./pkg/server ./pkg/integrations -run '^TestWorkbenchBYOK(UnixAPI|PiHTTPFixture)$' -count=1 -v
APILOT_TEST_PI=1 go -C core test -race ./pkg/server ./pkg/integrations -run '^TestWorkbenchBYOK(UnixAPI|PiHTTPFixture)$' -count=1
APILOT_TEST_PI=1 make GOTOOLCHAIN=local TEST_FLAGS=-count=1 test-core
make GOTOOLCHAIN=local check-openapi
make GOTOOLCHAIN=local TEST_FLAGS=-count=1 test-connectors
```

夹具运行真实 Pi 和本地 TLS HTTP 服务。涵盖配置、凭据拒绝与替换、重定向阻断、无效模型输出、取消、超时、状态通知、授权范围、脱敏、清理及 #302 待审提案。该夹具使用合成密钥及临时凭据文件后端。真实 Provider 的证据目前为 Captain 的独立 Pi POC，固定候选的应用入口仍须复验。

## Captain 独立真实验收

使用固定候选的现有 `apilot-app --serve` 入口，把 `APILOT_DATA_DIR` 指向专用空 profile。该入口只启动宿主，不显示窗口。通过该 profile 的 Workbench Unix socket 进行验收。macOS socket 位于 `~/Library/Caches/apilot/<profile 绝对路径 SHA-256 前十位>/http.sock`。用宿主而非独立 Pi 输送真实密钥，以覆盖 Keychain、隔离运行和出站边界。

在专用终端中将 `apilot_http_socket` 指向该 socket。以下 Python 提示只通过关闭回显的终端读取，再经 stdin 注入本机 API。没有安全终端时退出。

```sh
python3 - "$apilot_http_socket" <<'PY'
import getpass, json, subprocess, sys, warnings
warnings.simplefilter("error", getpass.GetPassWarning)
key = getpass.getpass("Isolated DeepSeek test key: ")
payload = json.dumps({"endpoint": "https://api.deepseek.com", "model": "deepseek-flash", "credential": key})
subprocess.run(["curl", "--silent", "--show-error", "--fail-with-body", "--unix-socket", sys.argv[1],
                "--request", "PUT", "--header", "Content-Type: application/json", "--data-binary", "@-",
                "http://apilot/v1/workbench/byok/config"], input=payload, text=True, check=True)
PY
curl --silent --show-error --fail-with-body --unix-socket "$apilot_http_socket" \
  --header 'Content-Type: application/json' --data-binary '{"purpose":"connection_check","allow_egress":true}' \
  http://apilot/v1/workbench/byok/runs
```

用响应的 run ID 轮询 GET，保存脱敏的状态、候选提交、Pi 版本和时间即可。验收结束在同一隔离 profile 执行 `DELETE /v1/workbench/byok/config`，确认 `unconfigured` 后关闭宿主。
