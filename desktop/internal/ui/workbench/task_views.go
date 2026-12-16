package workbench

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

type taskViewState struct {
	Query, Status, Source, Grouping string
	SourceID                        string `json:"source_id,omitempty"`
	Sort                            ui.SortOrder
	Columns                         map[string]bool
	TableLayout                     ui.TableLayout
	WatchOnly                       bool
	Page, PageSize                  int
	PageSizeOverride                int
	Board                           bool `json:"board,omitempty"`
}

type savedTaskView struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	State taskViewState  `json:"state"`
	Query *taskQueryView `json:"query,omitempty"`
}

func (m *mockup) viewState() taskViewState {
	source, sourceID := m.taskViewSource()
	return taskViewState{Query: m.search, Status: m.statusFilter, Source: source, SourceID: sourceID, Grouping: m.taskGrouping, Sort: m.taskSort, Columns: maps.Clone(m.taskColumnsHidden), TableLayout: cloneTaskTableLayout(m.taskTable.Columns), WatchOnly: m.taskWatchOnly, Page: m.taskPageIndex, PageSize: m.taskPageSize, PageSizeOverride: m.taskPageSizeOverride, Board: m.taskBoard}
}

func (m *mockup) restoreView(state taskViewState) {
	m.search, m.statusFilter, m.sourceFilter, m.taskGrouping = state.Query, state.Status, m.resolveTaskViewSource(state.Source, state.SourceID), state.Grouping
	m.sourceFilterID = state.SourceID
	m.taskWatchOnly = state.WatchOnly
	m.taskBoard = state.Board && m.unifiedTasks()
	m.taskBoardScroll = ui.ScrollState{}
	m.taskSort, m.taskColumnsHidden = state.Sort, maps.Clone(state.Columns)
	m.taskTable.Columns = cloneTaskTableLayout(state.TableLayout)
	m.taskPageIndex, m.taskPageSize = state.Page, state.PageSize
	m.taskPageSizeOverride = state.PageSizeOverride
	if m.taskPageSize == 0 {
		m.taskPageSize = defaultTaskPageSize
	}
	m.taskPageCriteria = m.paginationCriteria()
	m.pageScroll[tasksPage].ScrollTo(0, 0, ui.Animation{})
}

const unavailableTaskSourceID = "\x00source-id:"
const unavailableTaskSourceName = "\x00source-name:"

func (m *mockup) taskViewSource() (string, string) {
	if id, ok := strings.CutPrefix(m.sourceFilter, unavailableTaskSourceID); ok {
		return "", id
	}
	if name, ok := strings.CutPrefix(m.sourceFilter, unavailableTaskSourceName); ok {
		return name, ""
	}
	if m.sourceFilter == "" || m.sourceFilter == "全部来源" {
		return m.sourceFilter, ""
	}
	if m.sourceFilterID != "" {
		if conn := m.connectionByID(m.sourceFilterID); conn != nil && conn.Name == m.sourceFilter {
			return m.sourceFilter, m.sourceFilterID
		}
	}
	var id string
	for _, conn := range m.connectionsData {
		if conn.Name != m.sourceFilter {
			continue
		}
		if id != "" {
			return m.sourceFilter, ""
		}
		id = conn.ID
	}
	return m.sourceFilter, id
}

func (m *mockup) matchesTaskSource(connectionID string) bool {
	if m.sourceFilter == "全部来源" {
		return true
	}
	if m.sourceFilterID != "" {
		if conn := m.connectionByID(m.sourceFilterID); conn != nil && conn.Name == m.sourceFilter {
			return connectionID == m.sourceFilterID
		}
		return false
	}
	return m.sourceFilter == m.connectionName(connectionID)
}

func (m *mockup) resolveTaskViewSource(name, id string) string {
	if id != "" {
		if conn := m.connectionByID(id); conn != nil {
			return conn.Name
		}
		return unavailableTaskSourceID + id
	}
	if name == "" || name == "全部来源" {
		return name
	}
	count := 0
	for _, conn := range m.connectionsData {
		if conn.Name == name {
			count++
		}
	}
	if count == 1 {
		return name
	}
	return unavailableTaskSourceName + name
}

