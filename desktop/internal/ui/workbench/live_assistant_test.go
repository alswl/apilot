package workbench

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/server"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/egoist/mygo/ui"
)

type assistantFixtureCall func(string, any) (json.RawMessage, error)

func (f assistantFixtureCall) Call(method string, input any) (json.RawMessage, error) {
	return f(method, input)
}

func TestLiveAssistantHistoryByEntry(t *testing.T) {
	m := newFramework()
	m.objects = []sourceObject{
		{ID: "obsidian-task", Kind: common.WorkbenchObsidianTasks},
		{ID: "other-task", Kind: common.WorkbenchLocal},
	}
	config := common.WorkbenchBYOKStatus{State: "configured", ConfigVersion: "fixture-version", Provider: "fixture", Endpoint: "https://fixture.example/v1", Model: "fixture-model"}
	for _, entry := range []assistantEntry{
		{thread: m.nowSession().liveThread()},
		{thread: &m.globalAssistant, dialog: true},
		taskAssistantEntry(&m.objects[0], m.assistantThreadFor(0), false),
		taskAssistantEntry(&m.objects[0], m.assistantThreadFor(0), true),
		taskAssistantEntry(&m.objects[1], m.assistantThreadFor(1), false),
		taskAssistantEntry(&m.objects[1], m.assistantThreadFor(1), true),
	} {
		for i, question := range []string{"Remember this marker", "What was it?"} {
			entry.thread.draft = question
			entry.thread.lookupTasks = i == 1
			input, trimmed, ok := entry.request(question)
			if !ok || trimmed || !input.AllowEgress || input.Purpose != "assistant_chat" || input.ObjectID != entry.objectID() || len(input.Messages) != 2*i+1 {
				t.Fatalf("unexpected input for entry %q: %+v", entry.taskID, input)
			}
			if i == 1 && (input.Messages[0].Role != "user" || input.Messages[1] != (common.AssistantMessage{Role: "assistant", Content: "Synthetic marker"})) {
				t.Fatalf("second turn lost the previous reply: %+v", input.Messages)
			}
			active := &liveAssistantRun{entry: entry, stop: make(chan struct{})}
			m.liveAssistantRun = active
			fixture := assistantFixtureCall(func(method string, value any) (json.RawMessage, error) {
				switch method {
				case "workbench.byok.start":
					sent := value.(common.WorkbenchBYOKRunInput)
					if sent.ConfigVersion != config.ConfigVersion || sent.ObjectID != entry.objectID() || sent.AllowTaskLookup != (i == 1 && entry.taskID == "") {
						t.Fatalf("unexpected egress binding: %+v", sent)
					}
					return json.Marshal(common.WorkbenchBYOKRun{ID: "fixture-run", Status: "running"})
				case "workbench.byok.run":
					return json.Marshal(common.WorkbenchBYOKRun{ID: "fixture-run", Status: "succeeded", Reply: "Synthetic marker"})
				default:
					t.Fatalf("unexpected call: %s", method)
					return nil, nil
				}
			})
			run, err := runLiveAssistant(fixture, input, config, active.stop)
			m.finishLiveAssistant(active, question, &ui.ScrollState{}, run, err)
			if len(entry.thread.turns) != i+1 || entry.thread.draft != "" || entry.thread.lookupTasks {
				t.Fatal("successful result did not commit the turn")
			}
		}
	}
}

