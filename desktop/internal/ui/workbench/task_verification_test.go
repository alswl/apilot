package workbench

import (
	"slices"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

func TestPendingSourceVerificationDisablesEditor(t *testing.T) {
	m := &mockup{connectionsData: []connection{{ID: "pay", Writable: true, Status: "同步正常", SourceKind: githubIssues}}}
	task := sourceObject{ID: "b", ConnectionID: "pay"}
	if !m.editableSource(task) {
		t.Fatal("confirmed task should be editable")
	}
	task.SourceVerificationPending = true
	if m.editableSource(task) {
		t.Fatal("pending task still exposes source editing")
	}
}

func TestPendingSourceVerificationKeepsNotesAndDropsSourceEvidence(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	task := m.objects[0]
	m.page = tasksPage
	m.taskSelection = task.ID
	m.inspector, m.selected = true, 0
	detail := m.taskDetailUI(task.ID)
	detail.tab = taskCommentsTab
	detail.annotationsLoaded = true
	detail.annotations = []common.WorkbenchAnnotation{{ID: "note", Body: "Keep my local note"}}
	detail.annotationID, detail.annotationBody = "draft", "Unsubmitted local note"
	detail.sourceOpen = true
	state := m.taskDescriptionState(&task, detail)
	m.connectorTaskEditor = &connectorTaskEditor{task: task, detail: detail}
	m.pendingTaskEdits[task.ID] = true
	m.taskResource, m.taskResourceOwner, m.taskResourceOpen = taskResource{Title: "Protected resource"}, task.ID, true
	m.connectorConflicts = map[string]common.WorkbenchTaskReceipt{
		task.ID: {Conflict: &common.WorkbenchFieldConflict{Action: "protected"}},
	}
	pending := task
	pending.SourceVerificationPending, pending.TargetVersion, pending.NativeID = true, "", ""
	candidate := slices.Clone(m.objects)
	candidate[0] = pending
	m.replaceLiveTasks(candidate)
	m.finishConnectorTaskSegment(task.ID, state, "", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "late source error"))
	m.finishLiveTaskToggle(task.ID, common.WorkbenchTaskReceipt{Reason: "late source payload"}, nil)
	if m.connectorTaskEditor != nil || m.taskResourceOpen || detail.connectorDetail != nil || detail.sourceOpen || detail.sourceDenied ||
		m.connectorConflicts[task.ID].Conflict != nil || m.liveTaskProblems[task.ID] != "" || m.editableSource(pending) ||
		m.taskSelection != task.ID || detail.annotationBody != "Unsubmitted local note" {
		t.Fatal("pending access left source evidence or disturbed the selected task or local note draft")
	}
	for _, size := range [][2]int{{1190, 730}, {860, 580}} {
		view := ui.NewTester(m.layoutTaskDetail, size[0], size[1])
		if !view.HasText("Keep my local note") || !view.HasText("Source details and editing are paused until a full sync verifies access.") {
			t.Fatalf("pending task did not retain the local detail at %v", size)
		}
		if _, ok := view.Access("Source information"); ok {
			t.Fatalf("pending task offered guarded details at %v", size)
		}
	}
	candidate[0] = task
	m.replaceLiveTasks(candidate)
	if !m.editableSource(task) || detail.connectorDetail != nil || m.taskSelection != task.ID || detail.annotationBody != "Unsubmitted local note" {
		t.Fatal("recovery failed to restore capability with fresh source evidence and retained local context")
	}
}

func TestPendingSourceVerificationCountDistinguishesUnknownAndZero(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	panel := &connectorRunPanel{detail: &common.WorkbenchSyncRun{ScopeID: "pay", Status: "success"}}
	view := ui.NewTester(func(c *ui.Context) { m.connectorRunDetail(c, panel) }, 680, 580)
	if view.HasText("Tasks pending verification: 0") {
		t.Fatal("legacy run displayed a fabricated count")
	}
	count := 0
	panel.detail.PendingVerificationCount = &count
	view.Frame()
	if !view.HasText("Tasks pending verification: 0") {
		t.Fatal("confirmed zero count is missing")
	}
	count = 1
	englishUI.Store(false)
	view.Frame()
	if !view.HasText("待核验任务：1") {
		t.Fatal("localized pending count is missing")
	}
}