func (m *mockup) taskSourceUnavailable() bool {
	return strings.HasPrefix(m.sourceFilter, unavailableTaskSourceID) || strings.HasPrefix(m.sourceFilter, unavailableTaskSourceName)
}

func cloneTaskTableLayout(layout ui.TableLayout) ui.TableLayout {
	return ui.TableLayout{Order: slices.Clone(layout.Order), Widths: maps.Clone(layout.Widths)}
}

func defaultTaskViewState(id string) taskViewState {
	state := taskViewState{WatchOnly: id == "watching", Columns: map[string]bool{"priority": true, "labels": true, "assignee": true}, Status: "全部状态", Source: "全部来源", Grouping: "不分组", Sort: ui.SortOrder{Column: "title"}}
	switch id {
	case "in-progress":
		state.Status = "进行中"
	case "pending":
		state.Status = "待处理"
	}
	return state
}

func (m *mockup) taskViewBaseline() taskViewState {
	if m.tasksPanel == tasksListPanel {
		return defaultTaskViewState("")
	}
	return m.savedTaskViewState(m.taskView)
}

func (m *mockup) savedTaskViewState(id string) taskViewState {
	if saved := m.savedTaskView(id); saved != nil {
		return saved.State
	}
	return defaultTaskViewState(id)
}

func (m *mockup) taskViewChanged() bool {
	return taskViewStateChanged(m.viewState(), m.taskViewBaseline())
}

func taskViewStateChanged(current, baseline taskViewState) bool {
	sourceChanged := current.SourceID != baseline.SourceID || (current.SourceID == "" && current.Source != baseline.Source)
	return current.Query != baseline.Query || current.Status != baseline.Status || sourceChanged ||
		current.Grouping != baseline.Grouping || current.Sort != baseline.Sort || current.WatchOnly != baseline.WatchOnly ||
		current.Board != baseline.Board || current.PageSizeOverride != baseline.PageSizeOverride || !maps.Equal(current.Columns, baseline.Columns) ||
		!slices.Equal(current.TableLayout.Order, baseline.TableLayout.Order) || !maps.Equal(current.TableLayout.Widths, baseline.TableLayout.Widths)
}

func (m *mockup) taskViewDirty(id string) bool {
	if id == m.taskView && m.tasksPanel == tasksViewPanel {
		return m.taskViewChanged() || m.customQueryChanged()
	}
	state, hasState := m.taskViewDrafts[id]
	query, hasQuery := m.customQuery.drafts[id]
	return hasState && taskViewStateChanged(state, m.savedTaskViewState(id)) ||
		hasQuery && taskQueryChanged(&query, m.savedTaskView(id))
}

func (m *mockup) rememberTaskView() {
	m.taskViewDrafts[m.taskView] = m.viewState()
	if m.customQuery.browsing == nil {
		m.customQuery.browsing = make(map[string]taskQueryBrowsing)
	}
	m.customQuery.browsing[m.taskView] = m.taskBrowsing()
}

func (m *mockup) restoreSelectedTaskView() {
	state, ok := m.taskViewDrafts[m.taskView]
	if !ok {
		state = m.savedTaskViewState(m.taskView)
	}
	m.restoreTaskPanel(state, m.customQuery.browsing[m.taskView])
	m.customQuery.revealTab = true
}

func (m *mockup) selectTaskView(id string) {
	if m.tasksPanel == tasksListPanel {
		m.lastTaskView = m.persistedTaskView()
		m.taskView = id
		m.selectTasksPanel(tasksViewPanel)
		return
	}
	if m.taskView != id {
		m.rememberTaskView()
		m.switchTaskView(id)
	}
}

// switchTaskView is also used after deletion, when the outgoing view must not be remembered.
func (m *mockup) switchTaskView(id string) {
	m.lastTaskView = m.persistedTaskView()
	m.taskView = id
	m.restoreSelectedTaskView()
	m.rememberLocation()
}

func (m *mockup) clearTaskViewDraft(id string) {
	delete(m.taskViewDrafts, id)
	delete(m.customQuery.drafts, id)
}

func (m *mockup) clearTaskViewSession(id string) {
	m.clearTaskViewDraft(id)
	delete(m.customQuery.browsing, id)
	delete(m.customQuery.effective, taskQueryOwner{panel: tasksViewPanel, view: id})
}

