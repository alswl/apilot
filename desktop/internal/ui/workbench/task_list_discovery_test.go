package workbench

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/egoist/mygo/ui"
)

func hostedTaskListFixture(t *testing.T) *mockup {
	t.Helper()
	m := openLocationTestWorkspace(t.TempDir()).model
	m.live = services.NewRemote(filepath.Join(t.TempDir(), "unopened.sock"))
	delete(m.taskColumnsHidden, "assignee")
	delete(m.taskColumnsHidden, "labels")
	m.liveLoaded = true
	m.customQuery.liveRevision = 9
	m.connectionsData = []connection{
		{ID: "repo-a", Name: "fixture/a", SourceKind: common.WorkbenchGitHubIssues},
		{ID: "repo-b", Name: "fixture/b", SourceKind: common.WorkbenchGitHubIssues},
		{ID: "local", Name: "Local", SourceKind: common.WorkbenchLocal},
	}
	m.replaceLiveTasks([]sourceObject{
		{ID: "canonical-b", ConnectionID: "repo-b", Kind: common.WorkbenchGitHubIssues, NativeID: "7", Title: "Beta rollout", State: "open", NativeFields: map[string]string{"repository": "fixture/b", "updated_at": "2026-12-02T10:00:00Z"}, Labels: []string{"release"}},
		{ID: "canonical-a", ConnectionID: "repo-a", Kind: common.WorkbenchGitHubIssues, NativeID: "7", Title: "Alpha rollout", State: "open", NativeFields: map[string]string{"repository": "fixture/a", "updated_at": "2026-12-01T10:00:00Z"}, Labels: []string{"release", "status:In review"}, Assignees: []string{"qa212-fixture"}},
		{ID: "canonical-local", ConnectionID: "local", Kind: common.WorkbenchLocal, Title: "Local rollout", State: "open", WorkbenchLabels: []common.WorkbenchLabel{{Name: "workspace"}}},
	})
	return m
}

func TestTaskListDiscoveryComposesIndependentConditions(t *testing.T) {
	m := hostedTaskListFixture(t)
	q := &m.taskList
	q.text, q.state, q.label, q.sourceID, q.assignee = `rollout AND (repo:fixture/a OR repo:fixture/b)`, "open", `status:In review`, "repo-a", "qa212-fixture"
	input := m.taskListInput()
	if input.ListQuery != q.text || input.Keyword != "" || input.QuerySyntax != "" ||
		input.Expression != `"status:In review" in task.labels && "qa212-fixture" in task.assignees` || !slices.Equal(input.States, []string{"open", "in_progress", "unknown"}) || !slices.Equal(input.SourceIDs, []string{"repo-a"}) {
		t.Fatalf("unexpected task-list request: %+v", input)
	}
	if labels := m.taskListLabelOptions(); !slices.Equal(labels, []string{"release", "status:In review", "workspace"}) {
		t.Fatalf("label picker missing source or workspace labels: %v", labels)
	}
	m.objects = append(m.objects, sourceObject{Kind: common.WorkbenchObsidianTasks, Labels: []string{"#review", "", "#review"},
		WorkbenchLabels: []common.WorkbenchLabel{{Name: " #review "}}, LabelValues: map[string]string{"risk": "high"}})
	if labels := m.taskListLabelOptions(); !slices.Equal(labels, []string{"#review", "release", "review", "risk:high", "status:In review", "workspace"}) {
		t.Fatalf("picker changed the Core distinction between source and workspace labels: %v", labels)
	}
	m.connectionsData[0].Name, m.connectionsData[1].Name = "Identical name", "Identical name"
	if m.taskListScopeLabel(m.connectionsData[0]) == m.taskListScopeLabel(m.connectionsData[1]) || !slices.Equal(m.taskListInput().SourceIDs, input.SourceIDs) {
		t.Fatal("same-name connections must remain distinguishable and scoped by ID")
	}
	m.updateTaskListInput(input)
	q.page = 2
	q.label = ""
	m.updateTaskListInput(m.taskListInput())
	if q.page != 0 || q.input.Expression != `"qa212-fixture" in task.assignees` || q.input.ListQuery != input.ListQuery || !slices.Equal(q.input.SourceIDs, input.SourceIDs) || !slices.Equal(q.input.States, input.States) {
		t.Fatalf("clearing one condition reset other inputs: %+v", q.input)
	}
	q.clearFilters()
	if cleared := m.taskListInput(); cleared.ListQuery != "" || cleared.Expression != "" || len(cleared.States) != 0 || !slices.Equal(cleared.SourceIDs, []string{"local", "repo-a", "repo-b"}) {
		t.Fatalf("clear-all lost the visible inventory scope: %+v", cleared)
	}
}

