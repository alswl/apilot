package workbench

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	lobetheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

func (m *mockup) taskListDiscoveryControls(c *ui.Context) {
	q := &m.taskList
	if m.restoreConnectionEntryFocus && m.taskListConnectionNotice() == "" && !m.isUnfilteredEmptyTaskList() {
		m.restoreConnectionEntryFocus = false
		m.keyboard.focusSearch = true
	}
	ui.Row(c.Key("search-row")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		diagnostic := ""
		if q.err != nil && common.ProtocolError(q.err).Code == "INVALID_ARGUMENT" {
			diagnostic = q.err.Error()
		}
		input := ui.TextInput(c.Key("search"), &q.text).Label(tr("搜索任务")).Placeholder(tr("搜索任务")).Description(diagnostic).Grow(1).MinWidth(60)
		if m.keyboard.focusSearch {
			q.cancelEdgeDetail()
			input.Focus()
			m.keyboard.focusSearch = false
		}
		m.keyboard.editingText = input.Focused()
		if m.keyboard.editingText {
			q.cancelEdgeDetail()
			m.restoreTaskFocus = false
		}
		if q.text != "" && components.IconButton(c.Key("clear-text"), "xmark.circle", tr("清除搜索"), false).Clicked() {
			q.text = ""
			input.Focus()
		}
		if len(m.taskListRows()) > 0 {
			m.openTaskButton(c.Key("open-task"))
		}
	})
	ui.Row(c.Key("filters")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		states := [...]string{"", "open", "done"}
		options := [...]string{tr("全部状态"), tr("未完成"), tr("已完成")}
		selected := 0
		counts, counted := m.taskListStatusCounts()
		for i, state := range states {
			if state == q.state {
				selected = i
			}
			if counted {
				options[i] = fmt.Sprintf("%s %d", options[i], counts[i])
			}
		}
		if action.Segmented(c.Key("state"), &selected, options[:], action.SegmentedProps{
			Variant: action.SegmentedOutlined, Size: lobetheme.Small,
		}).Label(tr("状态")).Shrink(0).Changed() {
			q.state = states[selected]
		}
		ui.Spacer(c.Key("space")).Grow(1)
		source := tr("来源")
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
		m.taskListFacet(c.Key("label"), tr("标签"), &q.label, m.taskListLabelOptions())
		m.taskListFacet(c.Key("assignee"), tr("经办人"), &q.assignee, m.taskListAssigneeOptions())
		m.taskListSortMenu(c.Key("sort"))
		if q.filtered() && ui.Button(c.Key("clear"), tr("清除全部")).Clicked() {
			q.clearFilters()
		}
	})
}

func (m *mockup) taskListStatusCounts() ([3]int, bool) {
	var counts [3]int
	q := &m.taskList
	if result := m.taskListResult(); result == nil || q.countRequest == nil ||
		!q.countRequest.matches(result) || !q.countRequest.matches(q.counts) ||
		!reflect.DeepEqual(q.countRequest.input, taskListCountsInput(m.taskListInput())) {
		return counts, false
	}
	counts[0] = q.counts.QueryTotal
	for _, group := range q.counts.Columns {
		switch group.Key {
		case "done", "cancelled":
			counts[2] += group.Count
		}
	}
	counts[1] = counts[0] - counts[2]
	return counts, true
}

func (m *mockup) taskListFacet(c *ui.Context, title string, selected *string, options []string) {
	label := title
	if *selected != "" {
		label += " · " + *selected
	}
	ui.MenuButton(c, label, func(menu *ui.Menu) {
		if menu.Item(tr("任意值")).Checked(*selected == "").Chosen() {
			*selected = ""
		}
		for _, value := range options {
			if menu.Item(value).Checked(*selected == value).Chosen() {
				*selected = value
			}
		}
	})
}

func (m *mockup) taskListAssigneeOptions() []string {
	var options []string
	for _, task := range m.objects {
		options = append(options, task.Assignees...)
	}
	if m.taskList.assignee != "" {
		options = append(options, m.taskList.assignee)
	}
	slices.Sort(options)
	return slices.Compact(options)
}

func (m *mockup) taskListSortMenu(c *ui.Context) {
	sort := m.nativeTaskListSort()
	result := m.taskListResult()
	label := taskSortLabel(sort)
	overridden := result != nil && result.SortOverride == "updated-desc"
	if overridden {
		label = m.taskListSortLabel(result)
	}
	ui.MenuButton(c, label, func(menu *ui.Menu) {
		for _, column := range taskColumns {
			if !column.Sortable || !m.taskColumnAvailable(column.ID) || taskListSortFields[column.ID] == "" {
				continue
			}
			for _, descending := range []bool{false, true} {
				order := ui.SortOrder{Column: column.ID, Descending: descending}
				if menu.Item(taskSortLabel(order)).Checked(sort == order).Disabled(overridden).Chosen() {
					m.taskSort = order
				}
			}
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

func (m *mockup) taskListLabelOptions() []string {
	seen := make(map[string]bool)
	var labels []string
	for _, task := range m.objects {
		for _, label := range task.EffectiveLabels() {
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
		if notice := q.restarted || m.hasUnavailableTaskSource(); notice {
			height -= 36
		}
		m.fitTaskListPage(max(1, min(100, int((height+taskResultsGap)/(taskSummaryRowHeight+taskResultsGap)))))
	}
	m.ensureTaskList()
	scroll.Children(func() {
		ui.Column(c).FillWidth().Gap(taskResultsGap).Children(func() {
			result := m.taskListResult()
			if q.restarted && result != nil {
				components.Muted(c.Key("restarted"), tr("结果已更新，已返回第 1 页"))
			}
			notice := m.taskListConnectionNotice()
			if notice != "" {
				m.connectionGuidance(c.Key("source-notice"), notice)
			}
			switch {
			case m.liveError || m.liveDisconnected:
				return
			case q.err != nil:
				components.StatusLabel(c.Key("diagnostic"), components.Status{Text: q.err.Error(), Icon: "exclamationmark.circle", Color: c.Theme().Warning})
				if common.ProtocolError(q.err).Code != "INVALID_ARGUMENT" && ui.Button(c.Key("retry"), tr("重试")).Clicked() {
					q.reset()
					c.Invalidate()
				}
			case result == nil:
				components.Muted(c.Key("loading"), tr("正在读取任务…"))
			case m.isUnfilteredEmptyTaskList():
				m.unfilteredLiveTaskEmptyState(c.Key("empty-workspace"))
			case result.QueryTotal == 0:
				components.Muted(c.Key("empty"), tr("没有符合条件的任务"))
				if (q.hasFacets() || q.state != "") && ui.Button(c.Key("recover"), tr("清除筛选")).Clicked() {
					q.clearFilters()
				}
			default:
				m.taskSummaryRows(c.Key("rows"), m.taskListRows())
			}
		})
	})
	m.taskListFooter(c.Key("footer"))
}

func (m *mockup) taskListConnectionNotice() string {
	if m.liveError || m.liveDisconnected {
		return tr("暂时无法确认任务列表，请检查连接。")
	}
	if m.hasUnavailableTaskSource() {
		return tr("部分来源无法同步，列表可能不完整。")
	}
	return ""
}

func (m *mockup) isUnfilteredEmptyTaskList() bool {
	result := m.taskListResult()
	return result != nil && result.QueryTotal == 0 && len(m.objects) == 0 &&
		!m.taskList.filtered() && m.taskListConnectionNotice() == ""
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
	return taskSortLabel(m.nativeTaskListSort())
}

func taskSortLabel(sort ui.SortOrder) string {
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
