package workbench

import (
	"fmt"
	"reflect"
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
	if m.restoreConnectionEntryFocus && m.taskListConnectionNotice() == "" && !m.isUnfilteredEmptyTaskList() {
		m.restoreConnectionEntryFocus = false
		m.keyboard.focusSearch = true
	}
	if m.keyboard.focusSearch || q.text != "" || q.err != nil {
		m.listSearchOpen = true
	}
	if m.listSearchOpen {
		ui.Row(c.Key("search-row")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			diagnostic := ""
			if q.err != nil && common.ProtocolError(q.err).Code == "INVALID_ARGUMENT" {
				diagnostic = taskListDiagnostic(q.err)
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
			m.leaveTaskSearch(c, input)
			if q.text != "" && components.IconButton(c.Key("clear-text"), "xmark.circle", tr("清除搜索"), false).Clicked() {
				q.text = ""
				input.Focus()
			}
			if q.text == "" && components.IconButton(c.Key("hide"), "chevron.up", tr("收起搜索"), false).Clicked() {
				m.listSearchOpen = false
				m.keyboard.editingText = false
				c.Invalidate()
			}
		})
	}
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
		if components.SegmentedChoice(c.Key("state"), tr("状态"), options[:], &selected) {
			q.state = states[selected]
		}
		ui.Spacer(c.Key("space")).Grow(1)
		if !m.listSearchOpen && components.IconButton(c.Key("find"), "magnifyingglass", tr("搜索任务"), false).Clicked() {
			m.keyboard.focusSearch = true
			c.Invalidate()
		}
		if len(m.taskListRows()) > 0 {
			m.openTaskButton(c.Key("open-task"))
		}
		source := tr("来源")
		if q.sourceID != "" {
			source = tr("所选来源不可用")
			if connection := m.connectionByID(q.sourceID); connection != nil {
				source = m.taskListScopeLabel(*connection)
			}
			source = fmt.Sprintf(tr("来源：%s"), source)
		}
		components.FilterButton(c.Key("source"), "tray.2", source, q.sourceID != "").Menu(func(menu *ui.Menu) {
			if menu.Item(tr("全部来源")).Checked(q.sourceID == "").Chosen() {
				q.sourceID = ""
			}
			for _, connection := range m.connectionsData {
				if menu.Item(m.taskListScopeLabel(connection)).Checked(q.sourceID == connection.ID).Chosen() {
					q.sourceID = connection.ID
				}
			}
		})
		m.taskLabelPicker(c.Key("label"))
		m.taskListFacet(c.Key("assignee"), "person", tr("经办人"), &q.assignee, m.taskListAssigneeOptions())
		m.taskListSortMenu(c.Key("sort"))
		if q.filtered() && components.Action(c.Key("clear"), tr("清除全部")).Clicked() {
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

func (m *mockup) taskListFacet(c *ui.Context, icon, title string, selected *string, options []string) {
	label := title
	if *selected != "" {
		label += " · " + *selected
	}
	components.FilterButton(c, icon, label, *selected != "").Menu(func(menu *ui.Menu) {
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
	columns := m.taskListOverflowSortColumns()
	if len(columns) == 0 {
		return
	}
	sort := m.nativeTaskListSort()
	result := m.taskListResult()
	label := taskSortLabel(sort)
	overridden := result != nil && result.SortOverride == "updated-desc"
	if overridden {
		label = m.taskListSortLabel(result)
	}
	components.IconButton(c, "ellipsis.circle", tr("其他排序字段"), overridden).Tooltip(label).Menu(func(menu *ui.Menu) {
		for _, column := range columns {
			for _, descending := range []bool{false, true} {
				order := ui.SortOrder{Column: column.ID, Descending: descending}
				if menu.Item(taskSortLabel(order)).Checked(sort == order).Disabled(overridden).Chosen() {
					m.taskSort = order
				}
			}
		}
	})
}

func (m *mockup) taskListOverflowSortColumns() []ui.TableColumn {
	var headers []issueField
	if m.layout.listWidth >= 480 {
		headers = m.issueFields()
	}
	var columns []ui.TableColumn
	for _, column := range taskColumns {
		if !column.Sortable || !m.taskColumnAvailable(column.ID) || taskListSortFields[column.ID] == "" {
			continue
		}
		if slices.ContainsFunc(headers, func(field issueField) bool { return taskColumns[field.index].ID == column.ID }) {
			continue
		}
		columns = append(columns, column)
	}
	return columns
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
	if m.layout.listWidth >= 480 {
		m.issueHeader(c.Key("fields"))
	}
	scroll := ui.Scroll(c.Key("tasks")).Grow(1).MinHeight(0).FillWidth().TrackScroll(&m.pageScroll[tasksPage])
	if height := scroll.LayoutBounds().H; height > 0 && m.taskPageSizeOverride == 0 && !m.inspector {
		if notice := q.restarted || m.hasUnavailableTaskSource(); notice {
			height -= 36
		}
		rowHeight := float32(taskSummaryRowHeight)
		if m.layout.listWidth >= 480 {
			rowHeight = 32
		}
		m.fitTaskListPage(max(1, min(100, int((height+taskResultsGap)/(rowHeight+taskResultsGap)))))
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
				components.StatusLabel(c.Key("diagnostic"), components.Status{Text: taskListDiagnostic(q.err), Icon: "exclamationmark.circle", Color: c.Theme().Warning})
				if common.ProtocolError(q.err).Code != "INVALID_ARGUMENT" && components.Action(c.Key("retry"), tr("重试")).Clicked() {
					q.reset()
					m.keyboard.focusSearch = true
					c.Invalidate()
				}
			case result == nil:
				components.Muted(c.Key("loading"), tr("正在读取任务…"))
			case m.isUnfilteredEmptyTaskList():
				m.unfilteredLiveTaskEmptyState(c.Key("empty-workspace"))
			case result.QueryTotal == 0:
				components.Muted(c.Key("empty"), tr("没有符合条件的任务"))
				if (q.hasFacets() || q.state != "") && components.Action(c.Key("recover"), tr("清除筛选")).Clicked() {
					q.clearFilters()
					m.keyboard.focusSearch = true
					c.Invalidate()
				}
			default:
				if m.layout.listWidth >= 480 {
					m.issueRows(c.Key("rows"), m.taskListRows())
				} else {
					m.taskSummaryRows(c.Key("rows"), m.taskListRows())
				}
			}
		})
	})
	m.taskListFooter(c.Key("footer"))
}

