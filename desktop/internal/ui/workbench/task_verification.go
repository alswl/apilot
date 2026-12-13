package workbench

import "slices"

func (m *mockup) taskListTitle(task sourceObject) string {
	title := m.sourceText(task.Title)
	if task.SourceVerificationPending {
		return title + " · " + tr("待核验")
	}
	return title
}

func (m *mockup) taskVerificationPending(id string) bool {
	return slices.ContainsFunc(m.objects, func(task sourceObject) bool {
		return task.ID == id && task.SourceVerificationPending
	})
}

func (m *mockup) clearPendingTaskSource(id, scope string) {
	if detail := m.taskDetails[id]; detail != nil {
		detail.invalidateFieldEvidence()
		detail.connectorDetail = nil
		detail.sourceSection = ""
		detail.sourceOpen, detail.sourceOpened, detail.sourceDenied, detail.sourceRetry = false, false, false, false
		detail.sourceVisitNeedsConfirmation = true
		detail.sourceIdentity = connectorTaskDetailState{}
	}
	if m.connectorTaskEditor != nil && m.connectorTaskEditor.task.ID == id {
		m.connectorTaskEditor = nil
		m.layout.focusDetail = true
	}
	if m.sourceEditor != nil && m.sourceEditor.id == id {
		m.sourceEditor = nil
	}
	if m.taskResourceOwner == id {
		m.taskResourceOwner, m.taskResource, m.taskResourceOpen = "", taskResource{}, false
	}
	delete(m.pendingTaskEdits, id)
	delete(m.liveTaskRequests, id)
	delete(m.liveTaskProblems, id)
	delete(m.connectorConflicts, id)
	delete(m.serverTaskOperations, id)
	if m.connectorConflictRefreshes[scope].taskID == id {
		delete(m.connectorConflictRefreshes, scope)
	}
}
