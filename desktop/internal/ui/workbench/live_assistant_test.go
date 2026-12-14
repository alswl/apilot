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
	config := common.WorkbenchBYOKStatus{State: "configured", Provider: "fixture", Endpoint: "https://fixture.example/v1", Model: "fixture-model"}
	for _, entry := range []assistantEntry{
		{thread: m.nowSession().liveThread()},
		{thread: &m.assistantThreadFor(0).live, taskID: m.objects[0].ID},
		{thread: &m.assistantThreadFor(1).live, taskID: m.objects[1].ID},
	} {
		for i, question := range []string{"Remember this marker", "What was it?"} {
			entry.thread.draft = question
			input, trimmed, ok := entry.thread.request(question, entry.taskID)
			if !ok || trimmed || !input.AllowEgress || input.Purpose != "assistant_chat" || input.ObjectID != entry.taskID || len(input.Messages) != 2*i+1 {
				t.Fatalf("unexpected input for entry %q: %+v", entry.taskID, input)
			}
			if i == 1 && (input.Messages[0].Role != "user" || input.Messages[1] != (common.AssistantMessage{Role: "assistant", Content: "Synthetic marker"})) {
				t.Fatalf("second turn lost the previous reply: %+v", input.Messages)
			}
			active := &liveAssistantRun{entry: entry, stop: make(chan struct{})}
			m.liveAssistantRun = active
			fixture := assistantFixtureCall(func(method string, value any) (json.RawMessage, error) {
				switch method {
				case "workbench.byok.status":
					return json.Marshal(config)
				case "workbench.byok.start":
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
			if len(entry.thread.turns) != i+1 || entry.thread.draft != "" {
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
	config := common.WorkbenchBYOKStatus{State: "configured"}
	cancelled := false
	caller := assistantFixtureCall(func(method string, value any) (json.RawMessage, error) {
		switch method {
		case "workbench.byok.status":
			return json.Marshal(config)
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
	input, _, _ := entry.thread.request(entry.thread.draft, "")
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
	input, trimmed, ok := thread.request(boundary, "")
	if !ok || !trimmed || len(input.Messages) != 5 {
		t.Fatalf("unexpected bounded history: count=%d trimmed=%v valid=%v", len(input.Messages), trimmed, ok)
	}
	if _, _, ok := thread.request(boundary+"a", ""); ok {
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
		if !m.delegation.settingsOpen {
			t.Fatal("Now did not open existing provider settings")
		}
		m.delegation.settingsOpen = false
		m.delegation.provider = common.WorkbenchBYOKStatus{State: "configured", Provider: "fixture", Model: "fixture-model"}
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
		if !m.delegation.settingsOpen || !m.delegation.settingsInPreferences {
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
}

func TestLiveAssistantTaskDetailEntry(t *testing.T) {
	m := newFramework()
	m.hosted = true
	m.useAdaptiveLayout()
	m.devDelegation = &devDelegationScenario{}
	m.delegation.provider = common.WorkbenchBYOKStatus{State: "configured", Provider: "fixture", Model: "fixture-model"}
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
		if !view.HasText(fmt.Sprintf(tr(label), "fixture · fixture-model")) {
			t.Fatalf("incorrect egress help for %s", item.ID)
		}
	}
}
