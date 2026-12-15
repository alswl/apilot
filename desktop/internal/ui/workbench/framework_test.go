package workbench

import (
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestEmptyFrameworkNavigationAndConnectorScaffolds(t *testing.T) {
	m := newFramework()
	m.useAdaptiveLayout()
	preview := ui.NewTester(m.view, 680, 580)

	for index := range pages {
		page := pageTitle(index)
		click(t, preview, page)
		if m.page != index {
			t.Fatalf("selected page %d, want %s (%d)", m.page, page, index)
		}
	}
	if !preview.HasText("暂无用量数据") || preview.HasText("最近 7 天 · 演示数据") {
		t.Fatal("empty workbench should show an honest usage state")
	}
	if !preview.HasText("有模型请求或同步记录后，会在这里显示用量。") {
		t.Fatal("usage should explain when data becomes available")
	}
	click(t, preview, "定时任务")
	if !preview.HasText("在 Apilot 默认模式中管理定时任务和运行历史。") {
		t.Fatal("scheduled tasks should explain where to find existing automation")
	}
	click(t, preview, "AI")
	if !preview.HasText("暂无简报") || !preview.HasText("来源同步后，AI 会汇集值得关注的变化。") {
		t.Fatal("Now should explain what powers the brief")
	}
	click(t, preview, "查看连接器")
	if m.page != connectionsPage {
		t.Fatal("the Now action should open the connector list")
	}
	click(t, preview, "任务")
	if !preview.HasText("暂无任务") || !preview.HasText("任务会在来源同步后出现在这里。") {
		t.Fatal("the task list should explain how it fills")
	}
	click(t, preview, "查看连接器")
	if m.page != connectionsPage {
		t.Fatal("the empty task action should open the connector list")
	}
	click(t, preview, "任务", "问助理")
	if !m.assistantOpen || !preview.HasText("助理尚未接入") || !preview.HasText("接入推理服务后，可在这里提问。") {
		t.Fatal("empty workbench should explain what the assistant needs")
	}
	preview.Key(0, ui.KeyEscape)
	if m.assistantOpen || m.page != tasksPage || len(m.objects) != 0 {
		t.Fatal("closing the assistant should return to the empty task list")
	}

	click(t, preview, "连接")
	if !preview.HasText("通过齿轮查看配置。同步尚未接入，配置只在本次运行中保留。") {
		t.Fatal("connection scaffolds should explain what can be configured and what lasts")
	}
	for _, scaffold := range []struct {
		kind, name, field string
	}{
		{common.WorkbenchGitHubRepository, "GitHub", "仓库"},
		{obsidianTasks, "Obsidian Tasks", "Vault 路径"},
	} {
		conn := m.connectionByID(scaffold.kind)
		if conn == nil || conn.Status != "未接入" || conn.Writable {
			t.Fatalf("%s should start disconnected and read-only, got %+v", scaffold.name, conn)
		}
		click(t, preview, "连接配置 · "+scaffold.name)
		if !preview.HasText(scaffold.field) {
			t.Fatalf("%s is missing the configuration field %q", scaffold.name, scaffold.field)
		}
		click(t, preview, "取消")
		m.syncConnection(conn, func(_ time.Duration, _ func()) {
			t.Fatalf("%s scaffold started a simulated sync", scaffold.name)
		})
		if m.syncAttempts[conn.ID] != 0 || len(m.syncLogs[conn.ID]) != 0 {
			t.Fatalf("%s scaffold recorded a sync", scaffold.name)
		}
	}

	previousLanguage := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	for _, size := range [][2]int{{680, 580}, {1190, 730}} {
		preview.SetSize(size[0], size[1])
		click(t, preview, "Tasks")
		if !preview.HasText("No tasks yet") {
			t.Fatalf("missing English task guidance at %v", size)
		}
		click(t, preview, "View Connectors")
		if m.page != connectionsPage {
			t.Fatalf("English guidance did not open the connector list at %v", size)
		}
	}
}

func TestLiveWorkbenchProjectsReadOnlyTasks(t *testing.T) {
	m := newFramework()
	m.live = services.NewRemote("")
	m.useAdaptiveLayout()
	local := common.WorkbenchSnapshot{WorkbenchConnection: common.WorkbenchConnection{ID: "local", Name: "Vault", Kind: obsidianTasks, Mode: "local"}}
	mock := common.WorkbenchSnapshot{WorkbenchConnection: common.WorkbenchConnection{ID: "mock", Name: "Example", Kind: githubIssues, Mode: "mock", Repository: "alswl/issues"}}
	task := sourceObject{ID: "note", ConnectionID: "local", Kind: obsidianTasks, Mode: "local", State: "open", Title: "本地任务", Locator: "Work/Notes.md:2"}
	issue := sourceObject{ID: "issue", ConnectionID: "mock", Kind: githubIssues, Mode: "mock", State: "done", Title: "Fixture issue", NativeID: "101"}
	m.applyLive([]common.WorkbenchSnapshot{local, mock}, []sourceObject{task, issue})
	preview := ui.NewTester(m.view, 1190, 730)
	click(t, preview, "任务")
	if !preview.HasText(task.Title) || !preview.HasText(issue.Title) || !preview.HasText("模拟数据") {
		t.Fatal("tasks or source marker missing from production list")
	}
	if m.editableSource(task) || m.editableSource(issue) {
		t.Fatal("synced objects must be read-only")
	}
	m.taskSelection = task.ID
	m.search = "本地"
	m.applyLive([]common.WorkbenchSnapshot{local, mock}, []sourceObject{task, issue})
	if m.taskSelection != task.ID || m.search != "本地" {
		t.Fatal("refresh lost task context")
	}
	m.applyLive([]common.WorkbenchSnapshot{local, mock}, []sourceObject{issue})
	if m.taskSelection != "" || m.search != "本地" {
		t.Fatal("removed task should clear selection and retain filter")
	}
}

func TestHostedWorkbenchUsesAutomationAndSettingsPanels(t *testing.T) {
	m := newFramework()
	m.useAdaptiveLayout()
	m.hostPanels = HostPanels{
		Automation: func(c *ui.Context) { ui.Text(c, "Live automation panel") },
		PreferencePanels: []PreferencePanel{
			{Title: func() string { return "Automation" }, View: func(c *ui.Context, _ *mygo.Window) { ui.Text(c, "Automation preferences") }},
			{Title: func() string { return "Command Line" }, View: func(c *ui.Context, _ *mygo.Window) { ui.Text(c, "CLI installer") }},
		},
	}
	for _, size := range [][2]int{{680, 580}, {1190, 730}} {
		view := ui.NewTester(m.view, size[0], size[1])
		click(t, view, tr("定时任务"))
		if !view.HasText("Live automation panel") {
			t.Fatal(view.Texts())
		}
	}
	preferences := ui.NewTester(m.settings, 620, 480)
	click(t, preferences, "Automation")
	if !preferences.HasText("Automation preferences") {
		t.Fatal(preferences.Texts())
	}
	click(t, preferences, "Command Line")
	if !preferences.HasText("CLI installer") {
		t.Fatal(preferences.Texts())
	}
}
