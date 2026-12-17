package workbench

import (
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

func (m *mockup) taskSyntaxButton(c *ui.Context) {
	if m.customQuery.path != "" && components.Action(c, tr("查询语法")).Shrink(0).Clicked() {
		m.setTaskSyntaxMode(true)
	}
}

func (m *mockup) setTaskSyntaxMode(enabled bool) {
	view := m.taskQueryDraft()
	if view == nil {
		view = &taskQueryView{Engine: "legacy-v1"}
	}
	if view.Engine == "legacy-v1" && enabled && view.List.Fields == nil {
		m.applyLegacyQueryDisplay(view, m.viewState())
	}
	view.SyntaxMode = enabled
	m.changeTaskQuery(*view)
	m.customQuery.slice = nil
	m.invalidateTaskQuery()
	m.searchExpanded, m.restoreTaskFocus, m.keyboard.focusSearch = false, false, true
}

func (m *mockup) taskSyntaxControls(c *ui.Context, view taskQueryView) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
		input := ui.TextArea(c.Key("input"), &view.QuerySyntax).Label(tr("任务查询")).
			Placeholder("is:issue repo:owner/repo").Description(m.customQuery.diagnostic).MinWidth(0).Grow(1).Height(48)
		if m.keyboard.focusSearch {
			input.Focus()
			m.keyboard.focusSearch = false
		}
		m.keyboard.editingText = input.Focused()
		if input.Changed() {
			m.customQuery.diagnostic = ""
			m.changeTaskQuery(view)
			m.ensureCustomQuery(view)
		}
		if components.Action(c.Key("text-search"), tr("文本搜索")).Shrink(0).Clicked() {
			m.setTaskSyntaxMode(false)
		}
	})
}

func (m *mockup) customQueryFeedback(c *ui.Context) {
	q := &m.customQuery
	if q.diagnostic != "" {
		components.StatusLabel(c.Key("diagnostic"), components.Status{Text: q.diagnostic, Icon: "exclamationmark.circle", Color: c.Theme().Warning})
	}
	if m.tasksPanel == tasksViewPanel && q.problem != "" {
		components.Muted(c.Key("config-problem"), q.problem)
	}
}