func TestTaskListDiscoveryStaleContinuationRestartsAtFirstPage(t *testing.T) {
	m := hostedTaskListFixture(t)
	m.taskPageSizeOverride = 1
	m.taskList.text = "rollout sort:updated-desc"
	input := m.taskListInput()
	m.updateTaskListInput(input)
	q := &m.taskList
	q.result = &common.WorkbenchTaskQueryResult{Revision: 9, AsOfDate: "2026-12-01", PageToken: "old", QueryTotal: 2,
		Items: []common.WorkbenchQueryItem{{Task: m.objects[0]}}}
	m.taskSelection = "canonical-b"
	if !m.browseTaskListPage(1, 1) || len(m.taskListRows()) != 0 || m.taskSelection != "" {
		t.Fatal("expired/previous rows must be withheld while fetching the next page")
	}
	calls := 0
	runner := taskQueryRunnerFunc(func(_ context.Context, got common.WorkbenchTaskQuery) (common.WorkbenchTaskQueryResult, error) {
		calls++
		if calls == 1 {
			want := input
			want.Offset, want.RequiredRevision, want.AsOfDate, want.PageToken = 1, 9, "2026-12-01", "old"
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("wrong continuation: %+v", got)
			}
			return common.WorkbenchTaskQueryResult{}, common.Err("STALE_REVISION", "expired")
		}
		if !reflect.DeepEqual(got, input) {
			t.Fatalf("stale recovery did not restart the current query: %+v", got)
		}
		return common.WorkbenchTaskQueryResult{Revision: 10, QueryTotal: 1, SortOverride: "updated-desc", Items: []common.WorkbenchQueryItem{{Task: m.objects[1]}}}, nil
	})
	result, page, restarted, err := readTaskListPage(t.Context(), runner, input, q.page, q.result)
	if err != nil || page != 0 || !restarted || calls != 2 || len(result.Items) != 1 || result.Items[0].Task.ID != "canonical-a" {
		t.Fatalf("bad stale recovery: page=%d restarted=%t result=%+v err=%v", page, restarted, result, err)
	}
	q.result, q.page, q.resultPage = &result, page, page
	m.finishTaskListSelection(restarted)
	if m.taskSelection != "" || !slices.Equal(m.taskListRows(), []int{1}) {
		t.Fatal("expired page identity leaked into the recovered first page")
	}
}

func TestTaskListDiscoveryPreviousPageKeepsSnapshot(t *testing.T) {
	input := common.WorkbenchTaskQuery{Limit: 1, ListQuery: "rollout"}
	snapshot := &common.WorkbenchTaskQueryResult{Revision: 9, AsOfDate: "2026-12-01", PageToken: "snapshot"}
	calls := 0
	runner := taskQueryRunnerFunc(func(_ context.Context, got common.WorkbenchTaskQuery) (common.WorkbenchTaskQueryResult, error) {
		calls++
		want := input
		if calls == 1 {
			want.RequiredRevision, want.AsOfDate, want.PageToken = 9, "2026-12-01", "snapshot"
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("request %d on return to offset zero: %+v", calls, got)
		}
		if calls == 1 {
			return common.WorkbenchTaskQueryResult{}, common.Err("STALE_REVISION", "expired")
		}
		return common.WorkbenchTaskQueryResult{Revision: 10, PageToken: "new"}, nil
	})
	result, page, restarted, err := readTaskListPage(t.Context(), runner, input, 0, snapshot)
	if err != nil || calls != 2 || page != 0 || !restarted || result.PageToken != "new" {
		t.Fatalf("previous-page recovery: result=%+v page=%d restarted=%t err=%v", result, page, restarted, err)
	}
}

func TestTaskListDiscoveryKeyboardEdgeDetailFollowsFocus(t *testing.T) {
	for _, action := range []string{"keep browsing", "switch View", "focus search", "queue search focus"} {
		t.Run(action, func(t *testing.T) {
			m := hostedTaskListFixture(t)
			m.taskPageSizeOverride = 1
			q := &m.taskList
			q.text, q.state = "rollout", "open"
			m.updateTaskListInput(m.taskListInput())
			q.result = &common.WorkbenchTaskQueryResult{QueryTotal: 2, Items: []common.WorkbenchQueryItem{{Task: m.objects[0]}}}
			m.layout.detailHidden = true
			m.openFullTask(0)
			m.moveSelection(1)
			if q.page != 1 || m.inspector || !q.openEdgeDetail {
				t.Fatal("keyboard next should retain the detail intent while requesting the next page")
			}
			var preview *ui.Tester
			switch action {
			case "switch View":
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				q.cancel = cancel
				preview := ui.NewTester(m.view, 1190, 730)
				click(t, preview, "视图", "列表")
				if ctx.Err() == nil || q.openEdgeDetail || q.returnHidden || q.page != 1 || q.selectEdge != 1 || q.text != "rollout" || q.state != "open" {
					t.Fatal("leaving List should release detail intent while retaining page, edge selection and conditions")
				}
			case "focus search":
				preview = ui.NewTester(m.view, 1190, 730)
				click(t, preview, "搜索任务")
				if !preview.Focused("搜索任务") || q.openEdgeDetail || q.text != "rollout" {
					t.Fatal("search focus alone should release detail intent without submitting a new query")
				}
			case "queue search focus":
				m.openSearch()
			}
			q.result = &common.WorkbenchTaskQueryResult{QueryTotal: 2, Items: []common.WorkbenchQueryItem{{Task: m.objects[1]}}}
			q.resultPage = 1
			m.finishTaskListSelection(false)
			if action == "keep browsing" {
				if !m.inspector || !m.fullTask || m.objects[m.selected].ID != "canonical-a" || !m.layout.detailReturnHidden {
					t.Fatal("keyboard continuation lost the new canonical detail or its return layout")
				}
				return
			}
			if m.inspector || m.taskSelection != "canonical-a" || q.openEdgeDetail || q.selectEdge != 0 {
				t.Fatal("the result should select the new edge without opening its detail")
			}
			if action == "focus search" || action == "queue search focus" {
				if m.restoreTaskFocus {
					t.Fatal("result requested table focus while search owns it")
				}
				if preview != nil {
					preview.Frame()
					if !preview.Focused("搜索任务") {
						entry, exists := preview.Access("搜索任务")
						t.Fatalf("search lost focus when the next page arrived: exists=%t focused=%t requested=%t editing=%t", exists, entry.Focused, m.keyboard.focusSearch, m.keyboard.editingText)
					}
				}
			}
		})
	}
}

