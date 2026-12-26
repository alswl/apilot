package workbench

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSettingsLanguageAndTabs(t *testing.T) {
	previous := englishUI.Load()
	englishUI.Store(false)
	t.Cleanup(func() { englishUI.Store(previous) })

	m := newMockup()
	m.applyLocale = func(tag string) { englishUI.Store(tag == "en") }
	p := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { m.settings(c) })
	}, 580, 470)
	click(t, p, "界面语言", "English")
	if m.languageChoice != "en" || !p.HasText("General") {
		t.Fatal("choosing English should immediately translate the settings tabs")
	}
	click(t, p, "Assistant")
	if m.settingsTab != 1 || !p.HasText("Default model") {
		t.Fatal("assistant settings should have their own tab")
	}
	click(t, p, "General", "Display language", "简体中文")
	if m.languageChoice != "zh-Hans" || !p.HasText("常规") {
		t.Fatal("choosing Simplified Chinese should translate the current settings window")
	}
}

func TestNowSessionsKeepDraftsAndUseFlatSidebar(t *testing.T) {
	m := newMockup()
	m.useAdaptiveLayout()
	p := ui.NewTester(m.view, 1190, 730)
	click(t, p, "每日简报", "追问这份简报")
	p.Type("先核对退款")
	click(t, p, "新建会话")
	if m.nowSessionIndex != 2 || m.nowSession().draft != "" || len(m.nowSession().turns) != 0 {
		t.Fatal("a new session should start with its own empty draft and history")
	}
	p.Type("看看发布进度")
	p.Key(0, ui.KeyEnter)
	if len(m.nowSession().turns) != 1 || m.nowSession().title != "看看发布进度" {
		t.Fatal("the new session should open with the composer focused and take its title from the first message")
	}
	click(t, p, "每日简报")
	if m.nowSession().draft != "先核对退款" || len(m.nowSession().turns) != 0 {
		t.Fatal("switching back should restore the briefing draft and its own history")
	}
	click(t, p, "收起 AI 会话")
	if p.HasText("每日简报") && p.HasText("发布检查") {
		t.Fatal("collapsing Now should hide the session list")
	}
	click(t, p, "展开 AI 会话")
	if p.HasText("展开会话来源 · 每日简报") || !p.HasText("发布检查") {
		t.Fatal("the expanded sidebar should list sessions without nesting task links")
	}
}

func TestAIPresentationInBothLanguages(t *testing.T) {
	previous := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(previous) })

	for _, locale := range []struct {
		name, brief, composer, collapse, expand, back, library string
	}{
		{"zh-Hans", "每日简报", "追问这份简报", "收起 AI 会话", "展开 AI 会话", "返回 AI", "所有会话"},
		{"en", "Daily briefing", "Ask about this briefing", "Collapse AI conversations", "Expand AI conversations", "Back to AI", "All conversations"},
	} {
		t.Run(locale.name, func(t *testing.T) {
			englishUI.Store(locale.name == "en")
			m := newMockup()
			m.useAdaptiveLayout()
			p := ui.NewTester(m.view, 1190, 730)
			click(t, p, "AI")
			if m.page != nowPage || !p.HasText(locale.brief) {
				t.Fatal("AI should open the daily briefing")
			}
			click(t, p, locale.collapse, locale.expand, locale.composer)
			p.Key(0, ui.KeyEscape)
			if !p.Focused("AI") {
				t.Fatal("Escape from the composer should return focus to AI")
			}
			p.Key(0, ui.KeyEnter)
			if m.page != nowPage || m.nowLibraryOpen {
				t.Fatal("activating the focused AI sidebar entry should open the current conversation")
			}
			click(t, p, locale.back)
			if !m.nowLibraryOpen || !p.HasText(locale.library) {
				t.Fatal("the named AI breadcrumb should open the existing conversation library")
			}
		})
	}
}

