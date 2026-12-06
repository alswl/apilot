package workbench

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
	q.text, q.state, q.label, q.sourceID = `rollout AND (repo:fixture/a OR repo:fixture/b)`, "open", `status:In review`, "repo-a"
	input := m.taskListInput()
	if input.ListQuery != q.text || input.Keyword != "" || input.QuerySyntax != "" ||
		input.Expression != `"status:In review" in task.labels` || !slices.Equal(input.States, []string{"open"}) || !slices.Equal(input.SourceIDs, []string{"repo-a"}) {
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
	if q.page != 0 || q.input.Expression != "" || q.input.ListQuery != input.ListQuery || !slices.Equal(q.input.SourceIDs, input.SourceIDs) || !slices.Equal(q.input.States, input.States) {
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
						t.Fatal("search lost focus when the next page arrived")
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
			row, ok := preview.AccessByRole(ui.RoleRow, alpha.Title)
			if !ok || !row.Focused || m.inspector {
				t.Fatalf("single click should focus the Alpha row: found=%t focused=%t inspector=%t", ok, row.Focused, m.inspector)
			}
			_, hasBreadcrumb := preview.Access("Back to Tasks")
			_, hasAlphaLink := preview.Access("Open in GitHub · " + alpha.Locator)
			if hasBreadcrumb != !tc.detailHidden || hasAlphaLink != !tc.detailHidden {
				t.Fatalf("wrong initial detail visibility: breadcrumb=%t Alpha link=%t", hasBreadcrumb, hasAlphaLink)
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

			row, ok = preview.AccessByRole(ui.RoleRow, beta.Title)
			if !ok || !row.Selected || m.taskSelection != beta.ID || !preview.HasText("Page 2 of 2") {
				t.Fatalf("page two lost the Beta selection: found=%t selected=%t id=%q", ok, row.Selected, m.taskSelection)
			}
			_, hasBreadcrumb = preview.Access("Back to Tasks")
			_, hasBetaLink := preview.Access("Open in GitHub · " + beta.Locator)
			_, hasAlphaLink = preview.Access("Open in GitHub · " + alpha.Locator)
			if hasBreadcrumb != !tc.detailHidden || hasBetaLink != !tc.detailHidden || hasAlphaLink || m.inspector || preview.Focused("Search tasks") {
				t.Fatalf("wrong detail after one keypress: breadcrumb=%t Beta link=%t Alpha link=%t inspector=%t", hasBreadcrumb, hasBetaLink, hasAlphaLink, m.inspector)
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
	if _, ok := p.Find("任务布局"); !ok {
		t.Fatal("View lost its List/Board control")
	}
	m.selectTasksPanel(tasksListPanel)
	if m.taskList.text != "rollout" || m.taskList.label != "release" {
		t.Fatal("creating a View changed the temporary List")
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
	click(t, p, "查看任务 · example/pay")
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
	for _, label := range []string{"搜索任务", "状态：待处理", "标签：release", "全部来源", "fixture/a · #7", "fixture/b · #7", "qa212-fixture", "第 1–2 项 · 共 2 项", "排序：任务 · 升序"} {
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