func (m *mockup) discardTaskView() {
	m.clearTaskViewSession(m.taskView)
	m.restoreSelectedTaskView()
	m.taskViewSaveError = false
	if !m.customQuery.configConflict {
		m.customQuery.problem = ""
	}
}

func (m *mockup) removeTaskViewSession(id string) {
	m.clearTaskViewSession(id)
	delete(m.customQuery.conversion, id)
	m.switchTaskView("")
}

func (m *mockup) taskViewBar(c *ui.Context) {
	showPanelSelector := !(m.hosted || m.mockTaskPanelNavigation) || m.layout.sidebarHidden
	if !showPanelSelector && m.tasksPanel != tasksViewPanel {
		return
	}
	compact := m.compactTaskList()
	narrow := m.customQuery.path != "" && m.layout.listWidth > 0 && m.layout.listWidth < 620
	ui.Row(c.Key("navigation")).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(8).Children(func() {
		if showPanelSelector {
			m.taskPanelSelector(c.Key("task-panel"))
		}
		if m.tasksPanel == tasksViewPanel {
			ui.Column(c.Key("view-list")).Grow(1).MinWidth(0).Children(func() {
				m.taskViewStrip(c.Key("views"))
			})
			if !narrow {
				m.taskViewActions(c.Key("actions"), compact)
			}
		}
	})
	if m.tasksPanel != tasksViewPanel {
		return
	}
	if narrow {
		ui.Row(c.Key("actions")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Spacer(c).Grow(1)
			m.taskViewActions(c, compact)
		})
	}
	if m.activeTaskQuery() == nil && m.customQuery.problem != "" {
		components.Muted(c.Key("config-problem"), m.customQuery.problem)
	}
	if m.taskViewSaveError && !m.saveTaskViewOpen {
		components.Muted(c.Key("save-error"), tr("无法保存视图"))
	}
	ui.Divider(c)
	if m.activeTaskQuery() == nil && !m.taskBoard && m.taskDisplayOpen && !compact {
		m.taskDisplayOptions(c.Key("display-options"))
	}
}

func (m *mockup) taskViewStrip(c *ui.Context) {
	items := []components.ViewItem{{ID: "all", Title: tr("全部任务")}, {ID: "in-progress", Title: tr("处理中")}, {ID: "pending", Title: tr("待处理")}, {ID: "watching", Title: tr("关注中")}}
	for _, saved := range m.savedTaskViews {
		items = append(items, components.ViewItem{ID: saved.ID, Title: saved.Name})
	}
	if m.usesProjectView() {
		items = append(slices.Clone(items[4:]), items[:4]...)
	}
	for i := range items {
		id := items[i].ID
		if id == "all" {
			id = ""
		}
		if m.taskViewDirty(id) {
			items[i].Title += " •"
			items[i].Label = items[i].Title + " " + tr("未保存")
		}
	}
	for _, id := range slices.Sorted(maps.Keys(m.customQuery.conversion)) {
		items = append(items, components.ViewItem{ID: id, Title: m.customQuery.conversion[id].view.Name + " •", Label: m.customQuery.conversion[id].view.Name + " " + tr("未保存")})
	}
	current := m.taskView
	if current == "" {
		current = "all"
	}
	chosen := components.ScrollableViewStrip(c.Key("views"), items, current, m.customQuery.revealTab)
	m.customQuery.revealTab = false
	if chosen != "" {
		if chosen == "all" {
			chosen = ""
		}
		m.selectTaskView(chosen)
	}
}