func taskListDiagnostic(err error) string {
	problem := common.ProtocolError(err)
	if problem.Code == "APP_NOT_RUNNING" {
		return tr("请启动 Apilot 本地服务后重试。")
	}
	if problem.Code != "INVALID_ARGUMENT" {
		return err.Error()
	}
	line, lineErr := strconv.Atoi(fmt.Sprint(problem.Details["line"]))
	column, columnErr := strconv.Atoi(fmt.Sprint(problem.Details["column"]))
	if lineErr != nil || columnErr != nil || line < 1 || column < 1 {
		return err.Error()
	}
	message, ok := strings.CutSuffix(problem.Message, fmt.Sprintf(" at line %d, column %d", line, column))
	if !ok {
		return err.Error()
	}
	switch message {
	case "Expected a predicate":
		message = tr("需要一个查询条件")
	case "Expected closing parenthesis":
		message = tr("缺少右括号")
	case "Expected a predicate after AND":
		message = tr("AND 后需要一个查询条件")
	default:
		return err.Error()
	}
	return fmt.Sprintf(tr("%s（第 %d 行，第 %d 列）"), message, line, column)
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

func (q *taskListDiscovery) labelValues() []string {
	if q.label == "" {
		return nil
	}
	return append([]string{q.label}, q.otherLabels...)
}
func (q *taskListDiscovery) toggleLabel(value string) {
	labels := q.labelValues()
	if idx := slices.Index(labels, value); idx >= 0 {
		labels = slices.Delete(labels, idx, idx+1)
	} else if value != "" {
		labels = append(labels, value)
	}
	q.label = ""
	q.otherLabels = nil
	if len(labels) > 0 {
		q.label = labels[0]
		q.otherLabels = labels[1:]
	}
}
func (m *mockup) taskLabelPicker(c *ui.Context) {
	q := &m.taskList
	title := tr("标签")
	if len(q.otherLabels) > 0 {
		title = fmt.Sprintf(tr("标签 · %d"), len(q.otherLabels)+1)
	} else if q.label != "" {
		title += " · " + q.label
	}
	anchor := components.FilterButton(c.Key("toggle"), "tag", title, q.label != "").MaxWidth(190)
	if anchor.Clicked() {
		m.labelPickerOpen = !m.labelPickerOpen
		m.labelQuery = ""
	}
	ui.Popover(c.Key("picker"), anchor, &m.labelPickerOpen, func() {
		components.PopupBody(c).Width(270).Children(func() {
			selected := 0
			if q.matchAll {
				selected = 1
			}
			if components.SegmentedChoice(c.Key("match"), tr("匹配方式"), []string{tr("匹配任一"), tr("匹配全部")}, &selected) {
				q.matchAll = selected == 1
			}
			input := components.Search(c.Key("query"), &m.labelQuery, tr("搜索标签"), tr("输入标签值")).FillWidth().AutoFocus()
			m.keyboard.editingText = m.keyboard.editingText || input.Focused()
			term := strings.TrimSpace(m.labelQuery)
			values := append(m.taskListLabelOptions(), q.labelValues()...)
			slices.Sort(values)
			values = slices.Compact(values)
			if term != "" && !slices.Contains(values, term) {
				values = append([]string{term}, values...)
			}
			if term != "" && input.Submitted() {
				if !slices.Contains(q.labelValues(), term) {
					q.toggleLabel(term)
				}
				m.labelQuery = ""
				c.Invalidate()
			}
			ui.Scroll(c.Key("labels")).FillWidth().Height(190).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for _, label := range values {
						if label == "" || !strings.Contains(strings.ToLower(label), strings.ToLower(term)) {
							continue
						}
						checked := slices.Contains(q.labelValues(), label)
						if ui.Checkbox(c.Key(label), &checked, label).FillWidth().MinHeight(28).Changed() {
							q.toggleLabel(label)
							m.labelQuery = ""
							c.Invalidate()
						}
					}
				})
			})
			ui.Row(c.Key("actions")).FillWidth().Gap(8).Children(func() {
				if components.Action(c.Key("clear"), tr("清除全部")).Disabled(q.label == "").Clicked() {
					q.label = ""
					q.otherLabels = nil
					c.Invalidate()
				}
				ui.Spacer(c).Grow(1)
				if components.Confirm(c.Key("done"), tr("完成")).Clicked() {
					m.labelPickerOpen = false
					anchor.Focus()
				}
			})
		})
	})
}

