package workbench

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

func (m *mockup) taskListDiscoveryControls(c *ui.Context) {
	q := &m.taskList
	ui.Row(c.Key("search-row")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		components.Symbol(c.Key("search-icon"), "magnifyingglass", c.Theme().TextMuted)
		input := ui.TextInput(c.Key("search"), &q.text).Label(tr("搜索任务")).Placeholder(tr("搜索任务")).Grow(1).MinWidth(60)
		if m.keyboard.focusSearch {
			input.Focus()
			m.keyboard.focusSearch = false
		}
		m.keyboard.editingText = input.Focused()
		if q.text != "" && components.IconButton(c.Key("clear-text"), "xmark.circle", tr("清除搜索"), false).Clicked() {
			q.text = ""
			input.Focus()
		}
		if len(m.taskListRows()) > 0 {
			m.openTaskButton(c.Key("open-task"))
		}
	})
	ui.Row(c.Key("filters")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		stateLabel := tr("全部状态")
		if q.state != "" {
			stateLabel = fmt.Sprintf(tr("状态：%s"), tr(workbenchStateLabel(q.state)))
		}
		ui.MenuButton(c.Key("state"), stateLabel, func(menu *ui.Menu) {
			if menu.Item(tr("全部状态")).Checked(q.state == "").Chosen() {
				q.state = ""
			}
			for _, state := range taskBoardStates {
				if menu.Item(tr(workbenchStateLabel(state))).Checked(q.state == state).Chosen() {
					q.state = state
				}
			}
		})
		label := tr("全部标签")
		if q.label != "" {
			label = fmt.Sprintf(tr("标签：%s"), q.label)
		}
		ui.MenuButton(c.Key("label"), label, func(menu *ui.Menu) {
			if menu.Item(tr("全部标签")).Checked(q.label == "").Chosen() {
				q.label = ""
			}
			for _, label := range m.taskListLabelOptions() {
				if menu.Item(label).Checked(q.label == label).Chosen() {
					q.label = label
				}
			}
		})
		source := tr("全部来源")
		if q.sourceID != "" {
			source = tr("所选来源不可用")
			if connection := m.connectionByID(q.sourceID); connection != nil {
				source = m.taskListScopeLabel(*connection)
			}
			source = fmt.Sprintf(tr("来源：%s"), source)
		}
		ui.MenuButton(c.Key("source"), source, func(menu *ui.Menu) {
			if menu.Item(tr("全部来源")).Checked(q.sourceID == "").Chosen() {
				q.sourceID = ""
			}
			for _, connection := range m.connectionsData {
				if menu.Item(m.taskListScopeLabel(connection)).Checked(q.sourceID == connection.ID).Chosen() {
					q.sourceID = connection.ID
				}
			}
		})
		if q.filtered() && ui.Button(c.Key("clear"), tr("清除全部")).Clicked() {
			q.clearFilters()
		}
	})
}

func (m *mockup) taskListScopeLabel(selected connection) string {
	name := m.sourceText(selected.Name)
	for _, scope := range m.connectionsData {
		if scope.ID != selected.ID && scope.Name == selected.Name {
			return name + " · " + selected.ID
		}
	}
	return name
}

