package workbench

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMockProjectViewBoardAndDraft(t *testing.T) {
	m := newMockup()
	m.useAdaptiveLayout()
	m.mockTaskPanelNavigation = true
	m.mockHideTaskBrief = true
	m.enableMockIssueList()
	m.enableMockProjectView()
	m.objects = append(m.objects, loadExtendedTasks()...)
	p := ui.NewTester(m.view, 1190, 730)

	click(t, p, "视图")
	if m.taskView != mockReleaseBoardID || !m.taskBoard || !p.HasText("Release board") ||
		!p.HasText("example/payments · #101") || !p.HasText(taskBoardResultCount(len(m.objects))) {
		t.Fatal("View should open the named board with repo context and actual total")
	}
	columns := m.taskBoardColumns(m.taskRows())
	if len(columns[0]) == 0 || len(columns[1]) == 0 || len(columns[2]) == 0 || len(columns[4]) != 0 {
		t.Fatalf("fixture tasks should occupy the expected lanes: %v", columns)
	}
	click(t, p, "搜索任务")
	p.Type("核对支付回调")
	if !p.HasText(taskBoardResultCount(1)) || len(m.taskBoardColumns(m.taskRows())[0]) != 1 {
		t.Fatal("the query should update both the summary and board membership")
	}
	click(t, p, "核对支付回调")
	if !m.layout.detailExpanded || m.taskSelection != "DEMO-101" {
		t.Fatal("the card should open the existing detail for the matching task")
	}
	p.Key(0, ui.KeyEscape)
	if m.layout.detailExpanded || m.taskSelection != "DEMO-101" || m.search != "核对支付回调" {
		t.Fatal("leaving detail should restore the Board context")
	}
	click(t, p, "视图设置", "表格")
	if m.taskBoard || !m.taskViewDirty(mockReleaseBoardID) {
		t.Fatal("switching to Table should create a draft")
	}
	click(t, p, "全部任务", "Release board •")
	if m.taskBoard || m.search != "核对支付回调" {
		t.Fatal("returning to the named view should restore its Table draft and query")
	}
	click(t, p, "视图设置", "还原草稿")
	if !m.taskBoard || m.search != "" || m.taskViewDirty(mockReleaseBoardID) {
		t.Fatal("discard should restore the saved Board and query")
	}
	click(t, p, "新视图")
	if !m.saveTaskViewOpen {
		t.Fatal("New view should open the save dialog from a clean Board")
	}
	p.Type("QA board")
	click(t, p, "保存")
	if m.currentSavedView() == nil || m.currentSavedView().Name != "QA board" || !m.taskBoard {
		t.Fatal("new named view should copy the existing Board settings")
	}
	p.SetSize(680, 580)
	if !p.HasText("视图设置") || !p.HasText(taskBoardResultCount(len(m.objects))) {
		t.Fatal("compact Board should retain settings and count")
	}
	click(t, p, "视图设置", "表格", "视图设置", "保存视图")
	if m.taskBoard || m.currentSavedView().State.Board || m.taskViewDirty(m.taskView) {
		t.Fatal("Save view should persist the Table choice in the mock session")
	}
	click(t, p, "列表")
	if !m.useMockIssueList() || m.statusFilter != "未完成" {
		t.Fatal("returning to List should preserve its Open session")
	}
}
