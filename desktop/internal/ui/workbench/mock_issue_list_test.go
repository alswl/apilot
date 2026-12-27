package workbench

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFilteredTaskListKeyboardReturn(t *testing.T) {
	m := newMockup()
	m.useAdaptiveLayout()
	m.enableMockIssueList()
	m.taskSelection = "refund"
	p := ui.NewTester(m.view, 680, 580)
	p.Key(0, ui.KeySlash)
	p.Type("label:refund")
	p.Key(0, ui.KeyEscape)
	rows := m.pagedTaskRows(m.taskRows())
	if len(rows) == 0 || m.search != "label:refund" || p.Focused(tr("搜索任务")) {
		t.Fatal("Escape should leave the results filtered and move focus out of search")
	}
	title := ""
	for _, index := range rows {
		if m.objects[index].ID == m.taskSelection {
			title = m.sourceText(m.objects[index].Title)
			break
		}
	}
	if title == "" || !p.Focused(title) {
		t.Fatal("Escape should focus the selected visible result")
	}
	p.Key(0, ui.KeyN)
	if !m.newTaskOpen || !p.Focused(tr("任务名称")) {
		t.Fatal("new-task shortcut should be available after leaving search")
	}
	p.Key(0, ui.KeyEscape)
	if m.newTaskOpen || !p.Focused(title) || m.search != "label:refund" {
		t.Fatal("cancelling creation should return to the filtered task")
	}
}

func TestMockIssueListQueryAndDetail(t *testing.T) {
	m := newMockup()
	m.useAdaptiveLayout()
	m.mockTaskPanelNavigation = true
	m.mockHideTaskBrief = true
	m.enableMockIssueList()
	counts, valid := m.mockIssueStateCounts()
	if !valid || m.statusFilter != "未完成" || counts["未完成"] == 0 || counts["已完成"] == 0 ||
		len(m.taskRows()) != counts["未完成"] {
		t.Fatalf("default List must show only Open tasks: status=%s counts=%v", m.statusFilter, counts)
	}
	p := ui.NewTester(m.view, 1190, 730)

	click(t, p, "搜索任务")
	p.Type("更新退款状态说明")
	if counts, valid := m.mockIssueStateCounts(); !valid || counts["全部状态"] != 1 || counts["已完成"] != 1 {
		t.Fatalf("unexpected query counts: %v", counts)
	}
	if len(m.taskRows()) != 0 || !p.HasText("没有符合条件的任务") {
		t.Fatal("default Open should exclude the completed issue")
	}
	click(t, p, "已完成 1")
	if m.statusFilter != "已完成" || len(m.taskRows()) != 1 {
		t.Fatal("status filter did not preserve the matching issue")
	}
	if !p.HasText("refund") || !p.HasText("documentatio…") {
		t.Fatal("wide List should show both tags and shorten the long label")
	}
	click(t, p, "标签")
	if err := p.ChooseMenuItem("documentation"); err != nil {
		t.Fatal(err)
	}
	if m.mockIssueFilters[mockIssueLabel] != "documentation" || len(m.taskRows()) != 1 {
		t.Fatal("label menu must narrow the current query")
	}
	click(t, p, "更新退款状态说明")
	if !m.inspector || m.taskSelection != "deploy" {
		t.Fatalf("row action did not open the existing task detail: %q", m.taskSelection)
	}
	click(t, p, "视图")
	if m.useMockIssueList() || !p.HasText("全部任务") {
		t.Fatal("View should keep its own named-view picker")
	}
	click(t, p, "列表")
	p.SetSize(680, 580)
	if !m.useMockIssueList() || m.statusFilter != "已完成" || len(m.taskRows()) != 1 || m.taskSelection != "deploy" {
		t.Fatal("compact List should restore its query and status")
	}
	if !p.HasText("refund") || !p.HasText("+1") {
		t.Fatal("compact List should show one tag and an overflow count")
	}
}

func TestMockIssueListCombinedFilters(t *testing.T) {
	m := newMockup()
	m.objects = append(m.objects, loadExtendedTasks()...)
	m.useAdaptiveLayout()
	m.mockTaskPanelNavigation = true
	m.mockHideTaskBrief = true
	m.enableMockIssueList()
	p := ui.NewTester(m.view, 680, 580)

	choose := func(button string, path ...string) {
		t.Helper()
		click(t, p, button)
		if err := p.ChooseMenuItem(path...); err != nil {
			t.Fatal(err)
		}
	}
	choose("来源", "支付发布")
	choose("标签", "refund")
	choose("经办人", "lin")
	rows := m.taskRows()
	counts, valid := m.mockIssueStateCounts()
	if !valid || len(rows) == 0 || counts["未完成"] != len(rows) ||
		!p.HasText("标签 · refund") || !p.HasText("经办人 · lin") || p.HasText("更多筛选") {
		t.Fatalf("combined filters should show matching Open tasks: rows=%v counts=%v", rows, counts)
	}
	for _, row := range rows {
		if m.objects[row].ConnectionID != "team" || !m.matchesMockIssueFilters(m.objects[row]) {
			t.Fatalf("unexpected matching task: %s", m.objects[row].ID)
		}
	}
	choose("经办人 · lin", "任意值")
	if m.mockIssueFilters[mockIssueAssignee] != "" || m.mockIssueFilters[mockIssueLabel] != "refund" ||
		m.sourceFilterID != "team" || m.statusFilter != "未完成" || len(m.taskRows()) < len(rows) {
		t.Fatal("clearing Assignee should retain the other filters")
	}
	choose("标签 · refund", "任意值")
	if m.mockIssueFilters[mockIssueLabel] != "" || m.sourceFilterID != "team" {
		t.Fatal("clearing Labels should retain the source")
	}
	choose("来源：支付发布", "全部来源")
	if m.sourceFilterID != "" || m.statusFilter != "未完成" {
		t.Fatal("clearing Source should retain Open")
	}
	choose(taskSortLabel(m.taskSort), "最近变化 · 降序")
	if m.taskSort.Column != "updated" || !m.taskSort.Descending {
		t.Fatal("sort menu did not apply its order")
	}
	click(t, p, "搜索任务")
	p.Type("no matching issue on this list")
	if len(m.taskRows()) != 0 || !p.HasText("没有符合条件的任务") {
		t.Fatal("incompatible filters should show zero matches")
	}
	click(t, p, "清除筛选")
	if m.mockIssueFilters != (mockIssueFilters{}) || m.statusFilter != "全部状态" || len(m.taskRows()) != len(m.objects) {
		t.Fatal("clear filters should restore all tasks")
	}
	click(t, p, "视图", "列表")
	if m.statusFilter != "全部状态" || len(m.taskRows()) != len(m.objects) {
		t.Fatal("switching panels should preserve All")
	}
}
