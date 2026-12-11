package workbench

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	lobetheme "github.com/lobehub/lobe-mygo/pkg/theme"
)

const taskSummaryRowHeight = 52

func (m *mockup) useMockIssueList() bool {
	return m.mockIssueList && m.tasksPanel == tasksListPanel
}

func (m *mockup) mockIssueListControls(c *ui.Context) {
	ui.Row(c.Key("search")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		input := ui.TextInput(c.Key("input"), &m.search).Label(tr("搜索任务")).Placeholder(tr("搜索任务")).Grow(1).MinWidth(60)
		if m.keyboard.focusSearch {
			input.Focus()
			m.keyboard.focusSearch = false
		}
		m.keyboard.editingText = input.Focused()
	})
	ui.Row(c.Key("filters")).FillWidth().Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
		counts, valid := m.mockIssueStateCounts()
		states := [...]string{"全部状态", "未完成", "已完成"}
		var options [len(states)]string
		selected := 0
		for i, state := range states {
			options[i] = tr(state)
			if valid {
				options[i] = fmt.Sprintf("%s %d", options[i], counts[state])
			}
			if state == m.statusFilter {
				selected = i
			}
		}
		if action.Segmented(c.Key("status"), &selected, options[:], action.SegmentedProps{
			Variant: action.SegmentedOutlined, Size: lobetheme.Small,
		}).Label(tr("状态")).Shrink(0).Changed() {
			m.statusFilter = states[selected]
		}
		ui.Spacer(c.Key("space")).Grow(1)
		source := tr("来源")
		if m.sourceFilter != "全部来源" {
			source = fmt.Sprintf(tr("来源：%s"), m.sourceText(m.sourceFilter))
		}
		ui.MenuButton(c.Key("source"), source, func(menu *ui.Menu) {
			if menu.Item(tr("全部来源")).Checked(m.sourceFilter == "全部来源").Chosen() {
				m.sourceFilter, m.sourceFilterID = "全部来源", ""
			}
			for _, scope := range m.connectionsData {
				if menu.Item(m.taskListScopeLabel(scope)).Checked(m.sourceFilterID == scope.ID).Chosen() {
					m.sourceFilter, m.sourceFilterID = scope.Name, scope.ID
				}
			}
		})
		ui.MenuButton(c.Key("labels"), m.mockIssueFilterLabel(mockIssueLabel, tr("标签")), func(menu *ui.Menu) {
			m.mockIssueFilterMenu(menu, mockIssueLabel)
		})
		ui.MenuButton(c.Key("assignee"), m.mockIssueFilterLabel(mockIssueAssignee, tr("经办人")), func(menu *ui.Menu) {
			m.mockIssueFilterMenu(menu, mockIssueAssignee)
		})
		sort := m.effectiveLegacyTaskSort()
		ui.MenuButton(c.Key("sort"), taskSortLabel(sort), func(menu *ui.Menu) {
			for _, column := range taskColumns {
				if !column.Sortable || !m.taskColumnAvailable(column.ID) {
					continue
				}
				for _, descending := range []bool{false, true} {
					order := ui.SortOrder{Column: column.ID, Descending: descending}
					direction := tr("升序")
					if descending {
						direction = tr("降序")
					}
					if menu.Item(tr(column.Title) + " · " + direction).Checked(sort == order).Chosen() {
						m.taskSort = order
					}
				}
			}
		})
		filtered := m.mockIssueFilters != (mockIssueFilters{}) || m.search != "" ||
			m.sourceFilter != "全部来源" || m.statusFilter == "已完成"
		if filtered && ui.Button(c.Key("clear"), tr("清除筛选")).Clicked() {
			m.clearMockIssueFilters()
		}
	})
}

func (m *mockup) mockIssueStateCounts() (map[string]int, bool) {
	query, problem := m.parseSearch()
	counts := make(map[string]int, 3)
	if problem != "" {
		return counts, false
	}
	for _, task := range m.objects {
		if (m.taskWatchOnly && !m.isWatched(task.ID)) || !m.matchesTaskSource(task.ConnectionID) || !m.matchesMockIssueFilters(task) || !m.matchesTask(task, query) {
			continue
		}
		counts["全部状态"]++
		if taskClosed(task) {
			counts["已完成"]++
		} else {
			counts["未完成"]++
		}
	}
	return counts, true
}