func TestLiveAssistantCancelAndStaleReply(t *testing.T) {
	m := newFramework()
	entry := assistantEntry{thread: m.nowSession().liveThread()}
	entry.thread.draft = "Keep this draft"
	active := &liveAssistantRun{entry: entry, stop: make(chan struct{})}
	m.liveAssistantRun = active
	config := common.WorkbenchBYOKStatus{State: "configured", ConfigVersion: "fixture-version"}
	cancelled := false
	caller := assistantFixtureCall(func(method string, value any) (json.RawMessage, error) {
		switch method {
		case "workbench.byok.start":
			m.openNowSession(1)
			return json.Marshal(common.WorkbenchBYOKRun{ID: "late-run", Status: "running"})
		case "workbench.byok.cancel":
			cancelled = value.(map[string]string)["id"] == "late-run"
			return json.Marshal(common.WorkbenchBYOKRun{ID: "late-run", Status: "cancelling"})
		default:
			t.Fatalf("unexpected call: %s", method)
			return nil, nil
		}
	})
	m.nowSessions = append(m.nowSessions, nowSession{})
	input, _, _ := entry.request(entry.thread.draft)
	_, err := runLiveAssistant(caller, input, config, active.stop)
	if err != nil || !cancelled {
		t.Fatalf("task switch did not cancel the run returned late: %v", err)
	}
	m.finishLiveAssistant(active, entry.thread.draft, &ui.ScrollState{}, common.WorkbenchBYOKRun{Status: "succeeded", Reply: "Late reply"}, nil)
	if len(entry.thread.turns) != 0 || len(m.nowSession().liveThread().turns) != 0 || entry.thread.draft != "Keep this draft" {
		t.Fatal("a late response changed visible history or lost the recoverable draft")
	}
	active = &liveAssistantRun{entry: entry, stop: make(chan struct{})}
	m.liveAssistantRun = active
	m.finishLiveAssistant(active, entry.thread.draft, &ui.ScrollState{}, common.WorkbenchBYOKRun{Status: "failed", Reply: "Partial output"}, nil)
	if entry.thread.problem == "" || len(entry.thread.turns) != 0 || entry.thread.draft == "" {
		t.Fatal("failed response did not preserve the draft and show an error")
	}
}

func TestLiveAssistantHistoryByteLimits(t *testing.T) {
	boundary := strings.Repeat("界", 2730) + "ab"
	thread := &liveAssistantThread{}
	for range 8 {
		thread.turns = append(thread.turns, assistantTurn{question: boundary, reply: boundary})
	}
	input, trimmed, ok := (assistantEntry{thread: thread}).request(boundary)
	if !ok || !trimmed || len(input.Messages) != 5 {
		t.Fatalf("unexpected bounded history: count=%d trimmed=%v valid=%v", len(input.Messages), trimmed, ok)
	}
	if _, _, ok := (assistantEntry{thread: thread}).request(boundary + "a"); ok {
		t.Fatal("accepted a multibyte message beyond 8 KiB")
	}
}

func TestLiveAssistantSurfaces(t *testing.T) {
	language := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(language) })
	for _, english := range []bool{false, true} {
		englishUI.Store(english)
		m := newFramework()
		m.hosted = true
		m.devDelegation = &devDelegationScenario{}
		m.page = nowPage
		now := ui.NewTester(m.nowChat, 680, 580)
		if !now.HasText(tr("请先配置提供商以使用助理。")) {
			t.Fatal("Now lacks unconfigured feedback")
		}
		click(t, now, tr("提供商设置"))
		if m.settingsTab != aiPreferenceTab {
			t.Fatal("Now did not open existing provider settings")
		}
		m.delegation.provider = common.WorkbenchBYOKStatus{State: "configured", ConfigVersion: "fixture-version", Provider: "fixture", Model: "fixture-model"}
		session := m.nowSession()
		session.liveThread().draft = "Synthetic question"
		m.liveAssistantRun = &liveAssistantRun{entry: assistantEntry{thread: session.liveThread()}, stop: make(chan struct{})}
		waiting := ui.NewTester(m.nowChat, 680, 580)
		if !waiting.HasText(tr("正在等待助理回复…")) {
			t.Fatal("Now lacks waiting feedback")
		}
		click(t, waiting, tr("取消请求"))
		waiting.Frame()
		if !waiting.HasText(tr("正在取消助理请求…")) {
			t.Fatal("Now lacks cancellation feedback")
		}

		m.liveAssistantRun = nil
		m.assistantPrompt = assistantPromptEditor{loaded: true, revision: 1, draft: "Synthetic prompt", saved: "Synthetic prompt"}
		m.settingsTab = 1
		settings := ui.NewTester(m.settings, 520, 420)
		if !settings.HasText(tr("助理系统提示")) {
			t.Fatal("settings lacks system prompt field")
		}
		click(t, settings, tr("提供商设置"))
		if m.settingsTab != aiPreferenceTab || !settings.HasText(tr("模型 ID")) {
			t.Fatal("settings did not open the provider editor in its window")
		}
	}
}

