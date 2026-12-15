package workbench

import (
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

func TestLiveAssistantTerminalRepaintsAfterMissedInvalidation(t *testing.T) {
	m := newFramework()
	m.hosted = true
	m.useAdaptiveLayout()
	m.devDelegation = &devDelegationScenario{}
	m.delegation.provider = common.WorkbenchBYOKStatus{State: "configured", ConfigVersion: "fixture-version", Provider: "fixture", Model: "fixture-model"}
	m.page = tasksPage
	m.objects = []sourceObject{{ID: "fixture-task", Kind: common.WorkbenchObsidianTasks, Title: "Synthetic task", State: "open"}}
	m.openTask(0)
	m.taskDetailUI("fixture-task").tab = taskAssistantTab
	thread := m.assistantThreadFor(0)
	entry := taskAssistantEntry(&m.objects[0], thread, false)
	entry.thread.turns = []assistantTurn{{question: "First question", reply: "First response"}}
	entry.thread.draft = "Follow-up"
	active := &liveAssistantRun{entry: entry, stop: make(chan struct{})}
	m.liveAssistantRun = active

	frames := 0
	view := ui.NewTester(func(c *ui.Context) {
		frames++
		m.layoutTaskDetail(c)
	}, 850, 620)
	if !view.HasText(tr("正在等待助理回复…")) {
		t.Fatal("pending frame did not show Waiting")
	}
	m.finishLiveAssistant(active, "Follow-up", &thread.scroll, common.WorkbenchBYOKRun{ID: "fixture-run-2", Status: "succeeded", Reply: "Second response"}, nil)
	if m.liveAssistantRun != nil || len(entry.thread.turns) != 2 || entry.thread.draft != "" {
		t.Fatal("completion did not update the model")
	}
	// Model a lost native completion invalidation: do not request a frame
	// here. Only timers already scheduled by the painted view can wake it.
	view.Advance(time.Second)
	if view.HasText(tr("正在等待助理回复…")) || !view.HasText("Second response") {
		t.Fatal("terminal model applied, but the panel still shows its waiting frame")
	}
	if _, found := view.Find(tr("发送")); !found {
		t.Fatal("repaint did not restore the composer")
	}
	repainted := frames
	view.Advance(2 * time.Second)
	if frames != repainted {
		t.Fatal("assistant kept scheduling frames after terminal state")
	}
}
