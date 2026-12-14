# #300 Core/API BYOK 验收

范围修正从 #300 初版 `eecd52eaa5fab6cdc5fc3ac3a2571fb500219116` 续提交。连接检查修复从自选 Provider 候选 `f2d6872340303832a646355ffaedf699a5414ff8` 续提交。正式候选以本文件所在的 Git 提交为准。DeepSeek 和 deepseek-flash 是 Captain 的真实验收样本。

## 运行依赖与外发约束

- macOS 原生 Keychain 按 Apilot profile 使用独立 BYOK namespace。配置数据库保存规范化 Provider、endpoint、model、兼容参数设置和独立 credential ref。配置 API 只返回公开配置和状态。
- 生产依赖本机 `/opt/homebrew/bin/pi` 0.84.1 及 `/opt/homebrew/bin/node` v26.15.0，尚未打包。宿主在空的私有临时工作目录和指定环境中校验这两个版本。运行时版本不符会报告 `runtime_unavailable`。
- Pi 使用隔离的 HOME、TMPDIR、XDG 及 agent/session 目录和固定 PATH。运行环境按白名单创建。固定参数为 `--offline --no-approve --no-tools --no-extensions --no-skills --no-prompt-templates --no-themes --no-context-files --no-session --thinking off --provider apilot-byok --model apilot-chat --system-prompt <fixed-system-instruction> --print`。合成或枚举化 user prompt 由 stdin 交付。
- Pi 只收到单次随机回环授权。宿主验证 Pi 消息与预期完全一致，并以选定的真实模型 ID 自行构造 HTTPS 请求。本地模型别名避免将用户配置解释为 Pi 模型选择模式。Pi 附带的私有临时工作目录不会外发。真实密钥仅在宿主从 Keychain 取出后放入已核准源的 Authorization 请求头。该路径禁用环境代理与重定向，校验 TLS，限制至一次上游请求、40 秒和 256 个输出 token。输出上限使用配置所选的 `max_tokens` 或 `max_completion_tokens`。通用配置默认前者，OpenAI 官方源的 OpenAI 配置默认后者。只有 DeepSeek 标识和官方 HTTPS 源匹配时，才发送 `reasoning_effort: none`。[DeepSeek Chat Completions](https://api-docs.deepseek.com/api/create-chat-completion/)
- 首配支持用户指定 OpenAI Chat Completions 兼容 Provider、HTTPS 基地址、凭据和非空模型 ID。宿主规范化主机、端口和尾斜杠，拒绝 userinfo、query、fragment、歧义路径与非公开出站地址。请求固定追加 `/chat/completions`，保留用户指定的基路径。OpenAI 官方源空路径默认补 `/v1`。任意其他兼容源如需 `/v1`，在基地址中填写。切换 Provider 或基地址要求重新输入凭据，原凭据引用不会转移。
- 这是受信本机运行时的进程环境隔离，进程仍使用当前用户权限。候选不包含 Pi 或 Node 分发件。部署机器需事先在记录路径提供相应版本，独立分发仍需规划运行时来源与安装位置。
- `connection_check` 使用固定合成文本。`task_state` 只接受已授权的一个 Obsidian 任务，外发当前与期望的 open/done 枚举。任务标题、正文、对象标识、路径、笔记、附件和 Connector 数据不外发。当前 Connector 缺少可用的外发许可绑定，故拒绝此来源。候选动作必须与期望状态完全一致，宿主只交给 #302 创建待审提案。恢复和来源写入沿用 #302 独立入口。

## Unix API

| 方法 | 路径 | 结果 |
|---|---|---|
| GET | `/v1/workbench/byok/config` | `unconfigured`、`configured`、`credential_invalid` 或 `configuration_invalid` 及当前最近运行 |
| PUT | `/v1/workbench/byok/config` | 提交 provider、endpoint、model 和写入专用 credential。可选 `token_limit_field` 覆盖兼容默认值。用同一路径更换失效凭据 |
| DELETE | `/v1/workbench/byok/config` | 从当前 profile 删除密钥与配置。活动运行需先取消 |
| POST | `/v1/workbench/byok/runs` | 需明确批准外发，返回一个活动 run ID |
| GET / DELETE | `/v1/workbench/byok/runs/{id}` | 查阅／取消当前 run |
| GET | `/v1/workbench/events` | SSE change 通知，收到通知后重新读取状态 |

`configured` 表示配置存在。真实连通用 `succeeded` 加 `connection_verified` 表示。宿主要求有界 SSE 含合法文本增量、`stop` 与完整的 `[DONE]`，Pi 正常退出并输出该非空回复。回复措辞可以变化。错误帧、空流和截断均报告 `failed/invalid_response`。任务提案仍严格匹配已批准的 `open` 或 `done`。失效凭据报告 `failed/credential_invalid`，原始错误和模型文本不进入 API。运行状态随宿主进程保留，配置与凭据可跨进程重启。 [DeepSeek Chat Completions](https://api-docs.deepseek.com/api/create-chat-completion/)

## 本地自测

```sh
export PATH=/opt/homebrew/opt/go/bin:$PATH GOTOOLCHAIN=local
APILOT_TEST_PI=1 go -C core test ./pkg/dal ./pkg/server ./pkg/integrations -run '^TestWorkbenchBYOK(AcceptsCompatibleProvider|TargetNormalization|ProviderMigration|CompletionStream|UnixAPI|PiHTTPFixture)$' -count=1 -v
APILOT_TEST_PI=1 go -C core test -race ./pkg/server ./pkg/integrations -run '^TestWorkbenchBYOK(CompletionStream|UnixAPI|PiHTTPFixture)$' -count=1
APILOT_TEST_PI=1 make GOTOOLCHAIN=local TEST_FLAGS=-count=1 test-core
make GOTOOLCHAIN=local check-openapi
make GOTOOLCHAIN=local TEST_FLAGS=-count=1 test-connectors
```

夹具运行真实 Pi 和本地 TLS HTTP 服务。先在初版复现自选 HTTPS 基地址和模型 ID 被拒。修正版验证两组 Provider 出站请求、参数隔离、切换地址时的凭据绑定、错误密钥和跨主机重定向阻断。兼顾旧版配置迁移、取消、超时、状态通知、外发范围、脱敏、清理及 #302 待审提案。该夹具使用合成密钥及临时凭据文件后端。连接检查回归用非固定的 17 字符合成文本复现旧版失败，再检验完整流通过，HTTP 200 空流、错误帧、缺少终止帧及 token 上限截断被拒绝。Captain 已在初版无窗口实际入口获得真实 SSE 推理但命中旧 marker 判定。修复候选的真实 Provider 复验仍由 Captain 执行。

## Captain 独立真实验收

使用固定候选构建出的 `apilot-app`。将 `apilot_candidate` 指向该二进制，创建仅用于验收的 profile，再启动现有无窗口入口。用该 profile 的 Workbench Unix socket 注入测试凭据，以覆盖 Keychain、隔离运行和出站边界。

```sh
apilot_test_profile=$(mktemp -d /tmp/apilot-byok-real.XXXXXX)
printf '%s\n' "$apilot_test_profile"
APILOT_DATA_DIR="$apilot_test_profile" "$apilot_candidate" --serve
```

在第二个终端将 `apilot_test_profile` 设为上一步打印的路径，并计算对应 socket。

```sh
apilot_http_socket=$(python3 - "$apilot_test_profile" <<'PY'
import hashlib, os, sys
profile = os.path.abspath(sys.argv[1])
print(os.path.join(os.path.expanduser("~/Library/Caches"), "apilot", hashlib.sha256(profile.encode()).hexdigest()[:10], "http.sock"))
PY
)
```

以下 Python 提示只通过关闭回显的终端读取，再经 stdin 注入本机 API。没有安全终端时退出。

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

将响应中的 ID 设为 `apilot_run_id`，轮询到 `succeeded/connection_verified`，保存脱敏响应、候选提交、Pi 版本和时间。验收结束清除配置，确认 `unconfigured` 后关闭宿主。

```sh
curl -fsS --unix-socket "$apilot_http_socket" "http://apilot/v1/workbench/byok/runs/$apilot_run_id"
curl -fsS --unix-socket "$apilot_http_socket" -X DELETE http://apilot/v1/workbench/byok/config
```
