package workbench

import (
	"fmt"
	"strconv"

	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

const taskBoardColumnWidth = 224
const taskBoardColumnGap = 12
const taskBoardWidth = float32(len(taskBoardStates)*taskBoardColumnWidth + (len(taskBoardStates)-1)*taskBoardColumnGap)

var taskBoardStates = [...]string{"open", "in_progress", "done", "cancelled", "unknown"}

func (m *mockup) taskLayoutControl(c *ui.Context) {
	selected := 0
	if m.taskBoard {
		selected = 1
	}
	if components.SegmentedChoice(c, tr("任务布局"), []string{tr("表格"), tr("看板")}, &selected) {
		m.taskBoard = selected == 1
		m.customQuery.page = 0
		m.customQuery.immediate = true
		m.taskDisplayOpen = false
		m.closeInspector()
		m.restoreTaskFocus = false
		c.Invalidate()
	}
}

func (m *mockup) taskBoardColumns(rows []int) [len(taskBoardStates)][]int {
	var columns [len(taskBoardStates)][]int
	for _, row := range rows {
		column := len(columns) - 1
		taskState := m.objects[row].State
		if m.useMockProjectView() && taskState == "" {
			taskState = m.mockProjectBoardState(m.objects[row])
		}
		for i, state := range taskBoardStates {
			if taskState == state {
				column = i
				break
			}
		}
		columns[column] = append(columns[column], row)
	}
	return columns
}

func (m *mockup) taskNavigationRows() []int {
	rows := m.taskRows()
	if !m.taskBoard || m.activeTaskQuery() != nil {
		return rows
	}
	columns := m.taskBoardColumns(rows)
	ordered := make([]int, 0, len(rows))
	for _, column := range columns {
		ordered = append(ordered, column...)
	}
	return ordered
}

func (m *mockup) taskBoardSort(c *ui.Context) {
	var options []string
	selected := taskColumns[0].Title
	sortOrder := m.effectiveLegacyTaskSort()
	for _, column := range taskColumns {
		if !column.Sortable || !m.taskColumnAvailable(column.ID) {
			continue
		}
		options = append(options, column.Title)
		if column.ID == sortOrder.Column {
			selected = column.Title
		}
	}
	previous := selected
	localizedSelect(c.Key("field"), &selected, options, 138).Label(tr("排序字段"))
	if selected != previous {
		for _, column := range taskColumns {
			if selected == column.Title {
				m.taskSort = ui.SortOrder{Column: column.ID}
				break
			}
		}
		m.taskBoardScroll.Y = 0
	}
	label, symbol := tr("升序"), "arrow.up"
	if sortOrder.Descending {
		label, symbol = tr("降序"), "arrow.down"
	}
	if components.IconToggle(c.Key("direction"), symbol, label, sortOrder.Descending).Disabled(sortOrder != m.taskSort).Clicked() {
		m.taskSort.Descending = !sortOrder.Descending
		m.taskBoardScroll.Y = 0
	}
}

func (m *mockup) taskBoardResults(c *ui.Context, rows []int) {
	if !m.usesProjectView() {
		ui.Row(c.Key("toolbar")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			components.Muted(c.Key("sort-label"), tr("排序"))
			m.taskBoardSort(c.Key("sort"))
			ui.Spacer(c).Grow(1)
			components.Muted(c.Key("total"), taskBoardResultCount(len(rows)))
			m.taskBoardScrollButtons(c, taskBoardWidth)
		})
	}
	columns := m.taskBoardColumns(rows)
	if m.taskSelection != "" {
		found := false
		for _, row := range rows {
			if m.objects[row].ID == m.taskSelection {
				found = true
				break
			}
		}
		if !found {
			m.taskSelection = ""
		}
	}
	ui.ScrollBoth(c.Key("scroll")).Grow(1).MinHeight(0).MinWidth(0).FillWidth().TrackScroll(&m.taskBoardScroll).Children(func() {
		ui.Row(c.Key("columns")).Width(taskBoardWidth).AlignItems(ui.Start).Gap(taskBoardColumnGap).Children(func() {
			for i, state := range taskBoardStates {
				ui.Column(c.Key(state)).Width(taskBoardColumnWidth).Shrink(0).Padding(8).Gap(8).
					Radius(8).Background(c.Theme().Background).Children(func() {
					ui.Row(c.Key("header")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						components.Heading(c.Key("state"), tr(workbenchStateLabel(state)))
						ui.Spacer(c).Grow(1)
						components.Muted(c.Key("count"), strconv.Itoa(len(columns[i])))
					})
					for _, row := range columns[i] {
						m.taskBoardCard(c.Key(m.objects[row].ID), row)
					}
				})
			}
		})
	})
}

