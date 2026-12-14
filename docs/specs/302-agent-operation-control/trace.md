# 评审追踪与一致性自检

操作 ID `apilot-m3-control-design-01`，基线 `52d1ecc6b938392498d1aa1e9dbda6c5f75d1dff`。工单内容取 Captain 提供的 alswl/issues 验收范围。

| 条目 | 设计落点 | 任务 |
|---|---|---|
| FR-001 | 8 族盘点及 4 类写入来源 | T003 |
| FR-002 / SC-002 | 统一入口、风险判定、预览确认缩小取消 | T004–T007 |
| FR-003 | 累计账本、可信确认、幂等、重验 | T004–T008 |
| FR-004 / SC-001 / SC-003 | 独立读回、逐项审计、恢复与漂移 | T007–T010 |
| FR-005 / SC-004 | G2、最少外发、凭据、状态与脱敏 | T002、T011、T013、T015–T016 |
| FR-006 / SC-004 | G3、短意图控制以及 Core/API 和 UI 顺序 | T012–T016 |
| FR-007 | 本地兼容入口、来源能力、协议与回归 | T001、T003、T006–T007、T017 |

| ID | 等级 | 评审待决 | 收口条件 |
|---|---|---|---|
| U1 | 高 | 可信用户通道、确认有效期、数量阈值及允许动作 | G1 明确身份验证、保守默认、冻结范围与并发仲裁 |
| U2 | 高 | Pi 运行边界、模型、凭据与资料外发 | G2 批准 POC 和受控真实测试输入，固化版本与隔离证据 |
| U3 | 中 | 真实来源、远端测试授权、独立验收人 | 选定隔离来源及逆动作，经 G3 记录可复核证据 |
| U4 | 中 | 动态 Connector 实例能力分母 | 按测试 scope 读取能力与映射；禁用、越权和未知能力有阻塞证据 |

静态分析覆盖 7/7 功能需求、4/4 成功标准、17/17 任务。未发现重复需求、未映射任务或设计间硬冲突。四项待决是后续阶段的入口条件。仓库 constitution 为模板，已按实际工程标准检查分层、兼容和验证顺序。

## Spec Kit 执行差异

按同仓 spec、plan、tasks、checklist 模板主结构在指定目录直接填充。跳过开分支的 before_specify hook、所有提交 hooks、越界的 feature.json 写入与 agent context 更新。未调用依赖 feature.json／分支定位且写入模板的 setup-plan，以显式目录替代。两次只读 check-prerequisites 使用命令级 FEATURE_DIRECTORY 和 FEATURE 覆盖，分别检查任务生成与分析前置。研究、模型、接口与验收内容合入 plan。analyze 的静态分析只读，本文记录评审追踪与结果。初次写入后发现 specs 是指向外部目录的符号链接。将本包新建的目录移回当前树内的 docs/specs，修复证据链接。产品代码、配置、Git、工单及 Logbook 无写入，运行验证未执行。

## #302 Core/API 首批 · apilot-m3-control-core-01

Captain 裁定允许启动 #302，基线仍以本附件所列 Git 提交及已评审六稿为起点。动作白名单为 Obsidian 与注册 GitHub Issues Connector 的 open／done。宿主只接受其已授权对象，Connector 动作须有当前 scope 成员资格、可写设置、可用动作和来源版本。宿主按本地 profile 持久化确认、取消、修订和派发意图。原 task-operations 保持手工入口，Agent 能力不持有 Unix socket 或服务实例。未来 Pi 运行边界须单独证明无法访问本地宿主 socket。

宿主 API 使用现有 Workbench Unix socket，OpenAPI 与生成客户端记录路由及模型。

| 方法 | 相对 /v1/workbench 路径 | 行为 |
|---|---|---|
| POST | /agent-delegations | 用 object_ids 创建宿主授权范围 |
| PUT | /agent-delegations/{delegation_id}/proposals/{proposal_id} | 提交类型化 actions，proposal_id 重放时复用结果 |
| GET | 同一提案路径 | 返回修订、摘要、影响、累计数、前后状态、可恢复性及逐项结果 |
| POST | 同一提案路径 /decision | digest 和 approve 确认或取消 |
| POST | 同一提案路径 /revision | digest 和 actions 刷新来源版本或缩小范围 |
| POST | 同一提案路径 /reconcile | 使用原操作 ID 对待核项只读回查 |
| POST | 同一提案路径 /recovery | request_id 和 recovery_id 起草新恢复提案 |

CLI 保持原有 `apilot workbench task operation submit/show/reconcile` 及手工任务路径。Agent 一侧使用宿主颁发的 Go 能力 `WorkbenchAgentAccess`，仅提供 `ReadTask` 和 `Propose`。首批未新增 CLI 子命令。来源授权或版本改变时，阻止受影响的未提交写入。对于跨多项批次，受影响的后续项需要新的提案和确认。

独立复跑使用 Homebrew Go 1.27.4，临时目录仅容纳合成测试资料和数据目录。

```sh
export PATH=/opt/homebrew/opt/go/bin:$PATH GOTOOLCHAIN=local
go -C core test ./pkg/services ./pkg/server ./cmd/apilot -run '^Test(WorkbenchAgentControl(Vault|ConnectorPartial|HTTP)|WorkbenchHTTPObsidianOperationReplay|WorkbenchCLIOperationRoutes)$' -count=1 -v
make GOTOOLCHAIN=local test-core
make GOTOOLCHAIN=local check-openapi
make GOTOOLCHAIN=local test-connectors
```

真实验收只涉及隔离 Obsidian 格式笔记与回环测试桥。确认前提案可查但不会进入原操作队列。结果使用 `succeeded`、`failed`、`pending_verification`，未开始项显示 `not_started`。恢复比对已读回版本与当前版本，展示版本漂移及拟改状态。Connector 夹具验证一个拒绝、一个成功回读和一个写入成功但响应丢失的结果，按原操作 ID 读回后结算。实际远端、前台、Pi 和短意图超出本批。

## 累计范围确认修复

GET 提案的 `review_stale` 表示冻结范围已和当前委托账本不一致。旧摘要仍可提交到提案的 `POST /revision`，由响应返回新的累计范围和摘要。确认使用新摘要。宿主在锁内重新核验账本，旧范围的确认返回 HTTP 409 / `STALE_REVISION`。同一授权从派发权转为已提交时保持同一范围，已有回执和取消可继续查询。
