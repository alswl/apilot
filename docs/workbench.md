# macOS 工作台使用指南

从仓库启动工作台，或给已安装的 Apilot 传入同样的参数。

```sh
go -C desktop run ./cmd/apilot-app --workbench
open -n -a Apilot --args --workbench
```

第一次打开时任务列表为空。可从任务页的「添加连接」进入连接页，在「添加连接」中选择 Obsidian Tasks，填写 vault 的绝对路径，可选填相对目录作为同步范围。从任务页进入连接页后，可以用返回按钮或 Esc 返回任务页。Apilot 在保存后首次同步，运行期间监听来源变化并定期刷新，也可点击连接的同步按钮。同一数据目录由一个本地服务持有。工作台可连接已运行的服务。任务和连接配置保存在 Apilot 的本地数据库中。来源不可读时仍可查看上次成功结果，连接页保留成功时间及最近的同步日志。改变范围后，旧范围数据会退出查询。Obsidian 连接默认只读。隐藏目录、链接和代码示例中的任务不导入。

任务列表会区分读取中、首次同步尚未完成、来源已确认无任务和筛选无结果。部分连接同步失败时，已确认的任务仍可查看，列表提示可能不完整；打开连接页可检查状态和重试。

在连接页添加 GitHub，从已授权仓库里选一个，点击「连接 GitHub」。首次使用时，按提示复制验证码并在 GitHub 确认。若要接入列表里没有的仓库，选择「授权其他仓库…」，在 GitHub 的安装页面选择 Only select repositories 和目标仓库。安装回跳后，Apilot 会刷新仓库列表。每个连接对应一个仓库。需要新建、完成或重开 Issue 时，在 GitHub App 中授予 Issues 读写权限，并在连接配置中开启回写。凭据保存在当前 macOS 用户的 Keychain。解除连接会清除本地快照，仍被其他连接使用的凭据会保留。

首次同步读取仓库的开放和关闭 Issue，之后按仓库独立游标增量同步，并定期全量对账。同步日志显示全量或增量及请求、页数。仓库名称和 Issue 编号可在详情中查看，并可在 GitHub 中打开。任务搜索支持 `repo:=owner/repository id:=#7`，工作台标签和批注保存在本地。暂时网络失败或限流时保留上次确认的内容；无法确认仓库授权时，相关任务会隐藏，重新授权并完成同步后恢复。

独立样例模式包含 GitHub 模拟数据，无需 GitHub 账号。

## 查找和删除助理会话

在工作台 AI 侧栏打开最近会话，或在「所有会话」中搜索标题和消息。任务详情的「助理」保留该任务自己的会话。工具栏「问助理」打开独立的临时对话。工作台和任务详情中已完成的问答保存在当前 profile，重启后仍可找回。未发送的草稿在本次运行期间切换会话时保留。升级前的临时对话不会导入。

首次发送时，当前模型可使用首条消息的一段文字为会话命名一次。命名失败时保留「新会话」，仍可按消息搜索。删除需要确认，确认后会话会从工作台移除。已复制的备份、模型服务方已有的数据和本机存储介质上的残留受各自的保留规则约束。

## 导入和管理连接器

在连接页点「导入连接器」，选择发布者提供的 `.apilotconnector` 文件。安装后，从「添加连接」选择该连接器，再点「登录」。如果连接器支持项目和空间，默认显示项目。选定范围类型后可搜索并加载更多结果。更改搜索词会保留本类型已选范围。同一账号新增范围时，可选择「使用已保存的端点配置」，沿用此前保存的配置及版本。保存失败时，可修改草稿再试。已保存的范围会继续同步。连接器要求先选端点或其他配置时，按表单顺序填写，依赖值齐全后可查询后续选项。选择目标并点「保存所选范围」后开始同步。重开连接时会继续使用保存的范围。

在「设置 → 扩展」启用或停用连接器。停用后，已同步的任务仍可查看。要升级，在连接页再次导入同一发布者提供的较新版本。已有账号、范围和配置会继续使用。安装被拒绝时，可根据连接页显示的原因检查签名、发布者和平台。

签名安装包提供图标时，「设置 → 扩展」和工作台「连接」页会显示同一图标。同一连接器的多个账号共用该图标。旧版或未提供图标的第三方连接器显示通用文档图标。

## 回写 GitHub Issue

在连接配置中启用回写后，可在新建任务时选择目标仓库并填写标题和描述，也可用任务复选框完成或重开 Issue。工作台在 GitHub 回读确认前保留最近确认的状态。写入被 GitHub 明确拒绝时，连接保留读取能力并停用写入；检查令牌权限后重新保存授权。创建结果未知时，使用原回执的「核对操作」，不要重复创建。