func TestTaskListDiscoveryRenderedDetailSurvivesKeyboardPageLoad(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	for _, tc := range []struct {
		name         string
		detailHidden bool
	}{
		{name: "visible split detail"},
		{name: "row selection only", detailHidden: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := hostedTaskListFixture(t)
			m.layout.detailHidden = tc.detailHidden
			m.taskPageSizeOverride = 1
			m.taskSort = ui.SortOrder{Column: "title"}
			beta, alpha := &m.objects[0], &m.objects[1]
			alpha.Locator = "https://github.com/fixture/a/issues/7"
			beta.Locator = "https://github.com/fixture/b/issues/7"
			for _, task := range []*sourceObject{alpha, beta} {
				setTestTaskInventory(m, task, nil)
			}
			q := &m.taskList
			q.text = `("Alpha rollout" OR "Beta rollout") AND (repo:fixture/a OR repo:fixture/b)`
			m.updateTaskListInput(m.taskListInput())
			q.result = &common.WorkbenchTaskQueryResult{QueryTotal: 2, Items: []common.WorkbenchQueryItem{{Task: *alpha}}}

			preview := ui.NewTester(m.view, 1190, 730)
			click(t, preview, alpha.Title)
			if !m.inspector || m.objects[m.selected].ID != alpha.ID {
				t.Fatal("the Alpha row should open its own details")
			}
			if _, ok := preview.Access("Open in GitHub · " + alpha.Locator); !ok {
				t.Fatal("Alpha detail should expose its original link")
			}
			preview.Key(0, ui.KeyEscape)
			preview.Frame()
			if m.inspector || !preview.Focused(alpha.Title) {
				t.Fatal("return should close detail and focus the originating row")
			}

			preview.Key(0, ui.KeyJ)
			preview.Frame()
			if q.page != 1 || !preview.HasText("Loading tasks…") {
				t.Fatalf("one keypress should advance to the pending second page: page=%d", q.page)
			}
			q.result = &common.WorkbenchTaskQueryResult{QueryTotal: 2, Items: []common.WorkbenchQueryItem{{Task: *beta}}}
			q.resultPage = 1
			m.finishTaskListSelection(false)
			preview.Frame()
			preview.Frame()

			row, ok := preview.AccessByRole(ui.RoleButton, beta.Title)
			if !ok || !row.Focused || m.taskSelection != beta.ID || !preview.HasText("Page 2 of 2") {
				t.Fatalf("page two lost the Beta selection: found=%t focused=%t id=%q", ok, row.Focused, m.taskSelection)
			}
			if m.inspector || preview.Focused("Search tasks") {
				t.Fatal("browsing should leave the focus in the List")
			}

		})
	}
}

func TestTaskListDiscoveryCreatesBlankViewBesideList(t *testing.T) {
	m := hostedTaskListFixture(t)
	m.taskList.text, m.taskList.label = "rollout", "release"
	p := ui.NewTester(m.view, 1190, 730)
	if _, ok := p.Find("任务布局"); ok {
		t.Fatal("layout switching belongs to View")
	}
	click(t, p, "视图", "新视图")
	m.customQuery.name = "Separate View"
	if !m.applyQueryTabAction() {
		t.Fatal("explicit new View action failed")
	}
	view := m.activeTaskQuery()
	if view == nil || view.Expression != "" || view.Keyword != "" || view.QuerySyntax != "" {
		t.Fatalf("new View inherited List input: %+v", view)
	}
	p.Frame()
	click(t, p, "视图设置")
	if _, ok := p.Find("任务布局"); !ok {
		t.Fatal("View lost its Table/Board control")
	}
	m.selectTasksPanel(tasksListPanel)
	if m.taskList.text != "rollout" || m.taskList.label != "release" {
		t.Fatal("creating a View changed the temporary List")
	}
}

func TestTaskListEscapeRestoresVisibleResult(t *testing.T) {
	for _, width := range []int{680, 1190} {
		m := hostedTaskListFixture(t)
		m.taskPageSizeOverride = 10
		q := &m.taskList
		q.text = "rollout"
		m.updateTaskListInput(m.taskListInput())
		q.result = &common.WorkbenchTaskQueryResult{QueryTotal: 2, Items: []common.WorkbenchQueryItem{
			{Task: m.objects[1]}, {Task: m.objects[0]},
		}}
		p := ui.NewTester(m.view, width, 580)
		for _, selected := range []string{"", m.objects[0].ID} {
			m.taskSelection = selected
			p.Key(0, ui.KeySlash)
			if !p.Focused(tr("搜索任务")) {
				t.Fatal("search should take focus")
			}
			p.Key(0, ui.KeyEscape)
			want := m.objects[1]
			if selected != "" {
				want = m.objects[0]
			}
			if !p.Focused(want.Title) || m.taskSelection != want.ID || q.text != "rollout" || m.inspector {
				t.Fatalf("width %d: Escape should focus %q without opening it or clearing the search", width, want.Title)
			}
		}
	}
}

func TestTaskListDiscoveryKeepsSearchFocusOnInvalidation(t *testing.T) {
	m := hostedTaskListFixture(t)
	m.updateTaskListInput(m.taskListInput())
	m.openFullTask(0)
	m.keyboard.editingText = true
	m.taskList.text = "rollout ("
	m.updateTaskListInput(m.taskListInput())
	if m.restoreTaskFocus || m.taskSelection != "" {
		t.Fatal("query invalidation restored table focus while editing")
	}
}

