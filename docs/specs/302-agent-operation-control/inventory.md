# 基线盘点

基线为 `52d1ecc6b938392498d1aa1e9dbda6c5f75d1dff`。分母以已检出 Workbench HTTP 业务动作为准，按能力族计 8 族。单对象动作跨 4 类运行时来源分别考察，表内数量是对象基数。读路由、回执和同步取消属于支撑控制。Connector 的动态字段和动作按授权 scope 元数据确定，实例数与字段数 unknown。桌面专属系统动作与通用 CLI 管理命令超出该分母。

| 族 | 来源、对象和数量 | 权限与影响 | 恢复与 Agent 覆盖 |
|---|---|---|---|
| A 状态 | Local、Obsidian、内建 GitHub、注册 Connector 的任务，单项 | 对应可写来源和版本。注册 Connector 需可写动作、成员资格及启用映射 | 完成／重开为候选逆向动作。Agent 首批在 Obsidian 走真实格式文件及回读，GitHub Issues 注册 Connector 的状态动作需确认并仅以合成夹具验证。其余来源拒绝 Agent 写入 |
| B 创建 | 同 A，单项，依来源能力与目标位置 | 创建可见对象，权限及必填项依当前 scope | 创建删除逆操作未证实。Agent 暂缓，GitHub 创建缺 Issue ID 时自动回读受限 |
| C 字段和来源动作 | 注册 Connector 可写字段及动作，单对象、多字段 | 字段目录、映射、scope、版本、身份、能力均须匹配 | 按动作验证可逆性。Agent 暂缓，已核实旧来源拒绝通用 typed 操作 |
| D 本地覆盖 | 本地 labels、annotation put/delete，单任务或单注释 | 影响本地元数据 | 已有设置与删除入口。历史恢复语义未证实，Agent 暂缓 |
| E 导入 | Local connection 全集 | 批量替换，高影响 | 无已核实恢复，Agent 排除 |
| F 连接与映射 | 内建连接保存、删除、暂停、映射，以及 Connector account/scope 保存与移除，单连接可影响多个 scope | 改变可见范围、授权引用或写入许可 | 重新配置是候选人工路径，依赖关系恢复未证实，Agent 排除 |
| G 同步与授权生命周期 | 连接刷新、取消同步、GitHub 和 Connector 授权开始／取消，单请求可波及多项 | 用户授权与运行状态 | 已有取消入口，取消与来源写入回滚语义各自独立，Agent 排除 |
| H 插件管理 | 插件导入和启停，单插件影响所辖 scope | 影响运行能力和信任边界 | 启停可切换，升级回滚未证实，Agent 排除 |

证据入口为 [HTTP 路由](../../../core/pkg/server/workbench_http.go)、[Connector connections](../../../core/pkg/server/workbench_connector_connections.go)、[Connector tasks](../../../core/pkg/server/workbench_connector_tasks.go) 与 [CLI 命令](../../../core/cmd/apilot/)。来源分流及幂等见 [task operation](../../../core/pkg/services/workbench_task_operation.go)。Obsidian 单笔记执行、GitHub 写入和读回、注册 Connector 证据提交分别见 [Obsidian executor](../../../core/pkg/services/workbench_operation_execute.go)、[GitHub executor](../../../core/pkg/services/workbench_github_operation.go)、[Connector executor](../../../core/pkg/services/workbench_connector_operations.go)、[DAL](../../../core/pkg/dal/workbench_connector_operations.go)。现有 [Connector 协议](../../../connectors/protocol/README.md) 已有 mutate/reconcile，插件能否支持具体动作由运行时能力决定。