GitHub 不提供本功能所需的条件状态更新：Apilot 会在写入前读取并比较 Issue，但其他人仍可能在最后一次检查与提交之间修改 Issue。这种竞争不能完全避免；回读只能确认最终观察到的状态。

## 启用 Obsidian 回写

在 Obsidian 打开目标 vault，在 Apilot 连接配置中勾选「允许回写」并保存。按提示启用 Obsidian 的命令行接口。更换 vault 或同步范围后，需要重新授权。插件停用或连接暂停时，仍可查询已同步的任务。

在工作台新建任务时选择连接、笔记和已有章节。点击任务复选框可完成或重开。完成时写入本地日期，重开时移除完成日期。提交后工作台显示「等待来源确认」，此时保留原复选框状态和新建草稿；新建任务可选择「后台处理」并继续浏览。来源确认后才更新任务状态。若结果待核对，可在任务详情或连接的同步日志中选择「核对操作」；新建任务的回执也可在同步日志中核对。连接日志还提供取消本轮、暂停、恢复和解除连接操作。

「设置 → 扩展」管理任务来源插件。Local 默认启用，可直接在工作台新建本地任务。停用后保留既有任务，重新启用即可继续操作。

## 用 CLI 配置、导入和查询

可以先在独立终端启动本地服务。CLI 和工作台使用同一个通过当前用户 Unix Socket 提供的 HTTP API。工作台单独启动时也可为自己启动本地服务。

```sh
go -C desktop run ./cmd/apilot-app --serve
```

在另一个终端配置来源，或直接导入一组本地任务。

```sh
printf '%s\n' '{"kind":"obsidian_tasks","name":"Notes","vault":"/path/to/vault","scope":"Work"}' |
  apilot workbench connection save - --json

printf '%s\n' '{"name":"Inbox","tasks":[{"key":"review","title":"Review release notes","state":"open"}]}' |
  apilot workbench task import - --json
```

两个命令也可读取 JSON 文件。更新已有连接时，配置中带上现有 `id` 和 `version`。真实 GitHub 连接使用 `kind: github_repository`、`repository: owner/repository` 和只写的 `github_token`；`write_enabled` 控制回写。令牌可通过标准输入提交，不会出现在连接回读中；编辑时省略该字段会保留原令牌。GitHub 模拟配置的 `kind` 为 `github_issues`。Local 是 Apilot 内置的任务连接器，默认连接无需配置。导入时省略 `name` 写入默认 Local；指定名称会创建或更新一个命名的 Local 连接。每次导入替换该连接内的任务。沿用同一个 `key` 可保留任务 ID。提供空的 `tasks` 数组会清空该组。任务状态可用 `open`、`in_progress`、`done`、`cancelled` 或 `unknown`。

连接器类型、连接与任务 ID 可从列表中获取。

```sh
apilot workbench connector list --json
apilot workbench connection list --json
apilot workbench connection show CONNECTION_ID --json
apilot workbench sync run CONNECTION_ID --json
apilot workbench task list --connection CONNECTION_ID --state open --json
apilot workbench task show TASK_ID --json
apilot workbench sync show CONNECTION_ID --json
apilot workbench sync cancel CONNECTION_ID ATTEMPT_ID --json
apilot workbench connection pause CONNECTION_ID VERSION --json
apilot workbench connection resume CONNECTION_ID VERSION --json
```

检查监听状态用 `apilot workbench health --json`，检查工作台数据库是否可读用 `apilot workbench ready --json`。失败时 CLI 返回非零退出码。

GitHub 授权可用 `workbench github authorization start` 发起，`show ID` 查看，`cancel ID` 取消。用 `workbench github repositories --authorization ID` 列出已验证会话可访问的仓库，也可省略参数复用已存授权。不要把待输入的凭据放在命令行参数中。

### 在独立 profile 使用本地 GitHub 凭据文件

旧版 Core 的 `workbench github authorization` 和 `kind: github_repository` 连接默认使用 Keychain。需要使用文件后端时，停止该 profile 的服务，在 `APILOT_DATA_DIR` 下创建 `github-credentials.json`，内容仅为：

```json
{"backend":"file"}
```

设文件权限为 `0600`，再用同一 `APILOT_DATA_DIR` 启动 App 或运行其 `--serve` 入口。重新完成授权，在保存只读仓库连接时明确传 `write_enabled: false`。保存首个连接后，同一 profile 重启仍可复用已存授权。