func (m *mockup) taskSummaryRows(c *ui.Context, rows []int) {
	result := m.taskListResult()
	var items map[string]common.WorkbenchQueryItem
	if m.usesTaskListDiscovery() && result != nil {
		items = make(map[string]common.WorkbenchQueryItem, len(result.Items))
		for _, item := range result.Items {
			items[item.Task.ID] = item
		}
	}
	for _, index := range rows {
		task := m.objects[index]
		values := m.taskValues(task)
		title := values[0]
		source := m.sourceText(m.connectionName(task.ConnectionID))
		if scope := m.connectionByID(task.ConnectionID); scope != nil {
			source = taskListScopeLabelForIssue(task, scope.Repository, source)
		}
		meta := []string{source, values[1]}
		updated := taskListUpdated(task, false)
		if m.usesTaskListDiscovery() {
			source = taskSummaryNativeID(task, source)
			meta[0] = source
			if item, ok := items[task.ID]; ok {
				updated = taskSummaryTime(item, result.SortOverride == "updated-desc")
			}
		}
		if updated != "—" {
			meta = append(meta, updated)
		}
		details := strings.Join(meta, " · ")
		due, exception, _ := strings.Cut(values[4], " · ")
		if due == "—" {
			due = ""
		} else {
			due = tr("截止日") + " " + due
		}
		deadline := strings.Trim(strings.Join([]string{due, exception}, " · "), " ·")
		theme := c.Theme()
		selected := task.ID == m.taskSelection
		key := c.Key(task.ID)
		labels := taskLabelValues(task)
		if m.usesTaskListDiscovery() {
			labels = task.EffectiveLabels()
		}
		button := ui.ButtonBase(key).Label(title).Tooltip(strings.Join([]string{title, values[6], details, deadline}, "\n")).
			FillWidth().MinWidth(0).Height(taskSummaryRowHeight).Radius(6).Padding(6, 8).Justify(ui.Start).Selected(selected)
		if selected {
			button.Background(theme.Selection)
		} else if button.Hovered() {
			button.Background(theme.SurfaceHover)
		}
		button.Children(func() {
			ui.Column(key).FillWidth().MinWidth(0).Gap(3).Children(func() {
				ui.Row(key.Key("title-row")).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
					components.DataText(key.Key("title"), title).TextColor(theme.Text).FontWeight(600).SingleLine().Ellipsis("…").MinWidth(0)
					m.taskSummaryTags(key.Key("labels"), labels)
				})
				ui.Row(key.Key("metadata")).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
					components.DataText(key.Key("meta"), details).TextColor(theme.TextMuted).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
					if deadline != "" {
						color := theme.TextMuted
						if exception != "" {
							color = theme.Warning
						}
						components.DataText(key.Key("due"), deadline).TextColor(color).SingleLine().Shrink(0)
					}
				})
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

func (m *mockup) taskSummaryTags(c *ui.Context, labels []string) {
	limit := 1
	if m.layout.listWidth >= 500 {
		limit = 2
	}
	theme := c.Theme()
	for i, label := range labels[:min(len(labels), limit)] {
		short := label
		if runes := []rune(label); len(runes) > 12 {
			short = string(runes[:12]) + "…"
		}
		display.Tag(c.Key(strconv.Itoa(i)), short, display.TagProps{Size: lobetheme.Small}).
			Tooltip(label).Shrink(0).Background(theme.SurfaceHover).TextColor(theme.Text)
	}
	if remaining := len(labels) - limit; remaining > 0 {
		components.DataText(c.Key("more"), fmt.Sprintf("+%d", remaining)).
			TextColor(theme.TextMuted).Tooltip(strings.Join(labels[limit:], ", ")).Shrink(0)
	}
}

func taskListScopeLabelForIssue(task sourceObject, repository, source string) string {
	if repo := task.NativeFields["repo"]; repo != "" {
		repository = repo
	}
	if repository != "" && task.NativeID != "" {
		return repository + " · #" + task.NativeID
	}
	return taskListSourceLabel(task, source)
}

func taskSummaryNativeID(task sourceObject, source string) string {
	if task.Kind != common.WorkbenchLocal && task.Kind != common.WorkbenchObsidianTasks {
		return source
	}
	id := strings.TrimSpace(task.NativeID)
	if id == "" || id == task.ID {
		return source
	}
	compact := strings.ReplaceAll(strings.TrimPrefix(id, "apilot-"), "-", "")
	if len(compact) == 32 {
		if _, err := hex.DecodeString(compact); err == nil {
			return source
		}
	}
	return source + " · " + id
}

func taskSummaryTime(item common.WorkbenchQueryItem, sourceSort bool) string {
	var stamp string
	if sourceSort {
		stamp = item.Task.NativeFields["updated_at"]
	} else if value := item.Fields["task.updated"]; value.Text != nil {
		stamp = *value.Text
	}
	updated, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil || updated.IsZero() {
		return "—"
	}
	if englishUI.Load() {
		return updated.Local().Format("Jan 2 · 15:04")
	}
	return updated.Local().Format("01-02 · 15:04")
}