func TestWorkspaceAssistantModalAndSyncStatus(t *testing.T) {
	m := newMockup()
	m.useAdaptiveLayout()
	p := ui.NewTester(m.view, 1190, 730)
	click(t, p, "验证老订单退款", "问助理")
	if !m.assistantOpen || m.assistantContext != 0 {
		t.Fatal("the toolbar assistant should open a dialog for the selected task")
	}
	p.Type("当前是什么状态？")
	p.Key(0, ui.KeyEnter)
	if thread := m.assistantThreadFor(0); len(thread.turns) != 1 || thread.turns[0].question != "当前是什么状态？" {
		t.Fatal("the dialog should focus its composer and record the reply in the task conversation")
	}
	click(t, p, "关闭助理")
	if m.assistantOpen || m.taskSelection != "refund" || !p.Focused("问助理") {
		t.Fatal("closing the dialog should restore the opener and leave the task selected")
	}
	click(t, p, "2 个来源已同步")
	if m.page != connectionsPage || !p.HasText("GitHub") || !p.HasText("Obsidian Tasks") || !p.HasText("能力") {
		t.Fatal("the sync status should lead to both connectors with visible metadata")
	}
	var finish func()
	m.syncConnection(&m.connectionsData[0], func(_ time.Duration, complete func()) { finish = complete })
	p.Frame()
	if !p.HasText("正在同步 1 个来源") {
		t.Fatal("the footer should show a pending sync")
	}
	finish()
	p.Frame()
	if !p.HasText("2 个来源已同步") {
		t.Fatal("the footer should update after sync completion")
	}
	click(t, p, "用量")
	if m.page != usagePage || !p.HasText("输入与输出 Token") {
		t.Fatal("the usage destination should show the model charts")
	}
	click(t, p, "会话")
	if !p.HasText("按会话或入口的 Token") {
		t.Fatal("the sessions tab should show session-attributed metrics")
	}
	click(t, p, "同步")
	if !p.HasText("按连接失败次数") {
		t.Fatal("the sync tab should show connector charts")
	}
	click(t, p, "问助理")
	if !m.assistantOpen || m.assistantContext != -1 {
		t.Fatal("the assistant should open the current Now conversation when no task is selected")
	}
	p.Key(0, ui.KeyEscape)
	if m.assistantOpen || m.page != usagePage || !p.Focused("问助理") {
		t.Fatal("Escape should restore the toolbar assistant on the current page")
	}
	p.Key(0, ui.KeySpace)
	if !m.assistantOpen {
		t.Fatal("Space should reopen the assistant after Escape")
	}
}

func TestNowConversationThresholdAndLibrary(t *testing.T) {
	m := newMockup()
	m.useAdaptiveLayout()
	for len(m.nowSessions) < nowRecentLimit {
		m.newNowSession()
		m.nowSession().turns = []nowTurn{{prompt: "示例会话"}}
	}
	p := ui.NewTester(m.view, 1190, 730)
	if !m.nowSessionsHidden || !p.HasText("所有会话") {
		t.Fatal("ten conversations should collapse the recent group and expose the library")
	}
	m.newNowSession()
	p.Frame()
	click(t, p, "展开 AI 会话")
	if p.HasText("发布检查") {
		t.Fatal("older conversations should be outside the ten recent sidebar entries")
	}
	click(t, p, "所有会话", "搜索会话")
	p.Type("GitHub 工单")
	click(t, p, "发布检查")
	if m.nowLibraryOpen || m.nowSessionIndex != 1 || len(m.nowSession().turns) != 1 {
		t.Fatal("the library should find and reopen the original conversation by message text")
	}
}

func TestNewConversationReusesEmptyDraft(t *testing.T) {
	m := newMockup()
	m.useAdaptiveLayout()
	p := ui.NewTester(m.view, 1190, 730)
	click(t, p, "新建会话", "新建会话")
	if len(m.nowSessions) != 3 || m.nowSessionIndex != 2 {
		t.Fatal("repeated New Conversation should reuse the empty session")
	}
	p.Type("尚未发送的草稿")
	click(t, p, "新建会话")
	if len(m.nowSessions) != 4 || m.nowSessions[2].draft != "尚未发送的草稿" {
		t.Fatal("New Conversation should retain a non-empty draft")
	}
}
