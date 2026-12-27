package workbench

import (
	"strings"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

func TestSyncOverviewCalendarAndOutcomes(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 3, 7, 0, 0, 0, 0, loc)
	at := base.AddDate(0, 0, 2).Add(time.Hour)
	if syncSlot(base, at.UTC()) != 49 {
		t.Fatal("local day shifted by DST")
	}
	elapsed := int64(287)
	rows := []common.WorkbenchSyncRun{
		{StartedAt: base.Add(-time.Second), Status: "failed"},
		{StartedAt: at, Status: "success", DurationMS: &elapsed, Changed: 7},
		{StartedAt: at, Status: "running"},
		{StartedAt: at, Status: "auth_required"},
		{StartedAt: at, Status: "cancelled"},
		{StartedAt: at.Add(time.Hour), Status: "failed"},
	}
	grid, total, p95 := aggregateSync(rows, base, 50)
	if grid[49].runs != 4 || total.failed != 1 || total.succeeded != 1 || total.changed != 7 || p95 != elapsed {
		t.Fatalf("bad run summary: %+v %+v %d", grid[49], total, p95)
	}
	_, _, empty := aggregateSync(nil, base, 168)
	if durationText(nil) != "—" || durationText(&empty) != "—" {
		t.Fatal("missing duration shown as measured")
	}
}

func TestSyncMonitorLabels(t *testing.T) {
	old := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(old) })
	for _, tc := range []struct {
		english                   bool
		cancelled, manual, denied string
	}{
		{false, "已取消", "手动", "权限不足"},
		{true, "Cancelled", "Manual", "Access denied"},
	} {
		englishUI.Store(tc.english)
		m := connectorUIFixture()
		m.navigate(connectionsPage)
		now := time.Date(2026, 12, 26, 12, 15, 0, 0, time.Local)
		v := &syncView{asOf: now, slot: -1, rows: []common.WorkbenchSyncRun{
			{ID: "run1", ScopeID: "pay", Status: "cancelled", Trigger: "manual", StartedAt: now},
			{ID: "run2", ScopeID: "ops", Status: "access_denied", StartedAt: now},
		}}
		m.monitor = syncMonitor{kind: managedGitHub, tabs: map[string]*syncView{managedGitHub: v}}
		p := ui.NewTester(m.view, 1190, 730)
		if connectorLabel(githubIssues) != "GitHub Issues" || !p.HasText(tc.cancelled) {
			t.Fatal("the source and latest sync should use display names")
		}
		prefix := tr("同步详情 ") + "12/26 12:15 · "
		if _, ok := p.AccessByRole(ui.RoleButton, prefix+tc.denied+" · example/ops"); !ok {
			t.Fatal("each sync row should identify its status and scope")
		}
		click(t, p, prefix+tc.cancelled+" · example/pay")
		if v.detail != "run1" || !strings.Contains(strings.Join(p.Texts(), "\n"), tc.manual) {
			t.Fatal("the selected sync should show its localized trigger")
		}
	}
}

func TestHostedMonitorNoSyntheticRuns(t *testing.T) {
	old := englishUI.Swap(false)
	defer englishUI.Store(old)
	for _, width := range []int{680, 860, 1190} {
		m := connectorUIFixture()
		m.navigate(connectionsPage)
		now := time.Now()
		v := &syncView{asOf: now, slot: -1, failedRead: true}
		m.monitor = syncMonitor{kind: managedGitHub, tabs: map[string]*syncView{managedGitHub: v}}
		p := ui.NewTester(m.view, width, 580)
		if !p.HasText("同步热力图") || !p.HasText("无法读取同步记录，请刷新重试") || p.HasText("最近同步成功") {
			t.Fatal(width, p.Texts())
		}
		v.failedRead = false
		v.rows = []common.WorkbenchSyncRun{{ID: "run1", Status: "running", StartedAt: now}}
		p.Frame()
		if !p.HasText("同步中") {
			t.Fatal(width, p.Texts())
		}
		click(t, p, "同步详情 "+now.Format("01/02 15:04")+" · 同步中")
		if v.detail != "run1" {
			t.Fatal("run details did not expand")
		}
		click(t, p, "管理连接", "返回同步观测")
		if m.monitor.manage {
			t.Fatal("management did not return")
		}
	}
}

func TestHostedListCustomLabelsAndSort(t *testing.T) {
	m := hostedTaskListFixture(t)
	q := &m.taskList
	q.toggleLabel("release")
	q.toggleLabel(`owner "A"`)
	q.assignee = "sam"
	if got := m.taskListInput().Expression; got != `("release" in task.labels || "owner \"A\"" in task.labels) && "sam" in task.assignees` {
		t.Fatal(got)
	}
	q.matchAll = true
	if strings.Contains(m.taskListInput().Expression, " || ") {
		t.Fatal("all-label mode did not apply")
	}
	q.toggleLabel("release")
	if q.label != `owner "A"` {
		t.Fatal(q.label)
	}
	q.clearFilters()
	if m.taskListInput().Expression != "" || q.matchAll {
		t.Fatal("old labels remained")
	}
	m.layout.listWidth = 940
	p := ui.NewTester(m.issueHeader, 940, 60)
	click(t, p, tr("截止日"))
	if m.taskListInput().Display.SortBy != taskListSortFields["due"] {
		t.Fatal(m.taskSort)
	}
	click(t, p, tr("截止日"))
	if !m.taskListInput().Display.Descending {
		t.Fatal("sort direction not reversed")
	}
}

func TestHostedNewChatHintsOnlyDraft(t *testing.T) {
	m := newConversationTestModel(&conversationRemote{})
	group := m.conversationGroup(workbenchConversationScope)
	group.recent.loaded = true
	group.newDraft()
	p := ui.NewTester(m.storedNowConversation, 680, 580)
	click(t, p, tr("安排今天"))
	if group.active.thread.draft == "" || m.conversations.run != nil || group.active.thread.lookupTasks {
		t.Fatal("hint should only populate a draft")
	}
	if p.HasText(tr("待我评审的 GitHub PR")) {
		t.Fatal("reviews shown in draft")
	}
}

func TestHostedSettingsNavigationAndShortcuts(t *testing.T) {
	old := englishUI.Swap(false)
	defer englishUI.Store(old)
	m := newFramework()
	m.hosted = true
	for _, width := range []int{520, 750} {
		m.settingsTab = 0
		p := ui.NewTester(m.settings, width, 420)
		click(t, p, "快捷键")
		if m.settingsTab != 3 || !p.HasText("工作台") {
			t.Fatal(p.Texts())
		}
		click(t, p, "搜索快捷键")
		p.Type("unmatched-query-unique")
		if !p.HasText("没有匹配项，试试其他关键词。") {
			t.Fatal(p.Texts())
		}
		m.shortcutSearch = ""
		click(t, p, "AI 助理")
		if m.settingsTab != aiPreferenceTab {
			t.Fatal(m.settingsTab)
		}
		m.delegation.password = "unsaved"
		click(t, p, "系统提示")
		if m.settingsTab != 1 || m.delegation.password != "" {
			t.Fatal("switching panes must clear the credential draft")
		}
	}
}
