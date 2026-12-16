# Apilot 主页视觉指南 · 柔彩

v9 A「柔彩」是浅色任务主页的视觉定稿。用户要能先看清当前任务范围，再扫读任务标题和状态，最后借助标签辨认类别。陶红标出当前范围，浅色按钮表示可用操作，分类色只用于标签。保留现有字段、顺序、密度、导航和交互。竞稿切换器仅供评审，产品无需提供换肤入口。

## 从主题到组件

沿用[工作台规范](../apilot-macos-ui.md)和[共享主题](../../../desktop/internal/ui/components/theme.go)。先取主题基色，再派生浅色，按语义分配给组件的各个状态。下表是视觉目标，配方集中放在共享主题或组件样式中，页面只选择组件与状态。

`Mix(X, Y, p)` 表示 MyGo 的 `X.Mix(Y, p)`，第二种颜色占比为 p。用不透明底色计算，避免悬停或选中时透出下层颜色。主色为 `Accent`（陶红），深色文字用 `AccentPressed`（`#8C2F1F`）。

| 对象 | 默认外观 | 状态反馈 |
| --- | --- | --- |
| 侧栏 | 底色 `Mix(Surface, Accent, 0.055)`，图标用 `TextMuted` | 当前项用 `Selection` 底、`Accent` 图标和半粗 `Text`。悬停其他项用 `SurfaceHover` |
| 状态分段 | `Background` 底，半径 15 pt，内边距与间隔各 2 pt。选项高 26 pt，半径 13 pt，文字 13 pt | 仅当前项用 `Accent` 实底和 `AccentText` 白字。未选项悬停用 `SurfaceHover`。按下用 `SurfacePressed` 和 `Text` |
| 来源、标签、经办人筛选 | 底色 `Mix(Surface, Accent, 0.09)`，1 pt 边线用 `Mix(Surface, Accent, 0.30)`。图标用 `Accent`，文字用 `AccentPressed`。最小高度 30 pt，半径 15 pt | 生效后用 `Selection` 底、`Accent` 边线、深陶红文字和勾号，保留已选值或可移除的标签。默认悬停用 `SurfaceHover`，生效后悬停或按下用 `SurfacePressed` |
| 表头与任务行 | 表头用 `Background` 和半粗 `TextMuted`，排序列文字与箭头用 `Accent`。任务行用 `Surface`，标题字重 600，其他值常规 | 悬停用 `SurfaceHover`，按下用 `SurfacePressed`。选中用 `Selection` 和 1 pt `Accent` 边线。选中或按下时次文字改用 `Text` |
| 业务状态 | 图形与状态原文并列。待处理用空心圆，进行中用陶红半圆，等待验收用 `Warning` 时钟，已完成用 `Success` 勾号 | 保留来源状态文字。时钟、半圆和完成勾号旁的文字用 `Mix(Text, 图标色, 0.64)`。失败沿用 `Danger` 和明确说明 |

键盘焦点用独立轮廓，切换焦点时保留选择。禁用控件沿用系统反馈。普通日期、来源图标和业务状态保持各自含义。

## 工作台共享组件

主页、任务查询、看板、会话和其他工作台页面按同一角色复用下列入口。主页的字段和行高只用于主页回归。保留系统对话框、原生表格和连接器标识各自的行为与外观。

| 用途 | Go 入口 |
| --- | --- |
| 导航底面、按钮或视图选择反馈、记录选中轮廓 | [SidebarSurface、SelectionFeedback、CollectionFeedback](../../../desktop/internal/ui/components/soft.go) |
| 状态与布局分段、视图条、标签和键值对 | [SegmentedChoice、ViewStrip、Tag、KeyValueTag](../../../desktop/internal/ui/components/workspace.go) |
| 筛选菜单、已应用条件、列表中的缩略标签 | [FilterButton、CategoryTag](../../../desktop/internal/ui/components/soft.go) |
| 图标命令、图标切换、状态文本 | [IconButton、IconToggle、StatusLabel](../../../desktop/internal/ui/components/controls.go) |
| 通用列表项和表格 | [ListRow、DataTable](../../../desktop/internal/ui/components/collection.go) |

先在共享组件实现新状态，再让页面传入语义、值和回调。保留原有菜单类型、焦点返回和键盘命令。用 `go -C desktop test ./internal/ui/...` 验证组件与页面。浅色和深色的对比度用例见[组件测试](../../../desktop/internal/ui/components/soft_test.go)。

## 视图与列表同步验收

- 视图页签与列表状态分段共用选中和按下样式。视图切换保留各自的查询、草稿和分页。新视图、视图设置使用 `SoftButton`，设置展开时保留滑杆图标。
- 看板用 `BoardLane` 和 `BoardCard`。列头保留状态文字和计数，卡片沿用列表的来源标识、半粗任务名和选中轮廓。
- 表格保留系统表头、列宽调整和原有字段顺序。宽窗核对来源名称、状态图标及日期，窄窗核对截断提示与翻页。列宽以用户保存值为准。
- 三档尺寸下分别打开看板和表格，搜索任务、切换视图、翻页再返回列表。分别记录两类视图和列表的结果，首屏条数基线只适用于列表。

## 标签分类色

标签使用 12 pt 文字、上下 2 pt 和左右 5 pt 内边距、10 pt 圆角。底色为 `Mix(Surface, 分类色, 0.14)`，文字为 `Mix(Text, 分类色, 0.65)`。多标签的额外数量用普通文字显示。

| 预览样例 | ops | refund | payments/ops | documentation |
| --- | --- | --- | --- | --- |
| 分类色 | `#3664AB` | `#914982` | `#28746D` | `#97600B` |

这些名称只用于重现合成样例。展示层按完整标签值稳定分配四种分类色，新标签沿用相同规则。截断只影响显示文字。键值标签按键名分配颜色。保留来源提供的标签原文，避免按关键词推断优先级、成功或失败，也不要向来源写入展示色。

## 同场景复核

1. 用相同的 GitHub 和 Obsidian 合成任务，固定语言、排序、筛选、侧栏和详情状态。宽窗按来源、任务、状态、标签、经办人、截止日核对对齐。窄窗沿用已有响应式规则。
2. 在默认字号、简中、侧栏展开、详情关闭、自动分页、14 条未完成的样例下，对照下表。条数是同场景回归参考，保留字体缩放和长文适配能力。

   | 窗口（pt） | 1190 × 730 | 860 × 580 | 680 × 580 |
   | --- | --- | --- | --- |
   | 首屏条数 | 12 | 8 | 7 |
   | 相邻行起点距离（pt） | 40 | 40 | 40 |

3. 依次核对默认、悬停、按下、筛选生效、行选中、键盘焦点和禁用。清除后核对范围、选区和分页。对照同一位置的截图，分别记录原生窗口实拍和布局测试结果。
4. 检查实际前景与背景组合。普通文字对比度至少 4.5:1，识别控件和状态所必需的非文字线索至少 3:1。单独记录未通过的组合和未验证状态。按[人工评审清单](../../../.agents/skills/apilot-workbench-ui-lint/references/rubric.md)记录视觉层级，交互用例通过率单列。