func TestTaskListDiscoveryLeavesStoredViewAndLocationIntact(t *testing.T) {
	m := hostedTaskListFixture(t)
	dir := filepath.Dir(m.locationPath)
	view := m.newTaskQueryView("Saved query")
	view.Query.Expression = `task.status == "done"`
	view.Query.List.Fields = []string{"task.due", "task.title"}
	view.Query.List.SortBy = "task.due"
	view.Query.Board.Fields = []string{"task.labels"}
	view.State.Board = true
	if err := m.saveNamedTaskView(view); err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	saved := read("task-views.v2.json")
	p := ui.NewTester(m.view, 1190, 730)
	click(t, p, "视图", view.Name)
	location := read("workbench-location.json")
	if !m.taskBoard || !reflect.DeepEqual(m.activeTaskQuery(), view.Query) {
		t.Fatal("saved View did not apply its own query, Fields and board")
	}
	click(t, p, "列表")
	q := &m.taskList
	q.text, q.state, q.label, q.sourceID = "rollout", "open", "release", "repo-a"
	m.taskPageSizeOverride = 1
	m.taskSort = ui.SortOrder{Column: "updated", Descending: true}
	want := m.taskListInput()
	m.updateTaskListInput(want)
	q.page, q.resultPage = 1, 1
	q.result = &common.WorkbenchTaskQueryResult{QueryTotal: 2, Items: []common.WorkbenchQueryItem{{Task: m.objects[1]}}}
	p.Frame()
	p.Key(ui.Alt, ui.KeyV)
	if slices.ContainsFunc(m.activeCommands(), func(command command) bool { return command.id == "view.save" }) {
		t.Fatal("List should not register Alt+V's save command")
	}
	click(t, p, "视图")
	if got := m.activeTaskQuery(); !reflect.DeepEqual(got, view.Query) || !m.taskBoard || m.taskView != view.ID {
		t.Fatalf("return to View changed its active ID, query, Fields or layout: %+v", got)
	}
	if !bytes.Equal(read("task-views.v2.json"), saved) || !bytes.Equal(read("workbench-location.json"), location) {
		t.Fatal("List operations changed the saved View or the location on returning to View")
	}
	click(t, p, "列表")
	if !reflect.DeepEqual(m.taskListInput(), want) || m.taskBoard || m.activeTaskQuery() != nil ||
		!slices.Equal(m.taskListRows(), []int{1}) || q.page != 1 || !p.HasText("第 2 / 2 页") {
		t.Fatal("return to List did not restore its own criteria, layout, results and page")
	}
	reopened := openLocationTestWorkspace(dir).model
	if reopened.tasksPanel != tasksListPanel || reopened.taskView != view.ID || reopened.taskList.filtered() {
		t.Fatal("restart did not remember the active View independently of the temporary List")
	}
	reopened.selectTasksPanel(tasksViewPanel)
	if !reflect.DeepEqual(reopened.activeTaskQuery(), view.Query) || !reopened.taskBoard {
		t.Fatal("opening View after restart did not restore the original query, Fields and layout")
	}
	click(t, p, "视图")
	reopened = openLocationTestWorkspace(dir).model
	if reopened.tasksPanel != tasksViewPanel || reopened.taskView != view.ID ||
		!reflect.DeepEqual(reopened.activeTaskQuery(), view.Query) || !reopened.taskBoard {
		t.Fatal("restart from View did not restore its active ID, query, Fields and layout")
	}
}

func TestTaskListDiscoveryConnectorRouteKeepsListText(t *testing.T) {
	m := connectorUIFixture()
	m.loadHostedNavigation(t.TempDir())
	m.taskList.text = "rollout"
	m.selectTaskView("pending")
	m.navigate(connectionsPage)
	p := ui.NewTester(m.view, 1190, 730)
	click(t, p, "管理连接", "查看任务 · example/pay")
	input := m.taskListInput()
	if m.page != tasksPage || !m.usesTaskListDiscovery() || input.ListQuery != "rollout" ||
		!slices.Equal(input.SourceIDs, []string{"pay"}) || m.taskView != "pending" {
		t.Fatalf("connector route did not apply its stable scope to List: %+v", input)
	}
}

func TestTaskListDiscoveryNativeRowsAndFeedback(t *testing.T) {
	m := hostedTaskListFixture(t)
	m.layout.detailHidden = true
	m.taskPageSizeOverride = 10
	q := &m.taskList
	q.text = `rollout AND (repo:fixture/a OR repo:fixture/b)`
	q.state, q.label = "open", "release"
	m.updateTaskListInput(m.taskListInput())
	q.result = &common.WorkbenchTaskQueryResult{Revision: 9, AsOfDate: time.Now().UTC().Format(time.DateOnly), QueryTotal: 2,
		Items: []common.WorkbenchQueryItem{{Task: m.objects[1]}, {Task: m.objects[0]}}}
	p := ui.NewTester(m.view, 1190, 730)
	for _, label := range []string{"搜索任务", "未完成", "标签 · release", "来源", "fixture/a · #7", "fixture/b · #7", "经办人", "第 1–2 项 · 共 2 项", "排序：任务 · 升序"} {
		if _, ok := p.Find(label); !ok && !p.HasText(label) {
			t.Fatalf("missing List content %q: %v", label, p.Texts())
		}
	}
	m.moveSelection(1)
	m.openCurrentTask()
	if m.objects[m.selected].ID != "canonical-a" {
		t.Fatal("first #7 opened the wrong task")
	}
	m.escapeTaskDetail()
	m.moveSelection(1)
	m.openCurrentTask()
	if m.objects[m.selected].ID != "canonical-b" {
		t.Fatal("second #7 opened the wrong task")
	}
	m.escapeTaskDetail()
	q.text += " sort:updated-desc"
	m.updateTaskListInput(m.taskListInput())
	q.result = &common.WorkbenchTaskQueryResult{Revision: 9, AsOfDate: time.Now().UTC().Format(time.DateOnly), QueryTotal: 2, SortOverride: "updated-desc",
		Items: []common.WorkbenchQueryItem{{Task: m.objects[0]}, {Task: m.objects[1]}}}
	p.Frame()
	if !p.HasText("按来源更新时间降序（查询）") || !slices.Equal(m.taskListRows(), []int{0, 1}) || m.taskSort.Column != "title" {
		t.Fatal("query ordering must override the native sort without replacing it")
	}
	click(t, p, "每页数量", "1")
	if m.taskPageSizeOverride != 1 || q.page != 0 || q.result != nil {
		t.Fatal("an explicit size change should restart from the first page")
	}
	q.sourceID = "repo-a"
	m.updateTaskListInput(m.taskListInput())
	q.err = common.Err("INVALID_ARGUMENT", "Expected closing parenthesis at line 1, column 12")
	p.SetSize(680, 580)
	if field, ok := p.Access("搜索任务"); !ok || field.Description != q.err.Error() {
		t.Fatalf("search field did not expose its positional error: %+v", field)
	}
	if !p.HasText(q.err.Error()) || !p.HasText("来源：fixture/a") || p.HasText("Alpha rollout") || p.HasText("没有符合条件的任务") || q.text == "" || q.label != "release" {
		t.Fatal("validation must retain the editable inputs and withhold previous rows")
	}
	q.err, q.result = nil, &common.WorkbenchTaskQueryResult{Revision: 9, AsOfDate: time.Now().UTC().Format(time.DateOnly)}
	p.Frame()
	if !p.HasText("没有符合条件的任务") || !p.HasText("共 0 项") {
		t.Fatal("valid empty result must be distinct from validation failure")
	}
	click(t, p, "清除筛选")
	if q.filtered() || !p.HasText("正在读取任务…") {
		t.Fatal("clearing a valid empty result should reload the entire List")
	}
}

