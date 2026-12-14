# Tasks — Agent 操作控制

## Format

`Tnnn [P] [USn]` 标注任务号、可并行项和故事。首批 #302 Core/API 已获准。#300、#301 和前台 UI 延续各自入口条件。路径指实现或验收入口。

## Phase 1 — Setup

- [ ] T001 与负责人确认 G1 来源、恢复和审查政策，记录于 docs/specs/302-agent-operation-control/plan.md。
- [ ] T002 [P] 核对 Pi 版本、接口与隔离候选，记录 G2 POC 结论于 docs/specs/302-agent-operation-control/plan.md。

## Phase 2 — Foundational

- [ ] T003 复核能力盘点与运行时许可映射，在 core/pkg/common/workbench_connector.go 对齐字段和动作能力。
- [ ] T004 在 core/pkg/dal/migrations/ 与候选 core/pkg/dal/workbench_agent_control.go 持久化委托、提案、动作、决策与派发权，落实唯一约束和重启状态。

## Phase 3 — US1 审查与执行

- [ ] T005 [US1] 在候选 core/pkg/services/workbench_agent_control.go 实现判定、累计账本、修订、可信确认、缩小、取消和执行前重验，接入 core/pkg/services/workbench_task_operation.go。
- [ ] T006 [US1] 在 core/pkg/server/workbench_http.go 接入宿主审查接口和可信用户通道，保留现有手工操作入口。
- [ ] T007 [US1] 在 core/pkg/server/workbench_http_test.go 验证取消零写、旧确认、越权、授权变化、重复与并发确认取消，并跑单项受控写入及独立读回。

## Phase 4 — US2 结果与恢复

- [ ] T008 [US2] 在 core/pkg/services/workbench_operation_reconcile.go 按项投影和恢复原 request ID；在 core/pkg/services/workbench_operation_execute.go 核对持久化派发权。
- [ ] T009 [US2] 在候选 core/pkg/services/workbench_agent_control.go 增加恢复提案，校验来源漂移并展示脱敏差异。
- [ ] T010 [US2] 在 core/pkg/services/workbench_operation_reconcile_test.go 注入远端部分成功、崩溃和证据缺失；验证重复突变为零及受控来源完成／重开回读。

## Phase 5 — US3 BYOK 与短意图

- [ ] T011 [US3] G2 POC 与授权通过后，在候选 core/pkg/config/agent_provider.go 和 core/pkg/integrations/agent_inference.go 接入单模型及密钥引用，落实资料过滤、护栏、状态事件和脱敏。
- [ ] T012 [US3] 在候选 core/pkg/services/workbench_agent_intent.go 接入用户触发、受限读取、推理、歧义停步及统一提案入口。
- [ ] T013 [US3] 在 core/pkg/server/workbench_http_test.go 完成 Core/API 自测，同批记录单模型真实推理、短意图写回、限制和脱敏的证据摘要于 docs/specs/302-agent-operation-control/trace.md。
- [ ] T014 [US3] 由独立验收方复跑 T013 并固定候选，登记于 docs/specs/302-agent-operation-control/trace.md，作为 UI 基线。
- [ ] T015 [US3] 基线准入后在 core/pkg/presentation/ 与 desktop/internal/ui/workbench/task_operations.go 接入状态栏与审查、取消、差异和结果呈现。
- [ ] T016 [US3] 独立验收 desktop/internal/ui/workbench/task_operations.go 对应动线与状态提示，记录候选及差异于 docs/specs/302-agent-operation-control/trace.md。

## Phase 6 — Cross-Cutting

- [ ] T017 跑 core/cmd/apilot/workbench_integration_test.go 和现有 Connector 回归，记录兼容、测试范围和待核项于 docs/specs/302-agent-operation-control/trace.md。

## Dependencies & Execution Order

T001 → T003 → T004 → T005 → T006 → T007，首批可运行单来源审查。T007 → T008 → T009 → T010，独立验证结果与恢复。T002 可与 #302 批次并行；T011 依赖 G2，另待实现授权，接入文件独立于 #302。T012 依赖 T011 和 T006。T013 等 T010 与 T012，依次走 T014 → T015 → T016。T017 在 Core 和 UI 最终候选分别跑适用回归。

## Implementation Strategy

先交单来源合成控制，再受控真实写回，其后补部分成功与恢复，最后整合短意图。独立合成用例设计与 Pi 调研可并行，当前隔离树继续单写者。

## #302 首批交付

T004–T010 的宿主状态动作子集使用现有执行器、SQLite 持久化账本和 Unix API。隔离 Obsidian vault 验证完成、取消、回读及经确认恢复。注册 Connector 仅对 GitHub Issues 的已知状态动作开放审查，本批通过故障夹具验证。T011–T016 未启动。
