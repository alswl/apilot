package workbench

import (
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

const mockReleaseBoardID = "mock-release-board"

func (m *mockup) enableMockProjectView() {
	m.mockProjectView = true
	state := defaultTaskViewState("")
	state.Board = true
	m.savedTaskViews = append(m.savedTaskViews, savedTaskView{ID: mockReleaseBoardID, Name: "Release board", State: state})
	m.taskView = mockReleaseBoardID
}

func (m *mockup) useMockProjectView() bool {
	return m.mockProjectView && m.tasksPanel == tasksViewPanel
}

func (m *mockup) mockProjectBoardState(task sourceObject) string {
	if task.NativeFields["state_reason"] == "not_planned" || task.NativeFields["status"] == "不计划处理" {
		return "cancelled"
	}
	if taskClosed(task) {
		return "done"
	}
	switch task.NativeFields["status"] {
	case "进行中":
		return "in_progress"
	case "待处理", "开放":
		return "open"
	}
	if task.NativeFields["state"] == "open" || task.NativeFields["checkbox"] == " " {
		return "open"
	}
	return "unknown"
}

func (m *mockup) usesProjectView() bool {
	return m.tasksPanel == tasksViewPanel && (m.hosted || m.mockProjectView)
}

func (m *mockup) projectViewControls(c *ui.Context) {
	ui.Row(c.Key("tabs")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
		if m.layout.sidebarHidden {
			m.taskPanelSelector(c.Key("task-panel"))
		}
		ui.Column(c.Key("view-list")).Grow(1).MinWidth(0).Children(func() {
			m.taskViewStrip(c.Key("views"))
		})
		if components.SoftButton(c.Key("new-view"), "plus", tr("新视图"), false).Shrink(0).Clicked() {
			if m.customQuery.path != "" {
				m.queryTabAction("new")
			} else {
				m.openSaveTaskView()
			}
		}
	})
	if view := m.activeTaskQuery(); view != nil {
		m.customQueryControls(c.Key("query-controls"), *view)
		return
	}
	ui.Row(c.Key("query")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
		input := ui.SearchField(c.Key("search"), &m.search).Label(tr("搜索任务")).Placeholder(tr("搜索任务")).Grow(1).MinWidth(54)
		if m.keyboard.focusSearch {
			input.Focus()
			m.keyboard.focusSearch = false
		}
		m.keyboard.editingText = input.Focused()
		components.DataText(c.Key("count"), taskBoardResultCount(len(m.taskRows()))).TextColor(c.Theme().TextMuted).Shrink(0)
		if m.taskBoard {
			m.taskBoardScrollButtons(c.Key("board-scroll"), taskBoardWidth)
		}
		settings := components.SoftButton(c.Key("settings"), "slider.horizontal.3", tr("视图设置"), m.taskDisplayOpen).Shrink(0)
		if settings.Clicked() {
			m.taskDisplayOpen = !m.taskDisplayOpen
		}
		m.taskControlsPopover(c.Key("settings-popover"), settings, &m.taskDisplayOpen, func() {
			m.taskLayoutControl(c.Key("layout"))
			ui.Row(c.Key("sort")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Muted(c.Key("label"), tr("排序"))
				m.taskBoardSort(c.Key("controls"))
			})
			if !m.taskBoard {
				m.taskDisplayOptions(c.Key("group"))
			}
			m.taskFilterSelects(c.Key("status"))
			m.sourceLogoFilters(c.Key("source"))
			dirty := m.taskViewChanged() || m.customQueryChanged()
			ui.Row(c.Key("draft")).Gap(8).Children(func() {
				if ui.Button(c.Key("save"), tr("保存视图")).Disabled(!dirty).Clicked() {
					m.taskDisplayOpen = false
					m.saveCurrentTaskView()
				}
				if ui.Button(c.Key("discard"), tr("还原草稿")).Disabled(!dirty).Clicked() {
					m.discardTaskView()
				}
			})
			if m.customQuery.path != "" {
				m.taskSyntaxButton(c.Key("syntax-mode"))
				m.savedViewActions(c.Key("view-actions"))
			}
			m.searchHelp(c.Key("search-help"))
		})
	})
	m.activeTaskFilters(c.Key("active-filters"), true)
	if m.customQuery.problem != "" {
		components.Muted(c.Key("config-problem"), m.customQuery.problem)
	}
	if m.taskViewSaveError && !m.saveTaskViewOpen {
		components.Muted(c.Key("save-error"), tr("无法保存视图"))
	}
}
