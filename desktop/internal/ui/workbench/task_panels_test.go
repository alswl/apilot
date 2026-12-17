package workbench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

func TestTasksPanelsRestoreListQuerySortAndPage(t *testing.T) {
	previousLanguage := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	m := openLocationTestWorkspace(t.TempDir()).model
	m.layout.detailHidden = true
	for i := range 30 {
		m.objects = append(m.objects, sourceObject{
			ID: fmt.Sprintf("list-%02d", i), Title: fmt.Sprintf("List task %02d", i),
			DueDate: fmt.Sprintf("2027-01-%02d", 30-i), NativeFields: map[string]string{"status": "待处理"},
		})
	}
	m.objects = append(m.objects, sourceObject{ID: "view-result", Title: "Named view result"})
	view := savedTaskView{ID: "a", Name: "View A", State: defaultTaskViewState("")}
	view.State.Query = "Named view result"
	if err := m.saveNamedTaskView(view); err != nil {
		t.Fatal(err)
	}
	p := ui.NewTester(m.view, 1100, 760)
	if m.tasksPanel != tasksListPanel || p.HasText("View A") || slices.ContainsFunc(m.activeCommands(), func(c command) bool { return c.id == "view.save" }) {
		t.Fatal("List should open first without saved-view actions")
	}
	click(t, p, "Search tasks")
	p.Type("List task")
	click(t, p, "Due date")
	if m.taskSort.Column != "due" {
		t.Fatal("List sorting did not use the selected column")
	}
	click(t, p, "Next page")
	query, page, sortOrder := m.search, m.taskPageIndex, m.taskSort
	if page != 1 {
		t.Fatalf("List fixture did not reach page two: %d", page)
	}
	wantRows := slices.Clone(m.pagedTaskRows(m.taskRows()))
	click(t, p, "View", "View A")
	if m.search != view.State.Query || len(m.taskRows()) != 1 || m.objects[m.taskRows()[0]].ID != "view-result" {
		t.Fatal("View A did not run its own query")
	}
	m.search = "View draft"
	p.Frame()
	click(t, p, "List")
	if m.search != query || m.taskPageIndex != page || m.taskSort != sortOrder ||
		!slices.Equal(m.pagedTaskRows(m.taskRows()), wantRows) || m.taskView != view.ID {
		t.Fatalf("List round trip lost its own query, sort, page or View selection: %+v, id=%s", m.viewState(), m.taskView)
	}
	click(t, p, "View")
	if m.search != "View draft" || !m.taskViewDirty(view.ID) || m.currentSavedView().State.Query != view.State.Query {
		t.Fatal("returning to View did not preserve the draft separately from the saved query")
	}
}

func TestTasksListAutoPageSurvivesViewViewport(t *testing.T) {
	previousLanguage := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	m := openLocationTestWorkspace(t.TempDir()).model
	for i := range 30 {
		m.objects = append(m.objects, sourceObject{
			ID: fmt.Sprintf("list-%02d", i), Title: fmt.Sprintf("QA217 Page %02d", i+1),
			NativeFields: map[string]string{"status": "待处理"},
		})
	}
	p := ui.NewTester(m.view, 1100, 760)
	click(t, p, "Search tasks")
	p.Type("QA217 Page")
	due, found := p.Find("Due date")
	row, visible := p.Find("QA217 Page 01")
	if !found || !visible {
		t.Fatal("task table is not visible")
	}
	p.ClickAt(row.X+10, due.Y+due.H/2)
	click(t, p, "Next page")
	listSize := m.taskPageSize
	if m.taskPageIndex != 1 || !m.taskSort.Descending || m.taskPageSizeOverride != 0 {
		t.Fatalf("fixture requires descending title sort and automatic page two, got %+v", m.viewState())
	}
	click(t, p, "View")
	viewSize := m.taskPageSize
	click(t, p, "List")
	if m.taskPageIndex != 1 || m.taskPageSize != listSize || !m.taskSort.Descending || m.search != "QA217 Page" {
		t.Fatalf("List returned to page %d, expected page 2 (List size %d, View size %d, returned size %d)", m.taskPageIndex+1, listSize, viewSize, m.taskPageSize)
	}
	click(t, p, "Search tasks")
	p.Key(ui.Cmd, ui.KeyA)
	p.Type("QA217 Page -title:30")
	if total := len(m.taskRows()); total != 29 || m.taskPages(total) < 2 || m.taskPageIndex != 0 {
		t.Fatalf("a changed query must return to the first page of its multi-page result, got %d rows on page %d for %q", total, m.taskPageIndex+1, m.search)
	}
}