func TestHostedListRestoreDetailReopensSelectedRow(t *testing.T) {
	m := hostedTaskListFixture(t)
	m.taskPageSizeOverride = 1
	q := &m.taskList
	m.updateTaskListInput(m.taskListInput())
	q.page, q.resultPage = 1, 1
	q.result = &common.WorkbenchTaskQueryResult{QueryTotal: 3, Items: []common.WorkbenchQueryItem{{Task: m.objects[1]}}}
	setTestTaskInventory(m, &m.objects[1], nil)
	p := ui.NewTester(m.view, 1150, 770)
	click(t, p, m.objects[1].Title)
	if !m.layout.detailExpanded || !m.inspector {
		t.Fatal("task should start in full-width detail")
	}
	click(t, p, "返回 列表")
	if m.inspector || m.fullTask || m.layout.detailExpanded || m.layout.focusDetail ||
		m.taskSelection != m.objects[1].ID || q.page != 1 || !p.Focused(m.objects[1].Title) {
		t.Fatalf("restore lost List state: inspector=%t full=%t expanded=%t detailFocus=%t page=%d task=%s rowFocus=%t",
			m.inspector, m.fullTask, m.layout.detailExpanded, m.layout.focusDetail, q.page, m.taskSelection, p.Focused(m.objects[1].Title))
	}
	p.Key(0, ui.KeyEnter)
	if !m.inspector || !m.layout.detailExpanded || m.objects[m.selected].ID != m.objects[1].ID {
		t.Fatal("Enter should reopen the selected task")
	}
}

func TestHostedListSourceWarningReturnFocus(t *testing.T) {
	for _, matches := range []bool{false, true} {
		t.Run(strconv.FormatBool(matches), func(t *testing.T) {
			m := hostedTaskListFixture(t)
			m.taskPageSizeOverride = 10
			m.connectionsData[1].Status = "同步失败"
			m.taskList.state = "open"
			m.updateTaskListInput(m.taskListInput())
			m.taskList.result = &common.WorkbenchTaskQueryResult{}
			if matches {
				m.taskList.result.QueryTotal = 1
				m.taskList.result.Items = []common.WorkbenchQueryItem{{Task: m.objects[1]}}
			} else {
				for i := range m.objects {
					m.objects[i].State = "done"
				}
			}
			p := ui.NewTester(m.view, 1150, 770)
			click(t, p, "查看连接器")
			m.returnToTaskList()
			p.Frame()
			if !p.Focused("查看连接器") {
				t.Fatal("return should focus the still-visible connection entry")
			}
			click(t, p, "查看连接器")
			m.connectionsData[1].Status = "同步正常"
			m.returnToTaskList()
			p.Frame()
			if !p.Focused("搜索任务") {
				t.Fatal("return should focus search after the warning disappears")
			}
		})
	}
}

func TestHostedListCountsAreIndependentAndRevisionBound(t *testing.T) {
	m := hostedTaskListFixture(t)
	m.taskList.state = "open"
	m.updateTaskListInput(m.taskListInput())
	q := &m.taskList
	q.result = &common.WorkbenchTaskQueryResult{
		Revision: 9, AsOfDate: "2026-12-11", QueryTotal: 1,
		Items: []common.WorkbenchQueryItem{{Task: m.objects[1]}},
	}
	request := taskListCountRequest{input: taskListCountsInput(q.input), revision: 9, date: q.result.AsOfDate}
	q.countRequest = &request
	started, unblock := make(chan struct{}), make(chan struct{})
	results := make(chan *common.WorkbenchTaskQueryResult, 1)
	calls := 0
	startTaskListCounts(t.Context(), taskQueryRunnerFunc(func(ctx context.Context, query common.WorkbenchTaskQuery) (common.WorkbenchTaskQueryResult, error) {
		calls++
		if calls == 1 {
			close(started)
			select {
			case <-ctx.Done():
				return common.WorkbenchTaskQueryResult{}, ctx.Err()
			case <-unblock:
			}
			return common.WorkbenchTaskQueryResult{Revision: 8, AsOfDate: request.date, QueryTotal: 99}, nil
		}
		return common.WorkbenchTaskQueryResult{Revision: 9, AsOfDate: request.date, QueryTotal: 3,
			Columns: []common.WorkbenchQueryGroup{{Key: "open", Count: 2}, {Key: "done", Count: 1}}}, nil
	}), request, func(result *common.WorkbenchTaskQueryResult) { results <- result })
	<-started
	if _, known := m.taskListStatusCounts(); known || len(m.taskListRows()) != 1 {
		t.Fatal("a pending count should leave the page usable and the totals unknown")
	}
	close(unblock)
	q.counts = <-results
	if counts, known := m.taskListStatusCounts(); !known || counts != [3]int{3, 2, 1} {
		t.Fatalf("stale aggregate should be retried and rejected: %v, %t", counts, known)
	}
	q.result.Revision++
	if _, known := m.taskListStatusCounts(); known || len(m.taskListRows()) != 1 {
		t.Fatal("a revision change should withhold totals independently of the page")
	}
	startTaskListCounts(t.Context(), taskQueryRunnerFunc(func(context.Context, common.WorkbenchTaskQuery) (common.WorkbenchTaskQueryResult, error) {
		return common.WorkbenchTaskQueryResult{Revision: 8, AsOfDate: request.date, QueryTotal: 99}, nil
	}), request, func(result *common.WorkbenchTaskQueryResult) { results <- result })
	if result := <-results; result != nil {
		t.Fatal("persistent revision mismatch must not publish counts")
	}
}