func (m *mockup) taskViewActions(c *ui.Context, compact bool) {
	if m.unifiedTasks() {
		m.taskLayoutControl(c.Key("layout"))
	}
	m.queryTabButtons(c.Key("query-actions"))
	if m.activeTaskQuery() != nil {
		return
	}
	if !m.taskBoard {
		display := components.IconToggle(c.Key("display"), "slider.horizontal.3", tr("显示选项"), m.taskDisplayOpen)
		if display.Clicked() {
			m.taskDisplayOpen = !m.taskDisplayOpen
		}
		if compact {
			m.taskControlsPopover(c.Key("display-panel"), display, &m.taskDisplayOpen, func() {
				m.taskDisplayOptions(c.Key("display-options"))
			})
		}
	}
	if m.customQuery.path != "" {
		return
	}
	label := "保存视图"
	current := m.currentSavedView()
	if current != nil {
		label = "更新视图"
	}
	save := ui.SplitButton(c.Key("save"), "")
	changed := m.taskViewChanged()
	save.Group.Disabled(!changed)
	save.Button.Label(tr(label)).Tooltip(tr(label)).Children(func() {
		color := c.Theme().TextMuted
		if changed {
			color = c.Theme().Text
		}
		components.Symbol(c, "bookmark", color)
	})
	save.Arrow.Label(tr("视图保存选项")).Menu(func(menu *ui.Menu) {
		if menu.Item(tr("更新视图")).Disabled(current == nil || !changed).Chosen() {
			m.saveCurrentTaskView()
		}
		if menu.Item(tr("另存为新视图…")).Disabled(!changed).Chosen() {
			m.openSaveTaskView()
		}
		if menu.Item(tr("还原草稿")).Disabled(!changed).Chosen() {
			m.discardTaskView()
		}
	})
	if shortcut := m.keyboard.display("view.save"); shortcut != "" {
		save.Button.Tooltip(tr(label) + " · " + shortcut)
	}
	if save.Button.Clicked() {
		m.saveCurrentTaskView()
	}
}

func (m *mockup) taskDisplayOptions(c *ui.Context) {
	localizedSelect(c.Key("group"), &m.taskGrouping, []string{"不分组", "按状态分组", "按来源分组"}, 132)
}

func (m *mockup) taskColumnMenu(menu *ui.Menu, _ int) {
	for _, column := range taskColumns {
		if !m.taskColumnAvailable(column.ID) {
			continue
		}
		locked := column.ID == "title"
		shown := m.taskColumnVisible(column.ID)
		if menu.Item(tr(column.Title)).Checked(shown).Disabled(locked).Chosen() && !locked {
			if m.taskColumnsHidden == nil {
				m.taskColumnsHidden = make(map[string]bool)
			}
			_, explicitlySaved := m.taskViewBaseline().Columns[column.ID]
			if !explicitlySaved && shown != m.defaultTaskColumnVisible(column.ID) {
				delete(m.taskColumnsHidden, column.ID)
			} else {
				m.taskColumnsHidden[column.ID] = shown
			}
		}
	}
}

func (m *mockup) currentSavedView() *savedTaskView {
	if m.tasksPanel == tasksListPanel {
		return nil
	}
	return m.savedTaskView(m.taskView)
}

func (m *mockup) savedTaskView(id string) *savedTaskView {
	for i := range m.savedTaskViews {
		if m.savedTaskViews[i].ID == id {
			return &m.savedTaskViews[i]
		}
	}
	return nil
}

func (m *mockup) saveCurrentTaskView() {
	if m.tasksPanel != tasksViewPanel || m.customQuery.configConflict {
		return
	}
	if m.activeTaskQuery() != nil {
		m.saveCustomQuery()
		return
	}
	if !m.taskViewChanged() && !m.customQueryChanged() {
		return
	}
	current := m.currentSavedView()
	if current == nil {
		m.openSaveTaskView()
		return
	}
	view := *current
	view.Query = m.taskQueryDraft()
	view.State = m.viewState()
	view.State.Page = 0
	err := m.saveNamedTaskView(view)
	m.finishTaskViewSave(err)
	if err == nil {
		m.clearTaskViewDraft(view.ID)
	}
}

func (m *mockup) finishTaskViewSave(err error) {
	m.taskViewSaveError = err != nil
	if m.customQuery.path != "" {
		m.setTaskQueryProblem(err)
	}
}

func (m *mockup) openSaveTaskView() {
	if m.tasksPanel != tasksViewPanel {
		return
	}
	if view := m.activeTaskQuery(); view != nil {
		if !m.customQuery.valid || m.customQuery.configConflict {
			return
		}
	} else if !m.useMockProjectView() && !m.taskViewChanged() && !m.customQueryChanged() {
		return
	}
	m.saveTaskViewOpen, m.taskViewName, m.taskViewSaveError = true, "", false
}