func taskListEffectiveLabels(task sourceObject) []string {
	var labels []string
	for i, label := range taskLabelValues(task) {
		if i < len(task.Labels) && task.Kind == obsidianTasks {
			label = strings.TrimPrefix(label, "#")
		}
		label = strings.TrimSpace(label)
		if label != "" && !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	return labels
}

func (m *mockup) taskListLabelOptions() []string {
	seen := make(map[string]bool)
	var labels []string
	for _, task := range m.objects {
		for _, label := range taskListEffectiveLabels(task) {
			if !seen[label] {
				seen[label] = true
				labels = append(labels, label)
			}
		}
	}
	if active := m.taskList.label; active != "" && !seen[active] {
		labels = append(labels, active)
	}
	slices.Sort(labels)
	return labels
}

func (m *mockup) layoutTaskListDiscovery(c *ui.Context) {
	q := &m.taskList
	scroll := ui.Scroll(c.Key("tasks")).Grow(1).MinHeight(0).FillWidth().TrackScroll(&m.pageScroll[tasksPage])
	if height := scroll.LayoutBounds().H; height > 0 && m.taskPageSizeOverride == 0 && !m.inspector {
		header, row := components.TableHeights(c.Theme())
		m.fitTaskListPage(max(1, min(100, int((height-header)/row))))
	}
	m.ensureTaskList()
	scroll.Children(func() {
		ui.Column(c).FillWidth().Gap(taskResultsGap).Children(func() {
			result := m.taskListResult()
			if q.restarted && result != nil {
				components.Muted(c.Key("restarted"), tr("结果已更新，已返回第 1 页"))
			}
			switch {
			case m.liveError || m.liveDisconnected:
				m.connectionGuidance(c.Key("unavailable"), tr("暂时无法确认任务列表，请检查连接。"))
			case q.err != nil:
				components.StatusLabel(c.Key("diagnostic"), components.Status{Text: q.err.Error(), Icon: "exclamationmark.circle", Color: c.Theme().Warning})
				if common.ProtocolError(q.err).Code != "INVALID_ARGUMENT" && ui.Button(c.Key("retry"), tr("重试")).Clicked() {
					q.reset()
					c.Invalidate()
				}
			case result == nil:
				components.Muted(c.Key("loading"), tr("正在读取任务…"))
			case result.QueryTotal == 0 && !q.filtered():
				m.unfilteredLiveTaskEmptyState(c.Key("empty-workspace"))
			case result.QueryTotal == 0:
				components.Muted(c.Key("empty"), tr("没有符合条件的任务"))
				if ui.Button(c.Key("recover"), tr("清除筛选")).Clicked() {
					q.clearFilters()
				}
			default:
				m.taskTables(c.Key("table"), m.taskListRows())
			}
		})
	})
	m.taskListFooter(c.Key("footer"))
}

func (m *mockup) taskListFooter(c *ui.Context) {
	q := &m.taskList
	result := m.taskListResult()
	page, pages := m.taskListPagePosition()
	ui.Divider(c)
	ui.Row(c.Key("summary")).FillWidth().Height(18).Gap(8).Children(func() {
		if result != nil {
			summary := tr("共 0 项")
			if result.QueryTotal > 0 {
				first := page*q.input.Limit + 1
				summary = fmt.Sprintf(tr("第 %d–%d 项 · 共 %d 项"), first, first+len(result.Items)-1, result.QueryTotal)
			}
			components.DataText(c.Key("total"), summary).TextColor(c.Theme().TextMuted).SingleLine()
			sort := m.taskListSortLabel(result)
			components.DataText(c.Key("sort"), sort).TextColor(c.Theme().TextMuted).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(sort)
		}
	})
	ui.Row(c.Key("paging")).FillWidth().Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Spacer(c).Grow(1)
		options := []string{tr("自动"), "1", "10", "20", "50", "100"}
		size := options[0]
		if m.taskPageSizeOverride > 0 {
			size = strconv.Itoa(m.taskPageSizeOverride)
		}
		if ui.Select(c.Key("page-size"), &size, options).Label(tr("每页数量")).Width(88).Changed() {
			m.taskPageSizeOverride, _ = strconv.Atoi(size)
			q.reset()
			q.input = m.taskListInput()
			m.clearTaskListSelection()
			c.Invalidate()
		}
		if components.IconButton(c.Key("previous"), "chevron.left", tr("上一页"), result == nil || page == 0).Clicked() {
			m.browseTaskListPage(-1, 0)
		}
		if result != nil {
			components.Muted(c.Key("page"), fmt.Sprintf(tr("第 %d / %d 页"), page+1, pages))
		}
		if components.IconButton(c.Key("next"), "chevron.right", tr("下一页"), result == nil || page+1 >= pages).Clicked() {
			m.browseTaskListPage(1, 0)
		}
	})
}

func (m *mockup) taskListSortLabel(result *common.WorkbenchTaskQueryResult) string {
	if result.SortOverride == "updated-desc" {
		return tr("按来源更新时间降序（查询）")
	}
	sort := m.nativeTaskListSort()
	direction := tr("升序")
	if sort.Descending {
		direction = tr("降序")
	}
	for _, column := range taskColumns {
		if column.ID == sort.Column {
			return fmt.Sprintf(tr("排序：%s · %s"), tr(column.Title), direction)
		}
	}
	return ""
}

func taskListSourceLabel(task sourceObject, fallback string) string {
	if task.NativeID != "" && (task.Kind == common.WorkbenchGitHubIssues || task.Kind == common.WorkbenchGitHubRepository || task.Kind == managedGitHub) {
		repo := task.NativeFields["repository"]
		if repo == "" {
			repo = task.NativeFields["repo"]
		}
		if repo != "" {
			fallback = repo
		}
		return fallback + " · #" + task.NativeID
	}
	return fallback
}

func taskListUpdated(task sourceObject, sourceSort bool) string {
	if !sourceSort && len(task.Activity) > 0 {
		if text := taskActivityTime(task.Activity[len(task.Activity)-1]); text != "" {
			return text
		}
	}
	if instant, err := time.Parse(time.RFC3339Nano, task.NativeFields["updated_at"]); err == nil && !instant.IsZero() {
		return instant.Local().Format("2006-01-02 15:04:05")
	}
	return "—"
}