func TestHostedListShowsCoreSortTimestampAndReadableNativeID(t *testing.T) {
	m := hostedTaskListFixture(t)
	m.taskPageSizeOverride = 10
	m.updateTaskListInput(m.taskListInput())
	ordinary, source := "2026-12-10T10:11:00Z", "2026-12-02T11:12:00Z"
	task := m.objects[1]
	task.NativeFields["updated_at"] = source
	task.Activity = []taskEvent{{Time: time.Date(2026, 12, 10, 10, 11, 0, 0, time.UTC)}}
	m.objects[1] = task
	m.taskList.result = &common.WorkbenchTaskQueryResult{QueryTotal: 1, Items: []common.WorkbenchQueryItem{
		{Task: task, Fields: map[string]common.WorkbenchQueryValue{"task.updated": {Text: &ordinary}}},
	}}
	p := ui.NewTester(m.view, 1150, 770)
	expect := func(stamp string) {
		t.Helper()
		instant, _ := time.Parse(time.RFC3339, stamp)
		want := instant.Local().Format("01-02 · 15:04")
		if !p.HasText("fixture/a · #7") || !p.HasText("待处理") || !p.HasText(want) {
			t.Fatalf("expected matching sort timestamp: %s", want)
		}
	}
	expect(ordinary)
	m.taskList.result.SortOverride = "updated-desc"
	p.Frame()
	expect(source)
	for _, tc := range []struct{ kind, native, want string }{
		{common.WorkbenchLocal, "review-42", "Fixture · review-42"},
		{common.WorkbenchObsidianTasks, "release", "Fixture · release"},
		{common.WorkbenchLocal, "65ba8ee6966f40268ea7e352cbeb5d65", "Fixture"},
		{common.WorkbenchObsidianTasks, "65ba8ee6-966f-4026-8ea7-e352cbeb5d65", "Fixture"},
		{common.WorkbenchLocal, "internal", "Fixture"},
		{common.WorkbenchObsidianTasks, "apilot-65ba8ee6966f40268ea7e352cbeb5d65", "Fixture"},
		{common.WorkbenchGitHubRepository, "7", "Fixture"},
	} {
		if got := taskSummaryNativeID(sourceObject{ID: "internal", Kind: tc.kind, NativeID: tc.native}, "Fixture"); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.native, got, tc.want)
		}
	}
}

func TestHostedListFailedCountRearmsOnNavigation(t *testing.T) {
	for _, route := range []string{"next page", "View round trip", "Now round trip"} {
		t.Run(route, func(t *testing.T) {
			m := hostedTaskListFixture(t)
			m.taskPageSizeOverride = 1
			m.updateTaskListInput(m.taskListInput())
			q := &m.taskList
			q.result = &common.WorkbenchTaskQueryResult{Revision: 9, AsOfDate: "2026-12-11", QueryTotal: 2,
				Items: []common.WorkbenchQueryItem{{Task: m.objects[1]}}}
			request := taskListCountRequest{input: taskListCountsInput(q.input), revision: 9, date: q.result.AsOfDate}
			unknown := make(chan *common.WorkbenchTaskQueryResult, 1)
			startTaskListCounts(t.Context(), taskQueryRunnerFunc(func(context.Context, common.WorkbenchTaskQuery) (common.WorkbenchTaskQueryResult, error) {
				return common.WorkbenchTaskQueryResult{}, context.DeadlineExceeded
			}), request, func(result *common.WorkbenchTaskQueryResult) { unknown <- result })
			q.countRequest, q.counts = &request, <-unknown
			if _, known := m.taskListStatusCounts(); known || len(m.taskListRows()) != 1 {
				t.Fatal("a failed count must leave the page usable with unknown counts")
			}
			// An ordinary redraw, or an unsuccessful paging action, must not rearm the failed attempt.
			_ = ui.NewTester(m.view, 1150, 770)
			if m.browseTaskListPage(-1, 0) || q.countRequest != &request {
				t.Fatal("a failed navigation must not rearm counts")
			}
			switch route {
			case "next page":
				if !m.browseTaskListPage(1, 0) {
					t.Fatal("could not browse the next page")
				}
				q.resultPage = q.page
			case "View round trip":
				m.selectTasksPanel(tasksViewPanel)
				m.selectTasksPanel(tasksListPanel)
			case "Now round trip":
				m.navigate(nowPage)
				m.navigate(tasksPage)
			}
			if q.countRequest != nil {
				t.Fatal("navigation must allow the same snapshot to retry an unknown count")
			}
			confirmed := make(chan *common.WorkbenchTaskQueryResult, 1)
			startTaskListCounts(t.Context(), taskQueryRunnerFunc(func(_ context.Context, got common.WorkbenchTaskQuery) (common.WorkbenchTaskQueryResult, error) {
				if !reflect.DeepEqual(got, request.input) {
					return common.WorkbenchTaskQueryResult{}, common.Err("INVALID_ARGUMENT", "count input changed")
				}
				return common.WorkbenchTaskQueryResult{Revision: 9, AsOfDate: request.date, QueryTotal: 2,
					Columns: []common.WorkbenchQueryGroup{{Key: "open", Count: 1}, {Key: "done", Count: 1}}}, nil
			}), request, func(result *common.WorkbenchTaskQueryResult) { confirmed <- result })
			q.countRequest, q.counts = &request, <-confirmed
			if counts, known := m.taskListStatusCounts(); !known || counts != [3]int{2, 1, 1} {
				t.Fatalf("same snapshot should publish confirmed counts after recovery: %v, %t", counts, known)
			}
			m.selectTasksPanel(tasksViewPanel)
			m.selectTasksPanel(tasksListPanel)
			if q.countRequest != &request || q.counts == nil {
				t.Fatal("re-entering the List must preserve successful cached counts")
			}
		})
	}
}