func (m *mockup) savedTaskViewDialog(c *ui.Context) {
	ui.Modal(c, &m.saveTaskViewOpen, func() {
		ui.Column(c).Width(380).Gap(12).Children(func() {
			components.Title(c, tr("保存视图"))
			input := ui.TextInput(c.Key("name"), &m.taskViewName).Label(tr("视图名称")).Placeholder(tr("视图名称")).AutoFocus()
			name := strings.TrimSpace(m.taskViewName)
			query := m.taskQueryDraft()
			canSave := name != "" && !m.customQuery.configConflict
			if query != nil && query.usesCore() {
				canSave = canSave && m.customQuery.valid && m.customQuery.result != nil
			}
			if (input.Submitted() || ui.PrimaryButton(c.Key("save"), tr("保存")).Disabled(!canSave).Clicked()) && canSave {
				if query != nil && query.usesCore() {
					query.Dependencies = slices.Clone(m.customQuery.result.FieldDependencies)
				}
				state := m.viewState()
				state.Page = 0
				saved := savedTaskView{ID: common.ID(), Name: name, State: state, Query: query}
				err := m.saveNamedTaskView(saved)
				m.finishTaskViewSave(err)
				if err != nil {
					return
				}
				m.selectTaskView(saved.ID)
				m.saveTaskViewOpen = false
			}
			if m.taskViewSaveError {
				components.Muted(c.Key("error"), tr("无法保存视图"))
			}
		})
	})
}

func (m *mockup) taskGroup(object sourceObject) string {
	switch m.taskGrouping {
	case "按状态分组":
		return m.taskStateLabel(object)
	case "按来源分组":
		return m.connectionName(object.ConnectionID)
	default:
		return ""
	}
}

func (m *mockup) taskColumnAvailable(id string) bool {
	switch id {
	case "file", "path", "section":
		_, sourceID := m.taskViewSource()
		if m.usesTaskListDiscovery() {
			sourceID = m.taskList.sourceID
		}
		source := m.connectionByID(sourceID)
		return source != nil && source.SourceKind == obsidianTasks
	default:
		return true
	}
}

func (m *mockup) effectiveLegacyTaskSort() ui.SortOrder {
	if !m.taskColumnAvailable(m.taskSort.Column) {
		return ui.SortOrder{Column: "title"}
	}
	return m.taskSort
}

func (m *mockup) taskColumnVisible(id string) bool {
	if !m.taskColumnAvailable(id) {
		return false
	}
	if hidden, chosen := m.taskColumnsHidden[id]; chosen {
		return !hidden
	}
	return m.defaultTaskColumnVisible(id)
}

func (m *mockup) defaultTaskColumnVisible(id string) bool {
	if m.usesTaskListDiscovery() && id == "assignee" {
		return m.layout.listWidth >= 520 || m.taskSort.Column == id
	}
	if id == "path" || id == "section" || (id == "file" && m.connectorDesktop()) {
		return false
	}
	return m.layoutShowsTaskColumn(id)
}

func (m *mockup) visibleColumns() ([]ui.TableColumn, []int) {
	var columns []ui.TableColumn
	var indexes []int
	for i, column := range taskColumns {
		if !m.taskColumnVisible(column.ID) {
			continue
		}
		column.Title = tr(column.Title)
		if englishUI.Load() {
			if width := map[string]float32{"status": 134, "priority": 76, "source": 70, "due": 112}[column.ID]; width != 0 {
				column.Width = width
			}
		}
		if m.usesProjectView() {
			switch column.ID {
			case "status":
				column.Width = max(column.Width, 116)
			case "due":
				column.Width = max(column.Width, 132)
			case "source":
				if m.layout.listWidth >= 800 {
					column.Width = 190
				}
			}
		}
		if m.usesTaskListDiscovery() && column.ID == "source" {
			column.Width = 136
		}
		columns, indexes = append(columns, column), append(indexes, i)
	}
	return columns, indexes
}

func cellsAt(values []string, indexes []int) []string {
	cells := make([]string, 0, len(indexes))
	for _, i := range indexes {
		cells = append(cells, values[i])
	}
	return cells
}

