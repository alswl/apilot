package workbench

import (
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

type tasksPanel string

const (
	tasksListPanel tasksPanel = "list"
	tasksViewPanel tasksPanel = "view"
)

type taskListSession struct {
	state    *taskViewState
	query    *taskQueryView
	browsing taskQueryBrowsing
}

type taskQueryOwner struct {
	panel tasksPanel
	view  string
}

func (m *mockup) taskQueryOwner() taskQueryOwner {
	if m.tasksPanel == tasksViewPanel {
		return taskQueryOwner{panel: tasksViewPanel, view: m.taskView}
	}
	return taskQueryOwner{panel: tasksListPanel}
}

func (m *mockup) taskPanelSelector(c *ui.Context) {
	selected := 0
	if m.tasksPanel == tasksViewPanel {
		selected = 1
	}
	if components.SegmentedChoice(c, tr("任务"), []string{tr("列表"), tr("视图")}, &selected) {
		m.selectTasksPanel([...]tasksPanel{tasksListPanel, tasksViewPanel}[selected])
		c.Invalidate()
	}
}

func (m *mockup) taskPanelSidebar(c *ui.Context) {
	theme := c.Theme()
	panels := [...]struct {
		id    tasksPanel
		label string
	}{
		{tasksListPanel, tr("列表")},
		{tasksViewPanel, tr("视图")},
	}
	for _, panel := range panels {
		selected := m.page == tasksPage && m.tasksPanel == panel.id
		entry := ui.ButtonBase(c.Key(string(panel.id))).Label(panel.label).
			FillWidth().Height(30).Radius(6).Justify(ui.Start).Padding(8).Selected(selected)
		if selected {
			entry.Background(theme.Selection)
		} else if entry.Hovered() {
			entry.Background(theme.SurfaceHover)
		}
		entry.Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(16)
				label := components.DataText(c, panel.label).TextColor(theme.Text)
				if selected {
					label.FontWeight(600)
				}
			})
		})
		if entry.Clicked() {
			if m.page != tasksPage {
				m.navigate(tasksPage)
			}
			m.selectTasksPanel(panel.id)
			c.Invalidate()
		}
	}
}

func (m *mockup) selectTasksPanel(panel tasksPanel) {
	if panel == m.tasksPanel {
		return
	}
	if m.tasksPanel == tasksViewPanel {
		m.rememberTaskView()
	} else {
		m.taskList.leave()
		state := m.viewState()
		m.taskListSession.state = &state
		m.taskListSession.browsing = m.taskBrowsing()
	}
	m.tasksPanel = panel
	if panel == tasksViewPanel {
		m.restoreSelectedTaskView()
	} else {
		state := defaultTaskViewState("")
		if m.taskListSession.state != nil {
			state = *m.taskListSession.state
		}
		m.restoreTaskPanel(state, m.taskListSession.browsing)
	}
	m.rememberLocation()
}

func (m *mockup) restoreTaskPanel(state taskViewState, browsing taskQueryBrowsing) {
	m.closeInspector()
	m.closeTaskControls()
	m.restoreView(state)
	m.customQuery.slice, m.customQuery.page = browsing.slice, browsing.page
	m.taskSelection, m.pageScroll[tasksPage], m.taskBoardScroll = browsing.selected, browsing.scroll, browsing.board
	m.layout.revealSelection = false
	m.invalidateTaskQuery()
}

func (m *mockup) closeTaskControls() {
	q := &m.customQuery
	q.viewOpen, q.expressionOpen, q.conditionOpen, q.fieldsOpen, q.lookupOpen = false, false, false, false, false
	q.field, q.fieldDelete, q.dialog = nil, false, ""
	q.lookupProblem, q.fieldProblem = "", ""
	q.returnFocus, q.selectPageEdge = "", 0
	m.taskDisplayOpen, m.saveTaskViewOpen, m.searchExpanded = false, false, false
	m.keyboard.editingText, m.keyboard.focusSearch = false, false
}

func (m *mockup) persistedTaskView() string {
	if m.hasTaskView(m.taskView) {
		return m.taskView
	}
	// A conversion preview has no saved identity yet.
	if m.hasTaskView(m.lastTaskView) {
		return m.lastTaskView
	}
	return ""
}