func TestHostedListRecoveryReturnsFocusToSearch(t *testing.T) {
	oldLanguage := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(oldLanguage) })
	const wireMessage = "Start the Apilot local server and retry"
	for _, locale := range []struct {
		name, diagnostic string
		english          bool
		width, height    int
	}{
		{"zh-Hans", "请启动 Apilot 本地服务后重试。", false, 1190, 730},
		{"en", wireMessage, true, 680, 580},
	} {
		t.Run(locale.name, func(t *testing.T) {
			englishUI.Store(locale.english)
			m := hostedTaskListFixture(t)
			m.taskPageSizeOverride = 1
			q := &m.taskList
			q.text = "rollout"
			m.updateTaskListInput(m.taskListInput())
			q.err = common.Err("APP_NOT_RUNNING", wireMessage)
			p := ui.NewTester(m.view, locale.width, locale.height)
			if !p.HasText(locale.diagnostic) || (!locale.english && p.HasText(wireMessage)) {
				t.Errorf("wrong stopped-service diagnostic: %v", p.Texts())
			}
			if got := taskListDiagnostic(common.Err("IPC_UNAVAILABLE", wireMessage)); got != wireMessage {
				t.Errorf("unrelated error was remapped to %q", got)
			}
			search := tr("搜索任务")
			assertPending := func(query string) {
				t.Helper()
				p.Frame()
				if q.err != nil || q.input.ListQuery != query || !p.HasText(tr("正在读取任务…")) || !p.Focused(search) {
					t.Errorf("recovery must load %q with search focused, query=%q err=%v focused=%t", query, q.input.ListQuery, q.err, p.Focused(search))
				}
			}
			confirmResult := func() {
				t.Helper()
				q.result = &common.WorkbenchTaskQueryResult{Revision: 9, QueryTotal: 1, Items: []common.WorkbenchQueryItem{{Task: m.objects[1]}}}
				q.resultPage = q.page
				m.finishTaskListSelection(false)
				p.Frame()
				if !p.HasText("Alpha rollout") || !p.Focused(search) {
					t.Errorf("recovered row visible=%t search focused=%t", p.HasText("Alpha rollout"), p.Focused(search))
				}
			}
			click(t, p, tr("重试"))
			assertPending("rollout")
			confirmResult()

			q.text = "no matches"
			m.updateTaskListInput(m.taskListInput())
			q.result = &common.WorkbenchTaskQueryResult{Revision: 9}
			p.Frame()
			click(t, p, tr("清除筛选"))
			assertPending("")
			confirmResult()
		})
	}
}

func TestHostedListEmptyResultsOnlyOfferEffectiveClear(t *testing.T) {
	m := hostedTaskListFixture(t)
	m.taskPageSizeOverride = 10
	m.updateTaskListInput(m.taskListInput())
	m.taskList.result = &common.WorkbenchTaskQueryResult{}
	p := ui.NewTester(m.view, 1150, 770)
	if !p.HasText("没有符合条件的任务") || p.HasText("清除筛选") {
		t.Fatal("an empty result with no active filters should not offer Clear filters")
	}
	m.taskList.state = "open"
	m.updateTaskListInput(m.taskListInput())
	m.taskList.result = &common.WorkbenchTaskQueryResult{}
	p.Frame()
	if !p.HasText("清除筛选") {
		t.Fatal("the default Open restriction must remain clearable")
	}
}

func TestHostedListMixedDetailClosure(t *testing.T) {
	english := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(english) })
	m := hostedTaskListFixture(t)
	m.taskPageSizeOverride = 1
	m.updateTaskListInput(m.taskListInput())
	q := &m.taskList
	q.page, q.resultPage = 1, 1
	q.result = &common.WorkbenchTaskQueryResult{QueryTotal: 3, Items: []common.WorkbenchQueryItem{{Task: m.objects[1]}}}
	setTestTaskInventory(m, &m.objects[1], nil)
	p := ui.NewTester(m.view, 1150, 770)
	for i, route := range []string{"Back to List", "Back to Tasks", "Escape", "Back to List", "Escape"} {
		if i == 0 {
			click(t, p, m.objects[1].Title)
		} else {
			p.Key(0, ui.KeyEnter)
			p.Frame()
		}
		if !m.inspector || !m.layout.detailExpanded || !p.Focused(m.objects[1].Title) {
			t.Fatalf("detail must be open and focused before %s", route)
		}
		if route == "Escape" {
			p.Key(0, ui.KeyEscape)
		} else {
			click(t, p, route)
		}
		p.Frame()
		if m.inspector || m.fullTask || m.layout.detailExpanded || q.page != 1 || !p.Focused(m.objects[1].Title) {
			t.Fatalf("%s lost return: inspector=%t full=%t expanded=%t page=%d rowFocus=%t editing=%t", route, m.inspector, m.fullTask, m.layout.detailExpanded, q.page, p.Focused(m.objects[1].Title), m.keyboard.editingText)
		}
	}
}