func (m *mockup) taskBoardCard(c *ui.Context, index int) {
	task := m.objects[index]
	title, source := m.sourceText(task.Title), m.taskSourceDescription(task)
	projectView := m.usesProjectView()
	if projectView {
		repo := ""
		if scope := m.connectionByID(task.ConnectionID); scope != nil {
			repo = scope.Repository
		}
		source = taskListScopeLabelForIssue(task, repo, m.sourceText(m.connectionName(task.ConnectionID)))
	}
	priority, due := taskDisplayPriority(task), taskDueValue(task)
	label := title + " · " + source
	if priority != "" {
		label += " · " + tr("优先级") + " " + taskPriorityLabel(priority)
	}
	if due != "" {
		label += " · " + tr("截止日") + " " + tr(due)
	}
	selected := task.ID == m.taskSelection
	theme := c.Theme()
	card := ui.ButtonBase(c).Label(label).Tooltip(label).FillWidth().MinWidth(0).Padding(10).
		Radius(6).Border(1, theme.Border).Selected(selected).Justify(ui.Start)
	background := theme.Surface
	if selected {
		background = theme.Selection
	} else if card.Hovered() {
		background = theme.SurfaceHover
	}
	card.Background(background).Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Gap(4).Children(func() {
			if projectView {
				components.DataText(c.Key("source"), source).TextColor(theme.TextMuted).FillWidth().MinWidth(0)
				components.DataText(c.Key("title"), title).TextColor(theme.Text).FontWeight(600).FillWidth().MinWidth(0)
			} else {
				components.DataText(c.Key("title"), title).TextColor(theme.Text).FontWeight(600).SingleLine().Ellipsis("…").MinWidth(0)
				components.DataText(c.Key("source"), source).TextColor(theme.TextMuted).SingleLine().Ellipsis("…").MinWidth(0)
			}
			if priority != "" || due != "" {
				ui.Row(c.Key("fields")).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
					if priority != "" {
						components.Muted(c.Key("priority"), tr("优先级")+" "+taskPriorityLabel(priority))
					}
					if due != "" {
						components.Muted(c.Key("due"), tr(due))
					}
				})
			}
		})
	})
	if selected && m.restoreTaskFocus {
		card.Focus()
		m.restoreTaskFocus = false
		if m.layout.revealSelection {
			card.ScrollIntoView()
		}
		m.layout.revealSelection = false
	}
	if card.Clicked() {
		m.taskSelection = task.ID
		m.openFullTask(index)
		m.layout.revealSelection = false
		c.Invalidate()
	}
}

func taskBoardResultCount(count int) string {
	if count == 1 {
		return tr("共 1 项")
	}
	return fmt.Sprintf(tr("共 %d 项"), count)
}

func (m *mockup) taskBoardScrollButtons(c *ui.Context, width float32) {
	if m.layout.listWidth-24 >= width {
		return
	}
	step := float32(taskBoardColumnWidth + taskBoardColumnGap)
	scroll := &m.taskBoardScroll
	if components.IconButton(c.Key("left"), "chevron.left", tr("向左浏览看板"), scroll.X <= 0).Clicked() {
		scroll.X = max(0, scroll.X-step)
		c.Invalidate()
	}
	if components.IconButton(c.Key("right"), "chevron.right", tr("向右浏览看板"), scroll.MaxX > 0 && scroll.X >= scroll.MaxX).Clicked() {
		scroll.X = min(scroll.MaxX, scroll.X+step)
		c.Invalidate()
	}
}