凭据位于该 profile 的 `github-credentials/` 目录，目录权限为 `0700`，每个凭据文件权限为 `0600`。凭据以未加密形式保存在本机，文件权限保护其免于其他普通用户读取。同一系统用户的进程、管理员或 profile 备份仍可读取。勿共享凭据目录或将它加入 Git。删除连接会清理没有其他连接引用的凭据文件。

切换后端时，已有连接需要重新授权并保存。回退时先停止服务，再将设置改为 `{"backend":"keychain"}` 或移除配置文件，启动后重新授权并保存。两种后端各自保存凭据，切换不会复制或清除原后端内容。内置 GitHub Issues 连接器的 `workbench connector login github-issues` 走独立凭据流程。

标签列表用 `workbench label list`，用 `workbench label set FILE|-` 提交 `{"id":"TASK_ID","names":["review"]}` 替换一项任务的标签。任务列表可按 `--label-id` 筛选。用 `workbench task annotation list TASK_ID` 读取批注，`put FILE|-` 提交 `{"id":"TASK_ID","annotation_id":"NOTE_ID","body":"Text"}`，`delete TASK_ID NOTE_ID` 删除批注。

`apilot workbench watch` 输出一行一个 JSON 通知，`--once` 只读初始通知。通知包含服务实例、该实例的序号和类型。收到通知后用普通查询重新读取当前可见状态。序号可跳跃，通知可合并，CLI 会在临时断线后自动重连，收到新的初始通知后应全量读取。`--once` 只尝试一次，协议或输出错误返回非零退出码。Ctrl-C 结束订阅。运行中日志文件追加由 `apilot logs --follow` 独立读取，不产生工作台事件。工作台自动重连，读取恢复前将旧状态标为可能过时。

任务操作可用 `apilot workbench task operation submit FILE|- --json` 提交 JSON，返回的 `request_id` 可用于 `apilot workbench task operation show REQUEST_ID --json` 查询。回执为待核对时，使用 `apilot workbench task operation reconcile REQUEST_ID --json` 核对原请求；重复提交须使用相同请求 ID 和输入。

`apilot workbench connection remove CONNECTION_ID` 可删除用户创建的连接及本地快照。默认 Local 连接可用空的 `tasks` 数组清空。GitHub 样例来源只读。Obsidian 连接可按需启用回写。要体验样例任务的修改、简报、助理回复和定时运行，请启动独立样例模式。

在 Obsidian 连接配置中，点 Vault 路径旁的「选择文件夹…」，选择 vault 根目录。将同步范围设为 `.` 可扫描整个 vault。保存后在同步日志查看读取结果。

连接保存后开始同步，来源发生变化时自动更新，也可手动同步。读取失败或超时时保留上次确认的任务，连接日志显示本轮结果。

如需调整高级参数，可在 Apilot 数据目录创建 `obsidian-sync.json`，重启服务后生效。`scan_interval_seconds` 范围为 1–86400，`scan_timeout_seconds` 范围为 1–3600，`max_retries` 范围为 0–100。未填写的字段使用默认策略；文件无效时使用默认值并记录诊断。

Obsidian 任务详情显示文件名、vault 内路径、章节和行号，并可用「在 Obsidian 中打开」打开原笔记。「活动」记录导入和已确认的任务状态变化。点来源图标只看该连接，再点一次恢复全部来源。用任务标题、状态或标签查找任务。已停用的来源专用条件会在打开保存视图时提示修改，原查询可继续编辑。

Obsidian 的 `[ ]`、`[/]`、`[x]` 和 `[-]` 默认分别识别为待处理、进行中、已完成和不计划处理，并使用不同状态图示。连接中配置的自定义符号映射优先于默认值；其他未配置符号显示为未知状态。当前来源回写动作支持完成与重开；其他状态可在 Obsidian 中调整后同步到工作台。

```sh
go -C desktop run ./cmd/apilot-app --mock
open -n -a Apilot --args --mock
```

模拟模式启动时默认跟随系统。在「设置 → 常规」可选跟随系统、简体中文或 English，选择立即生效。启动时也可加 `--language zh-Hans` 或 `--language en` 指定本次显示。助理模型和资料、扩展、快捷键各有设置标签。自定义按键见[快捷键与任务查询](keyboard-first.md)。

### Core 任务查询与保存视图

`POST /v1/workbench/task-query` 与 `apilot workbench task query FILE|-` 可使用 `states`、CEL 的 `task.status` 和 `task.labels`，以及不区分大小写的字面标题关键词。用 `source_ids` 传入稳定的连接范围 ID，可在同一查询中只看指定 Obsidian 来源。文件名、路径、章节、原生 ID 和包含路径的定位符可以用于显示或定位，关键词不会从这些值中匹配 Obsidian 任务。标签仍可参与字面关键词匹配。