func TestTaskListSearchSurvivesAutomaticPageSizing(t *testing.T) {
	m := hostedTaskListFixture(t)
	q := &m.taskList
	q.text = "rollout AND ("
	m.updateTaskListInput(m.taskListInput())
	request := q.input
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	q.cancel = cancel

	// The open search row and filter wrapping can produce different measured
	// heights while the first request is still waiting to run.
	for _, size := range []int{10, 8, 9, 10} {
		m.fitTaskListPage(size)
		m.updateTaskListInput(m.taskListInput())
		if ctx.Err() != nil || !reflect.DeepEqual(q.input, request) {
			t.Fatalf("automatic fit %d cancelled/replaced identical search: before %+v, after %+v", size, request, q.input)
		}
	}

	q.stop()
	q.err = common.Err("INVALID_ARGUMENT", "Expected a predicate at line 1, column 14")
	m.fitTaskListPage(7)
	m.updateTaskListInput(m.taskListInput())
	if q.err == nil || !reflect.DeepEqual(q.input, request) {
		t.Fatal("resizing discarded a terminal diagnostic")
	}
	q.text = ""
	m.updateTaskListInput(m.taskListInput())
	if q.err != nil || q.input.ListQuery != "" || q.input.Limit != 7 || q.page != 0 {
		t.Fatalf("clearing the search did not reset the query at the current size: %+v", q)
	}
}

func TestHostedListSortEntryPointsAtThreeWidths(t *testing.T) {
	oldLanguage := englishUI.Swap(false)
	t.Cleanup(func() { englishUI.Store(oldLanguage) })
	for _, scene := range []struct {
		width, height int
		headers       []string
		overflow      []string
	}{
		{1190, 730, []string{"title", "status", "source", "due", "updated"}, []string{"priority", "assignee"}},
		{860, 580, []string{"title", "status", "source", "due"}, []string{"priority", "updated", "assignee"}},
		{680, 580, []string{"title", "status", "source", "due"}, []string{"priority", "updated", "assignee"}},
	} {
		t.Run(strconv.Itoa(scene.width), func(t *testing.T) {
			m := hostedTaskListFixture(t)
			m.layout.detailHidden = true
			p := ui.NewTester(m.view, scene.width, scene.height)
			p.Frame()
			var fields []string
			for _, col := range m.taskListOverflowSortColumns() {
				fields = append(fields, col.ID)
			}
			if !slices.Equal(fields, scene.overflow) {
				t.Fatalf("list width %.0f: overflow fields %v, want %v", m.layout.listWidth, fields, scene.overflow)
			}

			// Walk Tab order from the window root to the new bounded field menu.
			for range 60 {
				if p.Focused("其他排序字段") {
					break
				}
				p.Key(0, ui.KeyTab)
			}
			if !p.Focused("其他排序字段") {
				t.Fatal("sort menu missing from tab order")
			}
			p.Key(0, ui.KeyEnter)
			for _, field := range scene.headers {
				for _, descending := range []bool{false, true} {
					label := taskSortLabel(ui.SortOrder{Column: field, Descending: descending})
					if slices.Contains(p.Menu(), label) {
						t.Fatalf("menu repeats visible header %q", label)
					}
				}
			}
			choice := taskSortLabel(ui.SortOrder{Column: scene.overflow[0], Descending: true})
			if err := p.ChooseMenuItem(choice); err != nil {
				t.Fatalf("keyboard did not open the expected native menu: %v (%v)", err, p.Menu())
			}
			if got := m.taskSort; got != (ui.SortOrder{Column: scene.overflow[0], Descending: true}) {
				t.Fatalf("keyboard overflow selection = %+v", got)
			}

			if len(scene.headers) != 0 {
				for range 60 {
					if p.Focused("截止日") {
						break
					}
					p.Key(0, ui.KeyTab)
				}
				if !p.Focused("截止日") {
					t.Fatalf("sort header missing from tab order: %v", p.Texts())
				}
				p.Key(0, ui.KeyEnter)
				if m.taskSort.Column != "due" || m.taskSort.Descending {
					t.Fatalf("keyboard header selection = %+v", m.taskSort)
				}
			}
		})
	}
}

func TestHostedListSearchDiagnosticLanguageAndClear(t *testing.T) {
	oldLanguage := englishUI.Swap(false)
	t.Cleanup(func() { englishUI.Store(oldLanguage) })
	m := hostedTaskListFixture(t)
	m.taskList.text = "rollout AND ("
	m.updateTaskListInput(m.taskListInput())
	problem := common.Err("INVALID_ARGUMENT", "Expected a predicate at line 1, column 14")
	problem.Details["line"], problem.Details["column"] = float64(1), float64(14)
	m.taskList.err = problem
	p := ui.NewTester(m.view, 1190, 730)
	zh := "需要一个查询条件（第 1 行，第 14 列）"
	if field, ok := p.Access("搜索任务"); !ok || field.Description != zh || !p.HasText(zh) || p.HasText("正在读取任务…") {
		t.Fatalf("missing Chinese terminal diagnostic: %+v %v", field, p.Texts())
	}
	englishUI.Store(true)
	p.Frame()
	if field, ok := p.Access("Search tasks"); !ok || field.Description != problem.Message || !p.HasText(problem.Message) {
		t.Fatalf("missing English terminal diagnostic: %+v %v", field, p.Texts())
	}
	click(t, p, "Clear search")
	if m.taskList.err != nil || m.taskList.input.ListQuery != "" || p.HasText(problem.Message) {
		t.Fatal("clearing the input kept the error or the malformed query")
	}
}