func TestTasksPanelsRejectLateQueryLookupAndFieldPreview(t *testing.T) {
	m := newFramework()
	m.selectTaskView("a")
	query := taskQueryView{Engine: "cel", IssueRepository: "owner/repo", IssueNumber: "17"}
	m.changeTaskQuery(query)
	m.openTaskQueryLookup(query)
	m.customQuery.fieldsOpen = true
	m.customQuery.field = &common.WorkbenchQueryField{ID: "field"}
	owner, seq, previewSeq := m.taskQueryOwner(), m.customQuery.sequence, m.customQuery.previewSequence
	queryCtx, cancelQuery := context.WithCancel(context.Background())
	defer cancelQuery()
	fieldCtx, cancelField := context.WithCancel(context.Background())
	defer cancelField()
	m.customQuery.cancel, m.customQuery.previewCancel = cancelQuery, cancelField
	if !m.acceptsTaskQuery(queryCtx, owner, seq) || !m.acceptsFieldPreview(fieldCtx, owner, previewSeq, "field") {
		t.Fatal("current results must be accepted")
	}
	m.selectTasksPanel(tasksListPanel)
	if queryCtx.Err() == nil || fieldCtx.Err() == nil || m.activeTaskQuery() != nil || m.customQuery.lookupOpen {
		t.Fatal("panel switch did not cancel the query and field preview and close the lookup")
	}
	m.changeTaskQuery(taskQueryView{Engine: "legacy-v1", SyntaxMode: true, QuerySyntax: "is:issue"})
	m.customQuery.page = 2
	m.selectTasksPanel(tasksViewPanel)
	if m.activeTaskQuery().IssueNumber != "17" || m.customQuery.lookupOpen ||
		m.acceptsTaskQuery(context.Background(), owner, seq) || m.acceptsFieldPreview(context.Background(), owner, previewSeq, "field") {
		t.Fatal("an A → List → A round trip allowed an obsolete completion or lost lookup criteria")
	}
	owner, seq = m.taskQueryOwner(), m.customQuery.sequence
	m.selectTaskView("b")
	m.selectTaskView("a")
	if m.acceptsTaskQuery(context.Background(), owner, seq) {
		t.Fatal("an A → B → A round trip allowed an obsolete query completion")
	}
	m.selectTasksPanel(tasksListPanel)
	if view := m.activeTaskQuery(); view == nil || view.QuerySyntax != "is:issue" || m.customQuery.page != 2 {
		t.Fatalf("List query mode or page was lost: %+v, page=%d", view, m.customQuery.page)
	}
}

func TestTasksPanelsSaveDiscardAndFailureIsolation(t *testing.T) {
	previousLanguage := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	dir := t.TempDir()
	m := openLocationTestWorkspace(dir).model
	a, b := m.newTaskQueryView("View A"), m.newTaskQueryView("View B")
	for _, view := range []savedTaskView{a, b} {
		if err := m.saveNamedTaskView(view); err != nil {
			t.Fatal(err)
		}
	}
	m.selectTaskView(a.ID)
	draftA := *m.activeTaskQuery()
	draftA.Expression = `task.status == "open"`
	draftA.List.Fields = []string{"task.priority"}
	m.changeTaskQuery(draftA)
	m.selectTaskView(b.ID)
	draftB := *m.activeTaskQuery()
	draftB.Expression = `task.status == "done"`
	draftB.Board.Fields = []string{"task.labels"}
	m.changeTaskQuery(draftB)
	m.taskBoard = true
	m.selectTasksPanel(tasksListPanel)
	m.search = "temporary"
	m.selectTasksPanel(tasksViewPanel)
	if m.taskView != b.ID || m.activeTaskQuery().Expression != draftB.Expression || !m.taskBoard ||
		!m.taskViewDirty(a.ID) || !m.taskViewDirty(b.ID) {
		t.Fatal("A and B should retain separate drafts across List")
	}
	m.selectTaskView(a.ID)
	m.customQuery.valid, m.customQuery.result = true, &common.WorkbenchTaskQueryResult{}
	path := m.customQuery.path
	m.customQuery.path = filepath.Join(dir, "missing", "views.json")
	m.saveCurrentTaskView()
	if m.customQuery.problem == "" || !m.taskViewDirty(a.ID) || m.currentSavedView().Query.Expression != "" {
		t.Fatal("failed save did not report the problem and preserve A's draft")
	}
	m.customQuery.path = path
	m.saveCurrentTaskView()
	if m.taskViewDirty(a.ID) || !m.taskViewDirty(b.ID) || m.currentSavedView().Query.Expression != draftA.Expression ||
		!slices.Equal(m.currentSavedView().Query.List.Fields, draftA.List.Fields) {
		t.Fatal("retry did not commit only A's query and Fields")
	}
	m.selectTaskView(b.ID)
	m.layout.detailHidden = true
	p := ui.NewTester(m.view, 1100, 760)
	if _, ok := p.AccessByRole(ui.RoleButton, "View B • Unsaved"); !ok {
		t.Fatal("dirty tab must expose its state to accessibility")
	}
	click(t, p, "View settings", "View actions")
	if err := p.ChooseMenuItem("Revert draft"); err != nil {
		t.Fatal(err)
	}
	if m.taskViewDirty(b.ID) || m.taskBoard || m.activeTaskQuery().Expression != "" ||
		!slices.Equal(m.activeTaskQuery().Board.Fields, b.Query.Board.Fields) {
		t.Fatal("discard did not restore B's saved query, Fields and layout")
	}
	m.changeTaskQuery(draftB)
	m.selectTasksPanel(tasksListPanel)
	reopened := openLocationTestWorkspace(dir).model
	if reopened.tasksPanel != tasksListPanel || reopened.taskView != b.ID || reopened.search != "" {
		t.Fatal("relaunch did not restore List and independently remember B")
	}
	reopened.selectTasksPanel(tasksViewPanel)
	if reopened.activeTaskQuery().Expression != "" || reopened.taskViewDirty(b.ID) {
		t.Fatal("an unsaved draft survived relaunch")
	}
	reopened.selectTaskView(a.ID)
	if reopened.activeTaskQuery().Expression != draftA.Expression {
		t.Fatal("saved A edit did not survive relaunch")
	}
}

