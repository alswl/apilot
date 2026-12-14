# #301 短意图组合验收

Core/API 将用户主动发起的短意图接入 #300 Pi 推理和 #302 统一操作入口。组合版本以本文件所在的 Git 提交为准。本包起点为 #300 候选 `d94475517955a5a9f4a9e3ff31a4f80c53553737`，#302 审查阻塞修复先独立提交为 `f1a8bc9b986e9f0f744459f5fe58107d2a76070a`。

## 契约

在已配置的 BYOK profile 中，向 `POST /v1/workbench/byok/runs` 提交 `purpose: short_intent`、`allow_egress: true`、`delegation_id`、`object_id` 和 `intent`。首批支持一个用户选定的、授权可写的 Obsidian 任务。可使用日常中英文短语表达完成或重开。

- 完成，例如 `Could you mark this task as done?`、`请把这项任务标记为已完成。`。
- 重开，例如 `Please reopen this task.`、`请重新打开这个任务。`。
- 上一候选文档中的两条合成英文短语仍然可用。

宿主只接受能完整匹配受控动作句式的短表达，将它转换为固定的语义句，与当前 `open`／`done` 状态一并交给 Pi。Pi 返回 `complete`、`reopen` 或 `clarify`。外发请求不含原句、目标状态字段、任务标题、正文、路径或对象 ID。宿主校验模型回传动作与已识别的语义、当前授权及来源版本一致。没有唯一目标、关键事实不明、语义歧义、冲突、复合请求或附加内容时，返回 `needs_input`、问题和动作选项，来源写入为零。中文动作澄清可返回「完成选中的任务」「重开选中的任务」和「取消」。明确越权返回 403。

轮询 `GET /v1/workbench/byok/runs/{id}`。成功的推理返回 `proposal_id`，审计段显示 Provider、endpoint、model、读取的 `state` 和批准的外发字段。推理成功只代表统一入口已经收到提案。使用 `GET /v1/workbench/agent-delegations/{delegation_id}/proposals/{proposal_id}` 查阅持久化审计、动作、影响、摘要及逐项结果。

首次单对象可逆操作按 #302 低影响裁定执行。同一委托第二次写入先返回 `review`，宿主使用该提案的 `/decision` 确认。账本变化时用 `/revision` 取得新摘要再确认。逐项状态区分 `not_started`、`pending_verification`、`failed` 和 `succeeded`，其中 `succeeded` 表示来源已读回。现有 `/reconcile`、`/recovery` 和手工入口保持原语义。

## 独立合成验收

```sh
export PATH=/opt/homebrew/opt/go/bin:$PATH GOTOOLCHAIN=local GOPROXY=off
go -C core test ./pkg/services -run '^TestWorkbench(EverydayReopenIntent|ShortIntentGrammar)$' -count=1 -v
APILOT_TEST_PI=1 go -C core test ./pkg/server -run '^TestWorkbenchBYOKUnixAPI$/^ShortIntent$' -count=1 -v
go -C core test -race ./pkg/services -run '^TestWorkbenchAgentControl(Vault|ConnectorPartial)$' -count=1 -v
```

解析定向检查覆盖支持和拒绝句式。Unix API 定向检查使用真实 Pi、回环 TLS Provider 和隔离 Obsidian 笔记，验证中英文表达规范化后完成、重开及人工确认恢复，并独立读回原文件。缺目标、歧义、复合动作、附带私人正文和模型矛盾零写入。#302 定向检查覆盖过时审批、取消竞态、稳定请求 ID、重启恢复与部分成功读回。依赖 Go 1.27.4、Pi 0.84.1、Node 26.15.0，Pi 和 Node 使用 [BYOK 验收手册](../300-byok-core/quickstart.md)的固定路径。

## Captain 无窗口 DeepSeek 路径

1. 从组合候选构建并使用现有 `apilot-app --serve`，给 `APILOT_DATA_DIR` 一个新的私有 profile。沿用 [BYOK 验收手册](../300-byok-core/quickstart.md)的 Unix socket 定位和无回显凭据注入。真实 Provider 只在这一步由 Captain 授权配置。
2. 另开终端执行 `python3 docs/specs/301-short-intent/obsidian_fixture.py`，只在新建临时目录生成一条合成 Markdown 任务和回环 TLS 桥接。需要系统 Python 3 和 `/usr/bin/openssl`。保持该进程运行。输出的 `connection_file` 只含合成桥接配置，`note` 是独立读回路径。
3. 将 `apilot_http_socket`、`connection_file`、`note` 设为上述路径。注册并选中合成任务。

```sh
api="http://apilot/v1/workbench"
conn_id=$(curl -fsS --unix-socket "$apilot_http_socket" -X PUT \
  -H 'Content-Type: application/json' --data-binary "@$connection_file" "$api/connections" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
# 等该连接同步完成并核对只有一条合成任务。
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

4. 明确发送第一条合成意图。

```sh
run_id=$(printf '{"purpose":"short_intent","allow_egress":true,"delegation_id":"%s","object_id":"%s","intent":"Could you mark this task as done?"}' "$delegation_id" "$object_id" \
  | curl -fsS --unix-socket "$apilot_http_socket" -H 'Content-Type: application/json' --data-binary @- "$api/byok/runs" \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
curl -fsS --unix-socket "$apilot_http_socket" "$api/byok/runs/$run_id"
# 推理成功后，将响应中的 proposal_id 设为 proposal_id。
curl -fsS --unix-socket "$apilot_http_socket" "$api/agent-delegations/$delegation_id/proposals/$proposal_id"
cat "$note"
```

5. 如获准验证第二条，复用委托与对象，发送 `Please reopen this task.` 或 `请重新打开这个任务。`。检查待审提案和完成态笔记后，从宿主明确提交 `POST .../proposals/{id}/decision`，请求为 `{"digest":"<当前摘要>","approve":true}`。轮询回执并检查笔记重开。如需在合成 vault 内验证恢复，用该逐项回执的 `request_id` 和新的 `recovery_id` 调用 `/recovery`，再确认返回的恢复提案。遇到 `review_stale` 时先用 `/revision` 提交旧摘要及保留的 `actions`，再用新摘要确认。
6. 保存脱敏审计和回执、候选提交及时间。清除隔离 profile 的 BYOK 配置后关闭宿主和夹具。夹具正常结束时移除临时 vault。