func (m *mockup) taskTables(c *ui.Context, rows []int) {
	columns, indexes := m.visibleColumns()
	discovery := m.usesTaskListDiscovery()
	var groups []components.TableGroup
	for _, index := range rows {
		o := m.objects[index]
		name := m.taskGroup(o)
		if discovery {
			name = ""
		}
		if len(groups) == 0 || groups[len(groups)-1].ID != name {
			groups = append(groups, components.TableGroup{ID: name, Title: tr(name)})
		}
		group := &groups[len(groups)-1]
		icons := make([]string, len(taskColumns))
		if o.NativeFields["due"] != "" {
			icons[4] = "calendar"
		}
		group.Rows = append(group.Rows, components.TableRow{
			ID: o.ID, Title: m.taskListTitle(o), Cells: cellsAt(m.taskValues(o), indexes), Icons: cellsAt(icons, indexes),
			Leading: func(c *ui.Context) { m.taskStatusCheckbox(c, o) },
			RenderCell: func(c *ui.Context, column string) bool {
				if m.usesProjectView() {
					switch column {
					case "source":
						if m.layout.listWidth >= 800 {
							source := taskListScopeLabelForIssue(o, "", m.sourceText(m.connectionName(o.ConnectionID)))
							m.viewCardSource(c, o, source, c.Theme().Text)
							return true
						}
					case "title":
						components.DataText(c, m.taskListTitle(o)).FontWeight(600).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(m.taskListTitle(o))
						return true
					case "labels":
						labels := taskLabelValues(o)
						if len(labels) > 0 {
							components.CategoryTag(c.Key("tag"), labels[0], labels[0]).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(strings.Join(labels, ", "))
							if len(labels) > 1 {
								ui.Text(c.Key("more"), "+"+strconv.Itoa(len(labels)-1)).FontSize(12).Shrink(0).Tooltip(strings.Join(labels[1:], ", "))
							}
							return true
						}
					case "status":
						mark, ink := taskStateMark(c.Theme(), o.State)
						if o.State == "" {
							mark, ink = taskStateMark(c.Theme(), m.mockProjectBoardState(o))
						}
						label := m.taskStateLabel(o)
						if label == tr("等待验收") {
							mark, ink = "clock.fill", c.Theme().Warning
						}
						components.Symbol(c.Key("mark"), mark, ink).Size(13, 13)
						components.DataText(c.Key("text"), label).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(label)
						return true
					}
				}
				if column != "source" || discovery {
					return false
				}
				kind := o.Kind
				if conn := m.taskConnection(o); conn != nil {
					kind = conn.SourceKind
				}
				label := m.taskSourceDescription(o)
				ui.Box(c).Label(label).Tooltip(label).Children(func() {
					connectorLogo(c, kind, 16)
				})
				return true
			},
			Menu: func(menu *ui.Menu) {
				if menu.Item(tr("打开完整任务")).Chosen() {
					m.openFullTask(index)
				}
				menu.Separator()
				m.taskStateMenu(o, menu)
			},
		})
	}
	if len(groups) == 0 {
		groups = []components.TableGroup{{}}
	}
	sortOrder := m.effectiveLegacyTaskSort()
	if discovery {
		sortOrder = m.nativeTaskListSort()
		if result := m.taskListResult(); result != nil && result.SortOverride == "updated-desc" {
			sortOrder = ui.SortOrder{Column: "updated", Descending: true}
		}
	}
	shownSort := sortOrder
	m.taskTable.Sort = &sortOrder
	m.taskTable.HeaderMenu = m.taskColumnMenu
	result := components.GroupedTables(c, &m.taskTable, m.taskGroupTables, columns, groups, m.taskSelection, len(rows) > 0 && m.restoreTaskFocus, m.layout.revealSelection)
	if sortOrder != shownSort {
		m.taskSort = sortOrder
	}
	m.layout.revealSelection = false
	if m.unifiedTasks() && result.SelectedID != "" && result.SelectedID != m.taskSelection {
		m.closeInspector()
	}
	m.taskSelection = result.SelectedID
	if result.Focused {
		m.restoreTaskFocus = false
	}
	if result.ActivatedID != "" {
		index := slices.IndexFunc(m.objects, func(o sourceObject) bool { return o.ID == result.ActivatedID })
		if index >= 0 {
			m.openFullTask(index)
		}
	}
	if discovery && sortOrder != shownSort {
		m.updateTaskListInput(m.taskListInput())
		c.Invalidate()
	}
}