type issueField struct {
	index int
	width float32
}

func (m *mockup) issueFields() []issueField {
	width := m.layout.listWidth
	sourceWidth := float32(178)
	if width < 650 {
		sourceWidth = 128
	}
	fields := []issueField{{3, sourceWidth}, {0, 0}, {1, 75}}
	if width >= 820 {
		fields = append(fields, issueField{6, 142})
	}
	if width >= 1020 {
		fields = append(fields, issueField{7, 82})
	}
	if width >= 480 {
		fields = append(fields, issueField{4, 104})
	}
	if width >= 720 {
		fields = append(fields, issueField{5, 130})
	}
	return fields
}

func (m *mockup) issueHeader(c *ui.Context) {
	t := c.Theme()
	headerInk := t.TextMuted

	ui.Row(c).FillWidth().Height(30).Padding(0, 6).Gap(8).AlignItems(ui.Center).Background(t.Background).Radius(5).Children(func() {
		for _, field := range m.issueFields() {
			column := taskColumns[field.index]
			key := c.Key(column.ID)
			title := tr(column.Title)
			if !column.Sortable {
				components.DataText(key, title).Width(field.width).Shrink(0).TextColor(headerInk).FontWeight(600)
				continue
			}
			sort := m.nativeTaskListSort()
			overridden := m.taskListResult() != nil && m.taskListResult().SortOverride == "updated-desc"
			if overridden {
				sort = ui.SortOrder{Column: "updated", Descending: true}
			}
			active := sort.Column == column.ID
			tooltip := title
			if active {
				tooltip = taskSortLabel(sort)
			}
			button := components.SortHeader(key, title, tooltip, field.width, active, sort.Descending).Disabled(overridden)
			if button.Clicked() {
				m.taskSort = ui.SortOrder{Column: column.ID, Descending: active && !sort.Descending}
				c.Invalidate()
			}
		}
	})
}

