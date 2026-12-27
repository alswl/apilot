package workbench

import (
	"fmt"
	"slices"

	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

type taskReturnPoint struct {
	taskID, selection, viewID                      string
	view                                           taskViewState
	queryPage                                      int
	querySlice                                     *string
	listX, listY, detailX, detailY, boardX, boardY float32
}

func (m *mockup) followRelatedTask(index int) {
	origin := m.currentTaskIndex()
	if origin < 0 || origin == index {
		return
	}
	list := &m.pageScroll[tasksPage]
	detail := &m.assistantThreadFor(origin).scroll
	m.taskBackStack = append(m.taskBackStack, taskReturnPoint{
		taskID: m.objects[origin].ID, selection: m.taskSelection, viewID: m.taskView, view: m.viewState(),
		queryPage: m.customQuery.page, querySlice: m.customQuery.slice,
		listX: list.X, listY: list.Y, detailX: detail.X, detailY: detail.Y,
		boardX: m.taskBoardScroll.X, boardY: m.taskBoardScroll.Y,
	})
	m.showTaskDetail(index)
}

func (m *mockup) returnToRelatedSource() {
	for len(m.taskBackStack) > 0 {
		last := len(m.taskBackStack) - 1
		point := m.taskBackStack[last]
		m.taskBackStack = m.taskBackStack[:last]
		index := slices.IndexFunc(m.objects, func(item sourceObject) bool { return item.ID == point.taskID })
		if index < 0 {
			continue
		}
		m.taskView = point.viewID
		m.restoreView(point.view)
		m.customQuery.page, m.customQuery.slice = point.queryPage, point.querySlice
		m.showTaskDetail(index)
		m.taskPageIndex, m.taskSelection = point.view.Page, point.selection
		m.layout.revealSelection = false
		m.pageScroll[tasksPage] = ui.ScrollState{X: point.listX, Y: point.listY}
		m.taskBoardScroll = ui.ScrollState{X: point.boardX, Y: point.boardY}
		m.assistantThreadFor(index).scroll = ui.ScrollState{X: point.detailX, Y: point.detailY}
		return
	}
}

func (m *mockup) taskBackLink(c *ui.Context) {
	if len(m.taskBackStack) == 0 {
		return
	}
	point := m.taskBackStack[len(m.taskBackStack)-1]
	index := slices.IndexFunc(m.objects, func(item sourceObject) bool { return item.ID == point.taskID })
	if index < 0 {
		return
	}
	label := fmt.Sprintf(tr("返回 %s"), m.sourceText(m.objects[index].Title))
	link := ui.ButtonBase(c).Label(label).Tooltip(label).MinWidth(0).MinHeight(26).Justify(ui.Start)
	link.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			components.Symbol(c, "chevron.left", c.Theme().Accent)
			components.DataText(c, label).TextColor(c.Theme().Accent).SingleLine().Ellipsis("…").MinWidth(0)
		})
	})
	if link.Clicked() {
		m.returnRelatedPending = true
		c.Invalidate()
	}
}

// leaveTaskDetail returns to the list and restores its previous visibility.
func (m *mockup) leaveTaskDetail() {
	m.layout.detailExpanded, m.layout.focusDetail = false, false
	if m.layout.detailReturnHidden {
		m.layout.detailHidden = true
	}
	m.closeInspector()
}

func (m *mockup) showTaskList() {
	m.leaveTaskDetail()
	if m.unifiedTasks() {
		m.layout.detailHidden = true
		m.layout.revealSelection = false
	}
}

func (m *mockup) escapeTaskDetail() {
	switch {
	case m.editingDue:
		m.editingDue = false
	case len(m.taskBackStack) > 0:
		m.returnRelatedPending = true
	case m.layout.singleTaskPane:
		if m.activeTaskQuery() != nil {
			m.showTaskList()
		} else {
			m.leaveTaskDetail()
		}
	case (m.taskBoard || m.usesTaskListDiscovery()) && m.layout.detailExpanded:
		m.leaveTaskDetail()
	case m.layout.detailExpanded:
		m.layout.detailExpanded = false
		m.layout.focusDetail = true
	case m.unifiedTasks() && m.activeTaskQuery() != nil:
		m.showTaskList()
	default:
		m.leaveTaskDetail()
	}
}

func (m *mockup) returnTaskTitle() string {
	if len(m.taskBackStack) != 0 {
		id := m.taskBackStack[len(m.taskBackStack)-1].taskID
		if index := slices.IndexFunc(m.objects, func(task sourceObject) bool { return task.ID == id }); index >= 0 {
			return m.sourceText(m.objects[index].Title)
		}
	}
	return tr("任务")
}