查询结果继续携带 `native.file`、`native.path` 和 `native.section` 等布局字段，已有视图可以继续显示或排序这些列。来源详情和打开原笔记所用的定位符仍可读取。需要按章节筛选时，为该来源配置规则 `{"kind":"native","key":"section"}`，再用统一字段（例如 `custom.heading`）筛选。

接入保存视图时，保留原 CEL 文本和布局，显示 Core 返回的错误与行列位置，让用户决定是否修改表达式。直接引用已停用的 Obsidian 字段（包括 `native.section`、`native["section"]`、`has(native.section)` 和 `"section" in native`）会返回 `INVALID_ARGUMENT`。若所选的其他来源也提供同名原生字段，Core 会提示缩小到该来源或改用统一的自定义映射。在包含 Obsidian 的查询中，动态索引或整张 `native` 映射无法用于筛选。布局字段和映射来源列表无需因此移除 Obsidian 原生字段。

`query_syntax` 仍使用现有语法，包括 GitHub 的 `status:` 来源标签含义。按统一任务状态筛选可使用 `states` 或 CEL 的 `task.status`。

## 排查连接失败或数据不一致

- 升级后若收到「Restart the existing Apilot service」提示，先退出旧 Apilot，或停止旧的 `--serve` 进程，再用新版启动。同一个数据目录由一个服务持有。
- CLI 能连上但看不到工作台里的任务时，检查两个进程是否使用同一数据目录。使用自定义目录时，在启动服务、CLI 和 UI 的终端中设定同一个绝对路径。都省略 `APILOT_DATA_DIR` 时，使用当前用户的默认目录。
- 从 CLI 执行 `apilot doctor --json` 查看所连接服务报告的 `data_dir`。执行 `apilot workbench connection list --json` 可核对连接名称。

### 排查 Obsidian 连接

检查 vault 和同步范围是否存在，并在连接日志查看失败原因。若回写不可用，确认 Obsidian 正在运行、目标 vault 已打开且已开启命令行接口。小范围同步成功后，可再扩大范围。

## 管理自动化

启动 Apilot 会打开工作台主窗口，并显示 Dock 图标。关闭窗口后，状态栏菜单和定时执行继续运行。点击 Dock 图标，或在状态栏菜单选「打开 Apilot」，可以重新打开主窗口。

工作台的「定时任务」按顺序包含任务、运行历史、观察器和关注事件。在这里创建和编辑自动化任务、立即运行或暂停计划；运行详情可停止执行、查看标准输出与标准错误。观察器支持编辑、启停和删除，关注事件可标为已读并返回关联运行或观察器。「任务」顶层页面仍用于浏览 Local、Obsidian 和 GitHub 等来源任务。

「设置 → 自动化」管理默认超时、并发、历史保留、日志大小、通知和登录时启动。「设置 → 命令行」安装打包的 CLI；界面语言在「设置 → 常规」切换。

## 调整工作区布局

任务列表和详情默认左右并排。可用宽度不足时，两块区域自动改为上下排列。左侧导航默认显示，点击工具栏左侧的侧栏图标可收起或显示。收起后释放出的宽度会立即用于工作区，也可以继续用快捷键或命令面板导航。工具栏最右侧的详情图标可以收起或恢复任务详情。详情标题旁可切换全宽和分栏。

拖动分隔线可以调整比例。用 Tab 聚焦分隔线后，也可以按方向键调整。并排和上下排列各自记住本次会话的比例，双击分隔线恢复默认比例。空间较紧时，「显示选项」和「搜索字段」改用独立滚动浮窗，任务表和页脚保留原位。

## 找任务和跟进进展

打开工作台时，任务列表顶部有当天的 Now 简报。点简报里的任务动作，可定位到列表和详情。点侧栏「Now」或按 `⌘1` 可继续当前会话。点 Now 旁的加号开始新会话。已有未发送且无草稿的空会话时，会直接打开它。首次达到 10 个时折叠最近会话组，展开后最多显示 10 个。点「所有会话」可搜索标题和消息正文，再打开原会话。不同会话保留各自的历史和草稿。简报里用普通文字标注依据。侧栏的 Now 区只列会话。

Now 顶部的「待我评审的 GitHub PR」显示已连接仓库中当前仍直接请求你评审的开放 PR。点标题打开 GitHub。进入 Now 时读取，停留时每两分钟更新，也可点击刷新图标。GitHub App 需要获批 **Pull requests: Read-only** 仓库权限。已有安装在 App 增加权限后，需要由安装所有者批准变更。多个已连接账号会提示检查连接。样例模式可直接查看两条示例，不需要授权。