func (m *mockup) issueOrigin(task sourceObject) string {
	source := m.sourceText(m.connectionName(task.ConnectionID))
	if scope := m.connectionByID(task.ConnectionID); scope != nil {
		source = taskListScopeLabelForIssue(task, scope.Repository, source)
	}
	return taskSummaryNativeID(task, source)
}
func (m *mockup) issueRows(c *ui.Context, rows []int) {
	fields := m.issueFields()
	stamps := make(map[string]string, len(rows))
	if result := m.taskListResult(); result != nil {
		for _, item := range result.Items {
			stamps[item.Task.ID] = taskSummaryTime(item, result.SortOverride == "updated-desc")
		}
	}
	for _, index := range rows {
		task := m.objects[index]
		key := c.Key(task.ID)
		values := m.taskValues(task)
		values[3] = m.issueOrigin(task)
		if stamp, ok := stamps[task.ID]; ok && stamp != "—" {
			values[5] = stamp
		}
		selected := m.taskSelection == task.ID
		theme := c.Theme()
		button := components.DataRow(key, values[0], strings.Join([]string{values[0], values[3], values[1], values[4], values[6], values[5]}, " · "), 32, selected)
		button.Children(func() {
			ui.Row(key).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				for _, field := range fields {
					cell := key.Key(taskColumns[field.index].ID)
					box := ui.Row(cell).Gap(5).AlignItems(ui.Center)
					if field.width == 0 {
						box.Grow(1).MinWidth(0)
					} else {
						box.Width(field.width).Shrink(0)
					}
					box.Children(func() {
						value := values[field.index]
						color := theme.Text
						switch field.index {
						case 3:
							if scope := m.connectionByID(task.ConnectionID); scope != nil {
								connectorLogo(cell.Key("mark"), scope.SourceKind, 15)
							}
						case 1:
							mark, ink := "circle", theme.TextMuted
							switch {
							case value == tr("已完成"):
								mark, ink = "checkmark.circle.fill", theme.Success
							case taskClosed(task):
								mark = "minus.circle"
								color = theme.TextMuted
							case value == tr("等待验收"):
								mark, ink = "clock.fill", theme.Warning
							case value == tr("进行中") || value == tr("处理中"):
								mark, ink = "circle.lefthalf.filled", theme.Accent
							}
							if mark != "circle" {
								color = theme.Text.Mix(ink, .64)
							}
							components.Symbol(cell.Key("status"), mark, ink).Size(13, 13).Shrink(0)
						case 6:
							tags := task.EffectiveLabels()
							if len(tags) > 0 {
								components.CategoryTag(cell.Key("tag"), tags[0], tags[0]).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(value)
								if len(tags) > 1 {
									components.DataText(cell.Key("more"), fmt.Sprintf("+%d", len(tags)-1)).TextColor(theme.Text).FontSize(12)
								}
							}
							return
						case 5:
							color = theme.TextMuted
						}
						if value == "" {
							value = "—"
						}
						if (selected || button.Pressed()) && color == theme.TextMuted {
							color = theme.Text
						}
						label := components.DataText(cell.Key("value"), value).TextColor(color).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(value)
						if field.index == 0 {
							label.FontWeight(600)
						}
					})
				}
			})
		})
		if selected && m.restoreTaskFocus {
			button.Focus(ui.FocusOptions{PreventScroll: !m.layout.revealSelection})
			m.restoreTaskFocus = false
		}
		if selected && m.layout.revealSelection {
			button.ScrollIntoView()
			m.layout.revealSelection = false
		}
		if button.Clicked() {
			m.taskSelection = task.ID
			m.openFullTask(index)
			c.Invalidate()
		}
	}
}
