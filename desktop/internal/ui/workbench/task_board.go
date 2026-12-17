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
	ui.ScrollHorizontal(c.Key("scroll")).Grow(1).MinHeight(0).MinWidth(0).FillWidth().TrackScroll(&m.taskBoardScroll).Children(func() {
		ui.Row(c.Key("columns")).Width(taskBoardWidth).FillHeight().AlignItems(ui.Start).Gap(taskBoardColumnGap).Children(func() {
			for i, state := range taskBoardStates {
				components.BoardLane(c.Key(state)).Width(taskBoardColumnWidth).FillHeight().Shrink(0).Padding(8).Gap(8).Children(func() {
					ui.Row(c.Key("header")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						mark, ink := taskStateMark(c.Theme(), state)
						components.Symbol(c.Key("mark"), mark, ink).Size(13, 13)
						components.DataText(c.Key("state"), tr(workbenchStateLabel(state))).FontWeight(600)
						ui.Spacer(c).Grow(1)
						ui.Text(c.Key("count"), strconv.Itoa(len(columns[i]))).FontSize(12).Padding(2, 6).Radius(10).Background(c.Theme().Surface).TextColor(c.Theme().TextMuted)
					})
					components.ScrollPane(c.Key("cards"), nil, 8, func() {
						for _, row := range columns[i] {
							m.taskBoardCard(c.Key(m.objects[row].ID), row)
						}
					})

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
		Justify(ui.Start)
	secondary := components.BoardCard(c, card, selected)
	card.Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Gap(4).Children(func() {
			if projectView {
				m.viewCardSource(c.Key("source"), task, source, secondary)
				components.DataText(c.Key("title"), title).TextColor(theme.Text).FontWeight(600).FillWidth().MinWidth(0)
			} else {
				components.DataText(c.Key("title"), title).TextColor(theme.Text).FontWeight(600).SingleLine().Ellipsis("…").MinWidth(0)
				components.DataText(c.Key("source"), source).TextColor(secondary).SingleLine().Ellipsis("…").MinWidth(0)
			}
			if priority != "" || due != "" {
				ui.Row(c.Key("fields")).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
					if priority != "" {
						ui.Text(c.Key("priority"), tr("优先级")+" "+taskPriorityLabel(priority)).FontSize(12).TextColor(secondary)
					}
					if due != "" {
						ui.Text(c.Key("due"), tr(due)).FontSize(12).TextColor(secondary)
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

func taskStateMark(t *ui.Theme, state string) (string, ui.Color) {
	switch state {
	case "done":
		return "checkmark.circle.fill", t.Success
	case "in_progress":
		return "circle.lefthalf.filled", t.Accent
	case "cancelled":
		return "minus.circle", t.TextMuted
	case "unknown":
		return "questionmark.circle", t.TextMuted
	default:
		return "circle", t.TextMuted
	}
}

func (m *mockup) viewCardSource(c *ui.Context, task sourceObject, source string, ink ui.Color) {
	ui.Row(c).FillWidth().MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
		kind := task.Kind
		if scope := m.taskConnection(task); scope != nil {
			kind = scope.SourceKind
		}
		connectorLogo(c.Key("logo"), kind, 15)
		components.DataText(c.Key("name"), source).FontSize(12).TextColor(ink).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(source)
	})
}