func TestTasksPanelsLegacyLocationAndDeleteFallback(t *testing.T) {
	dir := t.TempDir()
	m := openLocationTestWorkspace(dir).model
	view := m.newTaskQueryView("To delete")
	if err := m.saveNamedTaskView(view); err != nil {
		t.Fatal(err)
	}
	location := m.locationPath
	for _, panel := range []tasksPanel{"", "unknown"} {
		if err := writeWorkbenchLocation(location, workbenchLocation{Page: "tasks", TaskView: view.ID, TasksPanel: panel}); err != nil {
			t.Fatal(err)
		}
		m = openLocationTestWorkspace(dir).model
		if m.tasksPanel != tasksListPanel || m.taskView != view.ID || m.activeTaskQuery() != nil {
			t.Fatal("legacy or unknown location should open List and remember the View")
		}
	}
	m.selectTasksPanel(tasksViewPanel)
	m.search = "draft before delete"
	m.customQuery.dialog = "delete"
	config := m.customQuery.path
	m.customQuery.path = filepath.Join(dir, "missing", "views.json")
	if m.applyQueryTabAction() || m.taskView != view.ID || !m.taskViewDirty(view.ID) {
		t.Fatal("failed deletion changed the active view or its draft")
	}
	m.customQuery.path = config
	m.locationPath = filepath.Join(dir, "blocked-location")
	if err := os.Mkdir(m.locationPath, 0700); err != nil {
		t.Fatal(err)
	}
	if !m.applyQueryTabAction() || m.taskView != "" || m.tasksPanel != tasksViewPanel || m.taskViewDirty(view.ID) {
		t.Fatal("deletion failed to clear the view and fall back to the default")
	}
	m = openLocationTestWorkspace(dir).model
	if m.tasksPanel != tasksViewPanel || m.taskView != "" || m.activeTaskQuery() != nil {
		t.Fatal("stale location after successful deletion did not fall back on restart")
	}
}

func TestMockTasksPanelSidebar(t *testing.T) {
	previousLanguage := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	m := newMockup()
	m.mockTaskPanelNavigation = true
	m.useAdaptiveLayout()
	preview := ui.NewTester(m.view, 1190, 730)

	view, found := preview.Find("View")
	if !found || view.X >= sidebarWidth {
		t.Fatal("View should be in the expanded sidebar")
	}
	m.search = "temporary query"
	click(t, preview, "View")
	if m.tasksPanel != tasksViewPanel || !preview.HasText("All tasks") {
		t.Fatal("sidebar View should reveal the existing view picker")
	}
	click(t, preview, "List")
	if m.tasksPanel != tasksListPanel || m.search != "temporary query" {
		t.Fatal("sidebar List should restore its temporary query")
	}

	englishUI.Store(false)
	preview.SetSize(680, 580)
	click(t, preview, "收起侧边栏")
	if !m.layout.sidebarHidden || preview.HasText("视图") || preview.HasText("列表") {
		t.Fatal("collapsed sidebar must not duplicate List and View in the toolbar")
	}
	click(t, preview, "显示侧边栏", "视图", "列表")
	if m.layout.sidebarHidden || m.tasksPanel != tasksListPanel || m.search != "temporary query" {
		t.Fatal("restoring the sidebar should preserve the List session")
	}
}

func TestHostedTasksPanelSwitchStaysInSidebarAtThreeWidths(t *testing.T) {
	oldLanguage := englishUI.Swap(false)
	t.Cleanup(func() { englishUI.Store(oldLanguage) })
	for _, size := range [][2]int{{1190, 730}, {860, 580}, {680, 580}} {
		m := hostedTaskListFixture(t)
		m.layout.detailHidden = true
		p := ui.NewTester(m.view, size[0], size[1])
		for _, panel := range []string{"列表", "视图"} {
			click(t, p, panel)
			selected := m.tasksPanel
			click(t, p, "收起侧边栏")
			for _, label := range []string{"列表", "视图"} {
				if _, exists := p.Access(label); exists || slices.Contains(p.Texts(), label) {
					access, _ := p.Access(label)
					t.Fatalf("%d pt, %s: collapsed sidebar exposed %q (%+v); texts %v", size[0], panel, label, access, p.Texts())
				}
			}
			click(t, p, "显示侧边栏")
			if m.tasksPanel != selected {
				t.Fatalf("%d pt: restoring sidebar changed %s", size[0], panel)
			}
		}
	}
}