func TestLiveAssistantSettingsIPC(t *testing.T) {
	profile := t.TempDir()
	runtime, err := server.Open(profile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	c := services.NewRemote(runtime.SocketPath)
	initial, err := delegationCall[common.Settings](c, "settings.get", nil)
	if err != nil || initial.AssistantSystemPrompt != "" {
		t.Fatalf("initial settings: %v", err)
	}
	readSnapshot := func(c delegationCaller) (assistantPromptSnapshot, error) {
		return readAssistantPrompt(c, func(c delegationCaller) (common.Settings, error) {
			return delegationCall[common.Settings](c, "settings.get", nil)
		})
	}
	base, err := readSnapshot(c)
	if err != nil || base.prompt.EffectivePrompt == "" || base.prompt.SettingsRevision != initial.Revision {
		t.Fatalf("default effective prompt: %v", err)
	}
	updated, err := saveAssistantPrompt(c, initial.Revision, "合成提示")
	if err != nil || updated.AssistantSystemPrompt != "合成提示" {
		t.Fatalf("saved prompt: %v", err)
	}
	if _, err := saveAssistantPrompt(c, initial.Revision, "obsolete"); err == nil || common.ProtocolError(err).Code != "STALE_REVISION" {
		t.Fatalf("stale save: %v", err)
	}
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := server.Open(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	c = services.NewRemote(reopened.SocketPath)
	read, err := delegationCall[common.Settings](c, "settings.get", nil)
	if err != nil || read != updated {
		t.Fatalf("reopen settings: %v", err)
	}
	custom, err := readSnapshot(c)
	if err != nil || custom.prompt.EffectivePrompt == base.prompt.EffectivePrompt || !strings.Contains(custom.prompt.EffectivePrompt, "合成提示") || custom.prompt.SettingsRevision != read.Revision {
		t.Fatalf("persisted custom effective prompt: %v", err)
	}
	cleared, err := saveAssistantPrompt(c, read.Revision, "")
	if err != nil {
		t.Fatal(err)
	}
	initial.Revision = read.Revision + 1
	if cleared != initial {
		t.Fatal("clearing the prompt changed other settings")
	}
	read, err = delegationCall[common.Settings](c, "settings.get", nil)
	if err != nil || read != cleared {
		t.Fatalf("clear readback: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	afterRestore, err := server.Open(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer afterRestore.Close()
	restored, err := readSnapshot(services.NewRemote(afterRestore.SocketPath))
	if err != nil || restored.prompt.SettingsRevision != cleared.Revision || restored.prompt.EffectivePrompt != base.prompt.EffectivePrompt {
		t.Fatalf("effective default after restart: %v", err)
	}
	m := newFramework()
	m.hosted, m.settingsTab = true, 1
	m.live = services.NewRemote(afterRestore.SocketPath)
	m.assistantPrompt = assistantPromptEditor{loaded: true, effective: restored.prompt.EffectivePrompt, restored: true}
	for _, size := range [][2]int{{750, 550}, {520, 420}} {
		view := ui.NewTester(m.settings, size[0], size[1])
		if !view.HasText(tr("已恢复默认提示")) || !view.HasText(tr("有效系统提示")) {
			t.Fatalf("effective prompt missing at %v", size)
		}
	}
}

func TestLiveAssistantTaskDetailEntry(t *testing.T) {
	m := newFramework()
	m.hosted = true
	m.useAdaptiveLayout()
	m.devDelegation = &devDelegationScenario{}
	m.delegation.provider = common.WorkbenchBYOKStatus{State: "configured", ConfigVersion: "fixture-version", Provider: "fixture", Model: "fixture-model"}
	m.page = tasksPage
	m.objects = []sourceObject{
		{ID: "obsidian", Kind: common.WorkbenchObsidianTasks, Title: "Synthetic Obsidian task", State: "open"},
		{ID: "local", Kind: common.WorkbenchLocal, Title: "Synthetic Local task", State: "open"},
	}
	for i := range m.objects {
		item := m.objects[i]
		m.openTask(i)
		thread := &m.assistantThreadFor(i).live
		thread.turns = []assistantTurn{{question: "Synthetic question", reply: "Reply for " + item.ID}}
		view := ui.NewTester(m.layoutTaskDetail, 640, 560)
		click(t, view, tr("助理"))
		view.Frame()
		if !view.HasText(tr("助理仅提供文本回复。")) || !view.HasText("Reply for "+item.ID) {
			t.Fatalf("task assistant surface missing for %s: %v", item.ID, view.Texts())
		}
		entry := m.visibleLiveAssistant
		if entry.taskID != item.ID || entry.thread != thread {
			t.Fatalf("assistant bound to wrong task: %+v", entry)
		}
		label := "发送即允许将对话发送给 %s。"
		if item.Kind == common.WorkbenchObsidianTasks {
			label = "发送即允许将对话和任务标题、状态及位置发送给 %s。"
		}
		if !view.HasText(fmt.Sprintf(tr(label), "fixture · fixture-model")) || view.HasText(tr("允许本次查询工作台任务")) {
			t.Fatalf("incorrect egress help for %s", item.ID)
		}
	}
}

func TestLiveAssistantTaskLookupDisclosureAtWindowSizes(t *testing.T) {
	previous := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(previous) })
	for _, locale := range []struct {
		english              bool
		checkbox, disclosure string
	}{
		{false, "允许本次查询工作台任务", "查询会共享任务标题和状态、来源类型和临时编号。"},
		{true, "Allow task lookup for this message", "Lookup shares task titles and states, source types, and temporary source references."},
	} {
		englishUI.Store(locale.english)
		for _, size := range [][2]int{{680, 580}, {1190, 730}} {
			m := newFramework()
			m.hosted = true
			m.devDelegation = &devDelegationScenario{}
			m.delegation.provider = common.WorkbenchBYOKStatus{
				State: "configured", Endpoint: "https://fixture.example/v1", Model: "fixture-model", ConfigVersion: "fixture-version",
			}
			view := ui.NewTester(m.nowChat, size[0], size[1])
			click(t, view, locale.checkbox)
			view.Frame()
			if !view.HasText(locale.disclosure) {
				t.Fatalf("at %v missing %q in %v", size, locale.disclosure, view.Texts())
			}
		}
	}
}

func TestLiveAssistantGlobalFromTaskDetails(t *testing.T) {
	m := newFramework()
	m.hosted = true
	m.useAdaptiveLayout()
	m.devDelegation = &devDelegationScenario{}
	m.delegation.provider = common.WorkbenchBYOKStatus{State: "configured", ConfigVersion: "approved-version", Provider: "fixture", Endpoint: "https://fixture.example/v1", Model: "fixture-model"}
	m.page = tasksPage
	m.objects = []sourceObject{{ID: "obsidian-fixture", Kind: common.WorkbenchObsidianTasks, Title: "Synthetic Obsidian"}}
	m.openTask(0)
	view := ui.NewTester(m.view, 1190, 730)
	click(t, view, tr("问助理"))
	view.Frame()
	assertGlobal := func() {
		t.Helper()
		if !m.assistantOpen || m.visibleLiveAssistant.thread != &m.globalAssistant ||
			m.visibleLiveAssistant.taskID != "" || m.visibleLiveAssistant.objectID() != "" {
			t.Fatalf("global assistant from task detail is bound to task %q", m.visibleLiveAssistant.taskID)
		}
		if !view.HasText(fmt.Sprintf(tr("发送即允许将对话发送给 %s。"), "https://fixture.example/v1 · fixture-model")) ||
			!view.HasText(tr("允许本次查询工作台任务")) {
			t.Fatal("global assistant is missing its egress notice or optional task lookup")
		}
	}
	assertGlobal()
	if input, _, _ := m.visibleLiveAssistant.request("fixture"); input.AllowTaskLookup {
		t.Fatal("task lookup should start unchecked")
	}
	click(t, view, tr("允许本次查询工作台任务"))
	view.Frame()
	if input, _, _ := m.visibleLiveAssistant.request("fixture"); !input.AllowTaskLookup ||
		!view.HasText(tr("查询会共享任务标题和状态、来源类型和临时编号。")) {
		t.Fatal("checking task lookup did not authorize and disclose the additional fields")
	}

	m.assistantOpen, m.assistantTaskID = false, "obsidian-fixture"
	menu := m.windowMenu()
	menu.Submenu[len(menu.Submenu)-1].Click(nil, nil)
	view.Frame()
	assertGlobal()

	m.assistantOpen, m.assistantTaskID = false, "obsidian-fixture"
	for _, command := range m.activeCommands() {
		if command.id == "assistant.open" {
			command.run()
			view.Frame()
			assertGlobal()
			return
		}
	}
	t.Fatal("global assistant command missing")
}

func TestLiveAssistantInitialNowRetainsBriefGuidance(t *testing.T) {
	m := newFramework()
	m.hosted = true
	m.devDelegation = &devDelegationScenario{}
	m.page = nowPage
	view := ui.NewTester(m.nowChat, 680, 580)
	if !view.HasText(tr("暂无简报")) || !view.HasText(tr("来源同步后，AI 会汇集值得关注的变化。")) {
		t.Fatalf("empty Now lost its brief guidance: %v", view.Texts())
	}
}

func TestLiveAssistantSendsApprovedConfigVersion(t *testing.T) {
	approved := common.WorkbenchBYOKStatus{State: "configured", ConfigVersion: "approved-version", Endpoint: "https://old.example/v1", Provider: "fixture", Model: "fixture-model"}
	calls := 0
	fixture := assistantFixtureCall(func(method string, value any) (json.RawMessage, error) {
		switch method {
		case "workbench.byok.start":
			calls++
			if input := value.(common.WorkbenchBYOKRunInput); input.ConfigVersion != approved.ConfigVersion {
				t.Errorf("sent config version %q, want approved %q", input.ConfigVersion, approved.ConfigVersion)
			}
			return nil, common.Err("STALE_REVISION", "synthetic configuration rotation")
		default:
			t.Fatalf("unexpected request %s", method)
			return nil, nil
		}
	})
	thread := &liveAssistantThread{draft: "keep this"}
	input, _, _ := (assistantEntry{thread: thread}).request(thread.draft)
	_, err := runLiveAssistant(fixture, input, approved, make(chan struct{}))
	if err == nil || common.ProtocolError(err).Code != "STALE_REVISION" || calls != 1 {
		t.Fatalf("expected one rejected submission, got %d calls and %v", calls, err)
	}
}

func TestLiveAssistantStaleRefreshKeepsDraftUntilResend(t *testing.T) {
	m := newFramework()
	m.hosted = true
	approved := common.WorkbenchBYOKStatus{State: "configured", ConfigVersion: "approved-version", Endpoint: "https://fixture.example/old/v1", Model: "fixture-model"}
	replacement := approved
	replacement.ConfigVersion, replacement.Endpoint = "replacement-version", "https://fixture.example/new/v1"
	m.devDelegation = &devDelegationScenario{config: replacement}
	m.delegation.provider = approved
	entry := assistantEntry{thread: m.nowSession().liveThread()}
	entry.thread.draft = "Keep this draft"
	oldRevision := m.delegation.revision
	attempts := 0
	fixture := assistantFixtureCall(func(method string, value any) (json.RawMessage, error) {
		if method != "workbench.byok.start" {
			t.Fatalf("unexpected call %s", method)
		}
		attempts++
		got := value.(common.WorkbenchBYOKRunInput)
		if attempts == 1 {
			if got.ConfigVersion != approved.ConfigVersion {
				t.Fatalf("old approval changed before send: %q", got.ConfigVersion)
			}
			return nil, common.Err("STALE_REVISION", "fixture replaced approved target")
		}
		if got.ConfigVersion != replacement.ConfigVersion {
			t.Fatalf("resend used wrong binding: %q", got.ConfigVersion)
		}
		return json.Marshal(common.WorkbenchBYOKRun{ID: "new-run", Status: "succeeded", Reply: "synthetic answer"})
	})
	submit := func(config common.WorkbenchBYOKStatus) {
		active := &liveAssistantRun{entry: entry, stop: make(chan struct{})}
		m.liveAssistantRun = active
		prompt := entry.thread.draft
		input, _, _ := entry.request(prompt)
		run, err := runLiveAssistant(fixture, input, config, active.stop)
		m.finishLiveAssistant(active, prompt, &ui.ScrollState{}, run, err)
	}
	submit(approved)
	if m.delegation.provider.ConfigVersion != "" || m.delegation.revision == oldRevision ||
		entry.thread.draft != "Keep this draft" || len(entry.thread.turns) != 0 {
		t.Fatal("stale approval remained sendable or lost the original draft")
	}
	m.refreshDelegation()
	now := ui.NewTester(m.nowChat, 680, 580)
	if !now.HasText(fmt.Sprintf(tr("发送即允许将对话发送给 %s。"), replacement.Endpoint+" · "+replacement.Model)) ||
		!now.HasText(tr("提供商配置已变化，请确认后重试。")) || attempts != 1 || m.devDelegation.next != 0 {
		t.Fatalf("refresh should display the new target without retrying: %v", now.Texts())
	}
	submit(m.delegation.provider)
	if attempts != 2 || len(entry.thread.turns) != 1 || entry.thread.draft != "" {
		t.Fatal("an explicit second submission did not complete")
	}
}

func TestLiveAssistantTaskDialogHistoryIsolated(t *testing.T) {
	m := newFramework()
	m.hosted = true
	m.useAdaptiveLayout()
	m.devDelegation = &devDelegationScenario{}
	m.delegation.provider = common.WorkbenchBYOKStatus{State: "configured", ConfigVersion: "fixture-version", Provider: "fixture", Model: "fixture-model"}
	m.page = tasksPage
	m.objects = []sourceObject{
		{ID: "obsidian", Kind: common.WorkbenchObsidianTasks, Title: "Synthetic Obsidian", State: "open"},
		{ID: "local", Kind: common.WorkbenchLocal, Title: "Synthetic Local", State: "open"},
	}
	for i := range m.objects {
		object := &m.objects[i]
		m.openTask(i)
		thread := m.assistantThreadFor(i)
		thread.live.turns = []assistantTurn{{question: "inline question", reply: "inline-only"}}
		thread.dialogLive.turns = []assistantTurn{{question: "dialog question", reply: "dialog-only " + object.ID}}
		view := ui.NewTester(func(c *ui.Context) {
			m.layoutTaskDetail(c.Key("detail"))
			m.assistantDialog(c.Key("dialog"))
		}, 850, 620)
		click(t, view, tr("助理"), tr("在弹窗中询问此任务"))
		view.Frame()
		entry := m.visibleLiveAssistant
		if !m.assistantOpen || entry.taskID != object.ID || entry.thread != &thread.dialogLive || entry.thread == &thread.live {
			t.Fatalf("wrong task dialog history: %+v", entry)
		}
		wantID := ""
		if object.Kind == common.WorkbenchObsidianTasks {
			wantID = object.ID
		}
		input, _, _ := entry.request("next")
		if input.ObjectID != wantID || len(input.Messages) != 3 || input.Messages[1].Content != "dialog-only "+object.ID {
			t.Fatalf("dialog payload mixes context or history: %+v", input)
		}
		view.Key(0, ui.KeyEscape)
		if m.assistantOpen || !view.Focused(tr("在弹窗中询问此任务")) {
			t.Fatal("Escape must return to the task-specific assistant action")
		}
	}
}