工具栏的面包屑会显示当前页面、会话或任务。点上级可返回任务列表或 Now 会话视图。底部状态栏显示任务总数、待处理和处理中数量，以及来源同步和运行状态。点计数可进入对应页面或任务视图。连接页按实例显示 GitHub Issues 和 Obsidian Tasks 的范围、身份、能力与同步进展。可添加同类连接，用齿轮编辑各自的配置，用日志图标查看本次会话的同步阶段记录。GitHub 可按账号和仓库配置，用显示名映射原生状态；Obsidian 可配置 vault、范围和任务复选框字符。

「用量」分为模型、会话、同步三个标签。正式工作台的「同步」展示各连接最近 20 条同步记录及其次数、失败数和平均耗时；这些记录不构成长期趋势。模拟模式的模型、会话和同步数据来自演示样例，本次模拟同步会更新同步次数。

在任务列表里选择「全部任务」「处理中」「待处理」或「关注中」。来源图标与搜索框在同一行，可叠加状态筛选。左键点表头排序，右键点表头选择要显示的列，包括 Obsidian 任务的「文件名」「路径」和「章节」。「显示选项」可调整分组。页脚显示当前条目范围、筛选后的总数和页码。每页数量默认为「自动」，按任务列表实际可见高度调整。也可以手动选 10、20、50 或 100 项。搜索、筛选、排序、分组或手动调整每页数量后回到第 1 页。用书签图标保存查询和显示设置，包括列的显隐、顺序和宽度。打开已命名的视图时，图标更新当前视图，下拉菜单可另存为新视图。没有改动时保存按钮不可用。`⌥V` 执行主按钮的操作。正式工作台的命名视图保存在 Apilot 应用数据目录，重启或替换 App 后仍可切换。

单击任务行后，详情区显示描述、来源属性和可用时间，下方的链接、批注、活动和助理各有标签。正式工作台的工作台标签和批注保存在本地，不会写入 GitHub 或 Obsidian；模拟模式的评论保存在本次会话内。可用 `j/k` 跨页浏览，按 `o` 或 Return 打开详情并移入焦点，按 Esc 回列表。若打开详情前侧栏是收起的，也会恢复为收起。打开关联任务后，可用详情顶部的返回链接或 Esc 回到来源任务和原列表位置。详情底部可直接询问当前任务。点工具栏星光会打开助理弹窗，并带上选中的任务或当前 Now 会话。缩放时保留筛选和草稿。自动调整每页数量后，当前任务仍在显示的页内；无选区时保留原页面第一项所在的位置。

## 在样例模式中模拟修改

任务行首的复选框和 `x` 都能完成或重开任务。右键单击任务行可切换连接器支持的其他状态。按 `a` 编辑任务，按 `l` 管理标签。详情里的标签输入框支持添加标签，点击已有标签可直接修改。Enter 应用，编辑时可点取消图标。普通标签按来源规则保存，键值标签保存在本地模拟会话内，可用 `label:=risk:high` 精确搜索。来源修改会先显示等待确认。

| 来源 | 可试的操作 |
| --- | --- |
| Obsidian Tasks | 选择 Obsidian 来源后按标题、状态或标签筛选。查看文档路径和章节，编辑优先级、开始、计划或截止日期。从 vault 标签选择，或添加 `payments/refund` 这样的嵌套标签。 |
| GitHub Issues | 搜索 `source:github repo:=example/payments id:#101` 找到重复回调示例。可从仓库选择标签和负责人，编辑描述、里程碑或关闭原因。 |

要新建任务，按 `n`、`⌘N` 或在 `⌘K` 命令面板中执行「新建任务」，再选择可写来源。

## 验证和截图

1. 在 Now 阅读退款验收简报，关注验收任务。
2. 打开右上角调试面板，点「模拟来源验收通过」。
3. 查看 Now 的新进展，在任务列表搜索客户答复并按 `o` 打开。
4. 清空任务筛选。逐页核对 21 条任务，再把每页数量改为 20，检查第二页剩 1 条。

调试面板可以切换 ChangeTag、回写边界状态和组件预览。批量生成原生窗口截图并退出：

```sh
go -C desktop run ./cmd/apilot-app --mock --capture ../tmp/workbench-mockup
```

模拟模式内的任务、写入、连接、定时运行和助理回复来自本地样例。编辑、命名视图和对话保存在内存，重启后恢复样例。详见[当前限制](known-limitations.md)和[模拟模式开发入口](../desktop/cmd/apilot-mockup/README.md)。
