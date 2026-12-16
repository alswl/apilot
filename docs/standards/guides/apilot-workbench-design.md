# 工作台设计与迁移指南

[macOS 界面规范](../apilot-macos-ui.md)定义工作台的结构、文字与主题。[柔彩指南](apilot-home-soft-color.md)记录已确认的任务主页样式。

## 页面与组件

- 改动前写清用户要做的判断、对象、动作和反馈。新增页面或独立窗口须先获得负责人明确授权，演示版本也适用。说明既有页面无法满足任务的原因，以及用户如何进入和返回。演示改版后按用户任务盘点页面，标出重复或用途不清的入口。
- 工作台、设置、弹窗和演示统一复用[共享组件](../../../desktop/internal/ui/components)。缺失的模式在共享库扩展，所有同类入口一起更新。保留原生控件和连接器品牌。按[组件映射](apilot-home-soft-color.md#工作台共享组件)使用分段、筛选、分类标签和选中反馈。
- 记录每个临时界面的可见入口、快捷键、返回焦点、选区、滚动位置和草稿。Esc 先关闭最内层，文字输入时保留字符输入。
- 区分来源数据与本地数据。使用同一生产视图分别验证 GitHub、Obsidian 数据。空态、筛选无结果、加载中和功能不可用分别处理，说明何时有数据、下一步操作或缺少的前提。

## 按钮与自然宽度

参考 [Apple Auto Layout](https://developer.apple.com/library/archive/documentation/UserExperience/Conceptual/AutolayoutPG/AnatomyofaConstraint.html)、[Fluent 2](https://fluent2.microsoft.design/components/web/react/core/button/usage/) 和 [Carbon](https://carbondesignsystem.com/components/button/usage/)。等宽按钮组参见 [Apple 布局示例](https://developer.apple.com/library/archive/documentation/UserExperience/Conceptual/AutolayoutPG/ViewswithIntrinsicContentSize.html)，删除语义参见 [Apple Destructive](https://developer.apple.com/documentation/SwiftUI/ButtonRole/destructive)，对比度参见 [WCAG](https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum.html)。下表尺寸为 Apilot 的本地约定。

| 用途 | 表现与布局 |
| --- | --- |
| 保存、创建 | 同一决策组最多一个实心 Accent 主动作。普通文字按钮高 30 pt、最小宽 64 pt、左右内边距各 12 pt、圆角 9 pt，组内间隔 8 pt |
| 取消、保留、同等优先级操作 | 中性表面，按文案自然增长。列内命令靠起始边，弹窗关闭靠末端。避免继承父容器的横向拉伸 |
| 最终删除或移除 | 使用清晰动词、Danger 文字与描边，提供安全返回。默认焦点放在安全操作上，防止回车误删 |
| 筛选、链接、图标 | 筛选浅底并保留选中反馈，链接按文字宽度布局，独立图标按钮 32 × 30 pt，提供可访问名称和提示 |
| 导航、列表行、看板卡片 | 整行或整卡可选时保留完整点击区域。等宽操作组需要明确的布局理由 |

保留已有键盘行为、禁用逻辑和来源权限。核对悬停、按下、焦点和禁用效果。普通文字对比度至少 4.5:1，关键图标至少 3:1。

## 分区滚动

按用户正在操作的对象划分区域。侧栏、列表、详情分别滚动，看板横移、长列纵滚。固定当前范围、筛选、分页和操作区。设置保留导航和保存操作，对话保留输入框，连接观测保留来源和时段选择。切换再返回时恢复位置。单篇报告和连续表单可以共享一个滚动区，避免同向嵌套。参见 [Apple Scroll views](https://developer.apple.com/design/human-interface-guidelines/scroll-views) · [Apple Split views](https://developer.apple.com/design/human-interface-guidelines/split-views) · [VS Code User Interface](https://code.visualstudio.com/docs/editing/getting-started/userinterface)。

## 任务主页

仅调整视觉时保留字段顺序、响应式布局、信息密度、导航和交互。当前范围用实心陶红，筛选浅色，分类与流程状态分别表达。样例开关和夹具标签不进入产品逻辑。列表密度目标仅用于列表。

列表、视图表格和看板分别在 1190 × 730、860 × 580、680 × 580 pt 下对照同一数据和交互状态。检查中英文、焦点、选择和返回后的筛选与分页。分别记录原生截图、布局测试、未验证状态和交互结果。视觉层级结果归入 `visual-hierarchy`。

## 旧窗口迁移

1. 按原顺序盘点功能，映射到工作台页面、设置分区或系统入口。覆盖菜单栏、快捷键、模态编辑器归属、通知目标、登录行为和 CLI 安装。切换默认窗口前验证旧数据可达和入口有效。
2. 外部只读来源保持只读。Local 连接用同一服务和数据目录验证 CLI 导入与工作台展示。源码演示通过正式连接器和 CLI 准备数据，核对启动命令，必要时记录检出目录。
3. 替换已安装应用时，验证打包 App 和内置 CLI，覆盖菜单栏打开、导航、编辑器返回和窗口重新打开。记录构建身份、签名与待人工验证的系统行为。

## 交付

运行 `make check-workbench`。扩展共享状态时同步更新[组件测试](../../../desktop/internal/ui/components/soft_test.go)，运行 `go -C desktop test ./internal/ui/...`。按需使用 [UI lint](../../../.agents/skills/apilot-ui-lint/SKILL.md) 逐页比较，区分预览与产品验证。
