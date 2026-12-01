package workbench

import (
	"testing"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

func TestTaskSourceInformationKeepsBodyInBothViews(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	for _, mode := range []string{"inspector", "full page"} {
		t.Run(mode, func(t *testing.T) {
			m := connectorUIFixture()
			task := &m.objects[0]
			task.Kind = "qa-jira"
			m.connectorParents[0].Connection.ConnectorID = task.Kind
			task.NativeFields = map[string]string{
				"state_label": "Awaiting Review", "source_version": "source-v1",
				"native.unmapped": `{"type":"text","value":"Synchronized value"}`,
			}
			task.Locator = "https://jira.qa.invalid/browse/QA163-1"
			m.openTask(0)
			m.prepareTaskSource(task)
			detail := m.taskDetailUI(task.ID)
			detail.connectorHeader = m.newSourceSegment(task, "top_fields")
			detail.connectorHeader.loaded = true
			detail.connectorDetail = m.newSourceSegment(task, "description")
			detail.connectorDetail.loaded = true
			detail.connectorDetail.page.Items = []protocol.DetailItem{{
				ID: "body", Text: &protocol.RichText{Format: "markdown", Content: protocol.Value(protocol.FieldText, "Original body").Value},
			}}
			fields := m.newSourceSegment(task, "fields")
			fields.loaded = true
			fields.page = common.WorkbenchTaskDetail{Version: "source-v1", Fields: map[string]protocol.FieldValue{
				"estimate": protocol.Value(protocol.FieldNumber, 0),
				"flagged":  protocol.Value(protocol.FieldBoolean, false),
				"empty":    protocol.Value(protocol.FieldText, ""),
				"missing":  protocol.Value(protocol.FieldText, nil),
				"link":     protocol.Value(protocol.FieldText, task.Locator),
			}}
			detail.sourceSegments = map[string]*connectorTaskDetailState{"fields": fields}
			render, width := m.layoutTaskDetail, 680
			if mode == "full page" {
				render, width = m.taskPage, 1190
			}
			view := ui.NewTester(render, width, 580)
			if !view.HasText("Source Information") || !view.HasText("Original body") || view.HasText("Awaiting Review") {
				t.Fatalf("collapsed disclosure: %v", view.Texts())
			}

			detail.sourceOpen = true
			view = ui.NewTester(render, width, 580)
			for _, text := range []string{"Original body", "Awaiting Review", "Synchronized value", "0", "false", "Empty", "Missing", "Open link"} {
				if !view.HasText(text) {
					t.Errorf("%q missing from expanded disclosure: %v", text, view.Texts())
				}
			}

			m.finishConnectorTaskSegment(task.ID, fields, "", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Revoked"))
			view = ui.NewTester(render, width, 580)
			if !view.HasText("Source details unavailable") || view.HasText("Original body") || view.HasText("Synchronized value") {
				t.Fatalf("denied source still visible: %v", view.Texts())
			}
		})
	}
}

func TestTaskSourceDetailMergesPagesAndRejectsChangedVersion(t *testing.T) {
	m := connectorUIFixture()
	task := &m.objects[0]
	detail := m.taskDetailUI(task.ID)
	state := m.newSourceSegment(task, "fields")
	detail.sourceSegments = map[string]*connectorTaskDetailState{"fields": state}
	captured := time.Now()
	m.finishConnectorTaskSegment(task.ID, state, "", common.WorkbenchTaskDetail{
		Version: "v1", NextPage: "page2", Cached: true, CapturedAt: captured,
		Fields: map[string]protocol.FieldValue{"zero": protocol.Value(protocol.FieldNumber, 0)},
		Items:  []protocol.DetailItem{{ID: "first"}},
	}, nil)
	m.finishConnectorTaskSegment(task.ID, state, "page2", common.WorkbenchTaskDetail{
		Version: "v1", NextPage: "page3", Fields: map[string]protocol.FieldValue{"false": protocol.Value(protocol.FieldBoolean, false)},
		Items: []protocol.DetailItem{{ID: "second"}},
	}, nil)
	if !state.page.Cached || !state.page.CapturedAt.Equal(captured) || len(state.page.Fields) != 2 ||
		len(state.page.Items) != 2 || state.page.NextPage != "page3" {
		t.Fatalf("compatible pages lost content or cached status: %+v", state.page)
	}

	m.finishConnectorTaskSegment(task.ID, state, "page3", common.WorkbenchTaskDetail{Version: "v2"}, nil)
	if state.problem == "" || state.page.Version != "" || len(state.page.Fields) != 0 || len(state.page.Items) != 0 {
		t.Fatalf("different versions were retained together: %+v", state)
	}

	m.prepareTaskSource(task)
	detail.sourceSegments = map[string]*connectorTaskDetailState{"fields": state}
	task.TargetVersion = "v2"
	m.prepareTaskSource(task)
	m.finishConnectorTaskSegment(task.ID, state, "", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Old request"))
	if detail.sourceDenied || len(detail.sourceSegments) != 0 {
		t.Fatal("response from the previous task version changed its replacement")
	}
}

func TestTaskSourceLinksRejectUnsafeTargets(t *testing.T) {
	view := ui.NewTester(func(c *ui.Context) {
		for _, target := range []string{"https://jira.qa.invalid/browse/QA163-1", "https://user@jira.qa.invalid", "file:///etc/passwd", "javascript:alert(1)", "fixture:alswl/issues#101"} {
			sourceURLButton(c.Key(target), target, target)
		}
	}, 680, 580)
	if !view.HasText("https://jira.qa.invalid/browse/QA163-1") || view.HasText("https://user@jira.qa.invalid") ||
		view.HasText("file:///etc/passwd") || view.HasText("javascript:alert(1)") || view.HasText("fixture:alswl/issues#101") {
		t.Fatalf("unexpected source actions: %v", view.Texts())
	}
}

func TestTaskSourceRevalidationHidesPreviousPagesAndShowsOnlyConfirmedCache(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	task := &m.objects[0]
	task.NativeFields = map[string]string{
		"state_label": "Old raw status", "source_version": "v1",
		"native.extra": `{"type":"text","value":"Old snapshot field"}`,
	}
	m.openTask(0)
	m.prepareTaskSource(task)
	detail := m.taskDetailUI(task.ID)
	body := m.newSourceSegment(task, "description")
	header := m.newSourceSegment(task, "top_fields")
	fields := m.newSourceSegment(task, "fields")
	detail.connectorDetail, detail.connectorHeader = body, header
	detail.sourceSegments = map[string]*connectorTaskDetailState{"fields": fields}
	bodyPage := common.WorkbenchTaskDetail{Version: "v1", Items: []protocol.DetailItem{{
		ID: "body", Text: &protocol.RichText{Content: protocol.Value(protocol.FieldText, "Previously loaded body").Value},
	}}}
	headerPage := common.WorkbenchTaskDetail{Version: "v1", TopFields: []common.WorkbenchTaskTopField{{
		TaskTopField: protocol.TaskTopField{ID: "top", Title: "Key field"},
		Value:        protocol.Value(protocol.FieldText, "Previously loaded key"),
	}}}
	fieldPage := common.WorkbenchTaskDetail{Version: "v1", Fields: map[string]protocol.FieldValue{
		"extra": protocol.Value(protocol.FieldText, "Previously loaded field"),
	}}
	for state, page := range map[*connectorTaskDetailState]common.WorkbenchTaskDetail{body: bodyPage, header: headerPage, fields: fieldPage} {
		m.finishConnectorTaskSegment(task.ID, state, "", page, nil)
	}
	detail.sourceOpen, detail.sourceOpened = true, true
	detail.toggleSourceInformation(true)
	detail.toggleSourceInformation(true)
	body.loading, header.loading, fields.loading = true, true, true
	render := func() *ui.Tester { return ui.NewTester(m.layoutTaskDetail, 900, 620) }
	if view := render(); view.HasText("Previously loaded") || view.HasText("Old raw status") || view.HasText("Old snapshot field") {
		t.Fatalf("unconfirmed content remained visible: %v", view.Texts())
	}
	bodyPage.Cached, bodyPage.CapturedAt = true, time.Now()
	m.finishConnectorTaskSegment(task.ID, body, "", bodyPage, nil)
	m.finishConnectorTaskSegment(task.ID, fields, "", common.WorkbenchTaskDetail{Version: "v1", Cached: true}, nil)
	if view := render(); !view.HasText("Cached") || !view.HasText("Previously loaded body") ||
		view.HasText("Previously loaded key") || view.HasText("Old raw status") || view.HasText("Old snapshot field") {
		t.Fatalf("cache provenance lost: %v", view.Texts())
	}

	m.receiveLiveDisconnect()
	m.finishConnectorTaskSegment(task.ID, header, "", headerPage, nil)
	if view := render(); !view.HasText("Retry") || view.HasText("Previously loaded") || view.HasText("Cached") {
		t.Fatalf("disconnected detail showed retained data or lacked recovery: %v", view.Texts())
	}
	m.liveDisconnected = false
	if view := render(); view.HasText("Previously loaded") || !view.HasText("Source details unavailable") {
		t.Fatalf("unconfirmed reconnect showed retained data: %v", view.Texts())
	}
	if detail.connectorHeader != nil || detail.connectorDetail != nil || detail.sourceSegments != nil {
		t.Fatal("disconnected content could survive reconnection")
	}
}

func TestTaskSourceDisclosureFollowsOpenDetail(t *testing.T) {
	for _, board := range []bool{false, true} {
		m := connectorUIFixture()
		m.page, m.taskBoard = tasksPage, board
		task := &m.objects[0]
		detail := m.taskDetailUI(task.ID)
		m.taskSelection = task.ID
		detail.sourceOpen = true
		m.openFullTask(0)
		if detail.sourceOpen {
			t.Fatalf("preassigned selection opened expanded, board=%v", board)
		}
		m.prepareTaskSource(task)
		detail.sourceOpen = true
		m.openFullTask(0)
		if !detail.sourceOpen {
			t.Fatalf("same open task dropped disclosure, board=%v", board)
		}
		m.closeInspector()
		m.taskSelection = task.ID
		m.openFullTask(0)
		if detail.sourceOpen {
			t.Fatalf("reopened detail retained disclosure, board=%v", board)
		}
	}

	m := connectorUIFixture()
	m.page = tasksPage
	task := &m.objects[0]
	m.taskSelection = task.ID
	m.prepareTaskSource(task)
	m.taskDetailUI(task.ID).sourceOpen = true
	m.openCurrentTask()
	if !m.taskDetailUI(task.ID).sourceOpen {
		t.Fatal("expanding the visible split inspector reset the disclosure")
	}
}

func TestObsidianOriginalStatusUsesCheckbox(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	for _, tc := range []struct{ mark, display string }{{" ", "[ ] · Unchecked"}, {"x", "[x]"}, {"/", "[/]"}} {
		view := ui.NewTester(func(c *ui.Context) {
			task := sourceObject{Kind: common.WorkbenchObsidianTasks, NativeFields: map[string]string{"checkbox": tc.mark, "status": "mapped"}}
			sourceOriginalStatus(c, &task)
		}, 400, 100)
		if !view.HasText(tc.display) || view.HasText("mapped") {
			t.Errorf("checkbox %q displayed as %v", tc.mark, view.Texts())
		}
	}
}

func TestTaskDetailDenialKeepsBoardReturn(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	m.page, m.taskBoard = tasksPage, true
	m.openFullTask(0)
	task := &m.objects[0]
	m.prepareTaskSource(task)
	m.taskDetailUI(task.ID).sourceDenied = true
	view := ui.NewTester(m.layoutTaskDetail, 680, 580)
	if !view.HasText("Source details unavailable") || view.HasText(task.Title) {
		t.Fatalf("denial rendered an unexpected view: %v", view.Texts())
	}
	click(t, view, "Back to board")
	if m.layout.detailExpanded || m.inspector {
		t.Fatal("denied detail could not return to the board")
	}
}

func TestGitHubDetailUsesValidatedLocatorWithTargetName(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	const target = "https://github.com/owner/repo/issues/42"
	m := connectorUIFixture()
	task := sourceObject{Kind: common.WorkbenchGitHubRepository, Locator: target}
	view := ui.NewTester(func(c *ui.Context) { m.obsidianSourceLink(c, &task) }, 680, 100)
	click(t, view, "Open in GitHub · "+target)
	if opened := view.OpenedURLs(); len(opened) != 1 || opened[0] != target {
		t.Fatalf("wrong outbound target: %v", opened)
	}
	task = sourceObject{Kind: common.WorkbenchGitHubIssues, Mode: "mock", Locator: "fixture:alswl/issues#101"}
	view = ui.NewTester(func(c *ui.Context) { m.obsidianSourceLink(c, &task) }, 680, 100)
	if view.HasText("Open in GitHub") {
		t.Fatal("offline fixture acquired an external issue action")
	}
}

func TestTaskSourceFreshVisitRechecksProviderAccessWithoutVersionChange(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	m.page = tasksPage
	task := &m.objects[0]
	task.Locator = "https://github.com/example/pay/issues/42"
	m.openFullTask(0)
	m.prepareTaskSource(task)
	detail := m.taskDetailUI(task.ID)
	body := m.taskDescriptionState(task, detail)
	header := m.taskHeaderState(task)
	response := common.WorkbenchTaskDetail{Version: "v1", Items: []protocol.DetailItem{{
		ID: "body", Text: &protocol.RichText{Content: protocol.Value(protocol.FieldText, "Protected source body").Value},
	}}}
	headerResponse := common.WorkbenchTaskDetail{Version: "v1", TopFields: []common.WorkbenchTaskTopField{{
		TaskTopField: protocol.TaskTopField{ID: "key", Title: "Protected key"},
		Value:        protocol.Value(protocol.FieldText, "Protected key value"),
	}}}
	m.finishConnectorTaskSegment(task.ID, body, "", response, nil)
	m.finishConnectorTaskSegment(task.ID, header, "", headerResponse, nil)
	view := ui.NewTester(m.layoutTaskDetail, 900, 620)
	if !view.HasText("Protected source body") || !view.HasText("Protected key value") || !view.HasText(task.Locator) {
		t.Fatalf("initial visit never rendered its authorized data: %v", view.Texts())
	}

	m.closeInspector()
	m.taskSelection = task.ID
	m.openFullTask(0)
	view = ui.NewTester(m.layoutTaskDetail, 900, 620)
	if detail.connectorDetail == body || detail.connectorHeader == header ||
		!detail.connectorDetail.loading || !detail.connectorHeader.loading ||
		view.HasText("Protected") || view.HasText(task.Locator) || !view.HasText("Loading source details") {
		t.Fatalf("an unchanged snapshot bypassed visit revalidation: %v", view.Texts())
	}
	m.finishConnectorTaskSegment(task.ID, body, "", response, nil)
	m.finishConnectorTaskSegment(task.ID, detail.connectorHeader, "", headerResponse, nil)
	m.finishConnectorTaskSegment(task.ID, detail.connectorDetail, "", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Fixture ACL denied"))
	view.Frame()
	if view.HasText("Protected") || view.HasText(task.Locator) || !view.HasText("Source access denied") ||
		!view.HasText("Go to Connections") || !view.HasText("Retry") {
		t.Fatalf("denial lost recovery or revealed protected data: %v", view.Texts())
	}

	click(t, view, "Retry")
	if !detail.sourceRetry || !detail.sourceDenied || detail.connectorDetail.scopeID != task.ConnectionID || view.HasText(task.Locator) {
		t.Fatalf("retry did not keep the scope and protect the link: %+v", detail.connectorDetail)
	}
	m.finishConnectorTaskSegment(task.ID, detail.connectorDetail, "", response, nil)
	view.Frame()
	m.finishConnectorTaskSegment(task.ID, detail.connectorHeader, "", headerResponse, nil)
	view.Frame()
	if detail.sourceDenied || !view.HasText("Protected source body") || !view.HasText("Protected key value") || !view.HasText(task.Locator) {
		t.Fatalf("successful scoped retry did not recover the detail: %v", view.Texts())
	}
}

func TestTaskSourceContinuationRetryRetainsVerifiedPages(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	task := &m.objects[0]
	detail := m.taskDetailUI(task.ID)
	state := m.newSourceSegment(task, "fields")
	detail.sourceSegments = map[string]*connectorTaskDetailState{"fields": state}
	detail.connectorDetail = m.newSourceSegment(task, "description")
	m.finishConnectorTaskSegment(task.ID, state, "", common.WorkbenchTaskDetail{
		Version: "v1", NextPage: "page2", CapturedAt: time.Now(),
		Fields: map[string]protocol.FieldValue{"zero": protocol.Value(protocol.FieldNumber, 0)},
		Items:  []protocol.DetailItem{{ID: "first"}},
	}, nil)
	m.finishConnectorTaskSegment(task.ID, state, "page2", common.WorkbenchTaskDetail{}, common.Err("SOURCE_UNAVAILABLE", "Temporary fixture outage"))
	view := ui.NewTester(func(c *ui.Context) {
		m.sourceSegmentFeedback(c, task.ID, state)
		m.sourceSegmentMore(c, task.ID, state)
	}, 680, 200)
	if state.retryPage != "page2" || state.page.NextPage != "page2" || len(state.page.Fields) != 1 || len(state.page.Items) != 1 ||
		!view.HasText("Showing previously loaded pages") || view.HasText("Load more") || detail.connectorDetail == nil {
		t.Fatalf("continuation lost verified pages, retry cursor or an independent segment: %+v %v", state, view.Texts())
	}
	click(t, view, "Retry")
	m.finishConnectorTaskSegment(task.ID, state, "page2", common.WorkbenchTaskDetail{
		Version: "v1", NextPage: "page3", Items: []protocol.DetailItem{{ID: "second"}},
	}, nil)
	if state.retryPage != "" || state.page.NextPage != "page3" || len(state.page.Items) != 2 || len(state.page.Fields) != 1 {
		t.Fatalf("retry did not merge with verified pages: %+v", state.page)
	}
	m.finishConnectorTaskSegment(task.ID, state, "page3", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Revoked"))
	if !detail.sourceDenied || detail.sourceSegments != nil || detail.connectorDetail != nil || len(state.page.Items) != 0 {
		t.Fatal("denial did not clear all source segments")
	}
}

func TestTaskSourceContinuationRequiresCoreAuthorityAfterTransportFailure(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	for _, code := range []string{"SOURCE_UNAVAILABLE", "IPC_TIMEOUT", "IPC_UNAVAILABLE"} {
		t.Run(code, func(t *testing.T) {
			m := connectorUIFixture()
			m.page, m.taskBoard = tasksPage, true
			m.openFullTask(0)
			task := &m.objects[0]
			task.Locator = "https://github.com/example/pay/issues/42"
			m.prepareTaskSource(task)
			detail := m.taskDetailUI(task.ID)
			body, header := m.taskDescriptionState(task, detail), m.taskHeaderState(task)
			fields := m.newSourceSegment(task, "fields")
			detail.sourceSegments = map[string]*connectorTaskDetailState{"fields": fields}
			detail.sourceOpen = true
			m.finishConnectorTaskSegment(task.ID, body, "", common.WorkbenchTaskDetail{Version: "v1", Items: []protocol.DetailItem{{
				ID: "body", Text: &protocol.RichText{Content: protocol.Value(protocol.FieldText, "Previous source body").Value},
			}}}, nil)
			m.finishConnectorTaskSegment(task.ID, header, "", common.WorkbenchTaskDetail{Version: "v1", TopFields: []common.WorkbenchTaskTopField{{
				TaskTopField: protocol.TaskTopField{ID: "key", Title: "Key"},
				Value:        protocol.Value(protocol.FieldText, "Previous key field"),
			}}}, nil)
			m.finishConnectorTaskSegment(task.ID, fields, "", common.WorkbenchTaskDetail{Version: "v1", NextPage: "page2", Fields: map[string]protocol.FieldValue{
				"first": protocol.Value(protocol.FieldText, "Previous field page"),
			}}, nil)

			m.finishConnectorTaskSegment(task.ID, fields, "page2", common.WorkbenchTaskDetail{}, common.Err(code, "Fixture error"))
			view := ui.NewTester(m.layoutTaskDetail, 900, 620)
			if fields.retryPage != "page2" || len(fields.page.Fields) != 1 || !view.HasText("Retry") {
				t.Fatalf("continuation was not recoverable: %+v, %v", fields, view.Texts())
			}
			if code == "SOURCE_UNAVAILABLE" {
				if !view.HasText("Previous field page") || !view.HasText("Showing previously loaded pages") || !view.HasText(task.Locator) {
					t.Fatalf("structured provider failure lost confirmed content: %v", view.Texts())
				}
				return
			}
			if view.HasText("Previous") || view.HasText(task.Locator) || view.HasText("Cached") ||
				view.HasText("Showing previously loaded pages") || !view.HasText("Could not confirm source access") || !view.HasText("Back to board") {
				t.Fatalf("transport error showed unconfirmed data or lost navigation: %v", view.Texts())
			}
			click(t, view, "Retry")
			if !fields.loading || fields.retryPage != "page2" || view.HasText("Previous") {
				t.Fatalf("retry revealed unconfirmed pages: %v", view.Texts())
			}
			cached := code == "IPC_UNAVAILABLE"
			m.finishConnectorTaskSegment(task.ID, fields, "page2", common.WorkbenchTaskDetail{Version: "v1", NextPage: "page3",
				Cached: cached, CapturedAt: time.Now(), Fields: map[string]protocol.FieldValue{
					"second": protocol.Value(protocol.FieldText, "Confirmed continuation"),
				}}, nil)
			view.Frame()
			if detail.sourceTransportRetry != nil || !view.HasText("Previous field page") || !view.HasText("Confirmed continuation") ||
				!view.HasText(task.Locator) || view.HasText("Cached") != cached {
				t.Fatalf("confirmed result did not restore merged pages with accurate provenance: %v", view.Texts())
			}

			m.finishConnectorTaskSegment(task.ID, fields, "page3", common.WorkbenchTaskDetail{}, common.Err(code, "Fixture error"))
			m.finishConnectorTaskSegment(task.ID, fields, "page3", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Scope revoked"))
			view.Frame()
			if detail.sourceTransportRetry != nil || len(fields.page.Fields) != 0 || view.HasText("Previous") ||
				view.HasText(task.Locator) || !view.HasText("Source access denied") || !view.HasText("Back to board") {
				t.Fatalf("denial did not clear transport-retained content: %v", view.Texts())
			}
		})
	}
}

func TestTaskSourceFirstOptionalPageTransportFailureMasksLoadedDetail(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	for _, code := range []string{"IPC_TIMEOUT", "IPC_UNAVAILABLE"} {
		t.Run(code, func(t *testing.T) {
			m := connectorUIFixture()
			m.page, m.taskBoard = tasksPage, true
			m.openFullTask(0)
			task := &m.objects[0]
			task.Kind = "qa-jira"
			m.connectorParents[0].Connection.ConnectorID = task.Kind
			task.Locator = "https://jira.qa.invalid/browse/QA163-1"
			m.prepareTaskSource(task)
			detail := m.taskDetailUI(task.ID)
			body, header := m.taskDescriptionState(task, detail), m.taskHeaderState(task)
			m.finishConnectorTaskSegment(task.ID, body, "", common.WorkbenchTaskDetail{Version: "v1", Items: []protocol.DetailItem{{
				ID: "body", Text: &protocol.RichText{Content: protocol.Value(protocol.FieldText, "Protected body").Value},
			}}}, nil)
			m.finishConnectorTaskSegment(task.ID, header, "", common.WorkbenchTaskDetail{Version: "v1", TopFields: []common.WorkbenchTaskTopField{{
				TaskTopField: protocol.TaskTopField{ID: "key", Title: "Key"},
				Value:        protocol.Value(protocol.FieldText, "Protected key"),
			}}}, nil)
			view := ui.NewTester(m.layoutTaskDetail, 900, 620)
			if !view.HasText("Protected body") || !view.HasText("Protected key") || !view.HasText(task.Locator) {
				t.Fatalf("fixture did not load the default source detail: %v", view.Texts())
			}

			detail.sourceOpen, detail.sourceSection = true, "来源评论"
			view.Frame()
			comments := detail.sourceSegments["comments"]
			if comments == nil || !comments.loading {
				t.Fatal("first Comments request did not start")
			}
			m.finishConnectorTaskSegment(task.ID, comments, "", common.WorkbenchTaskDetail{}, common.Err(code, "Fixture transport failure"))
			view.Frame()
			if view.HasText("Protected") || view.HasText(task.Locator) || !view.HasText("Could not confirm source access") ||
				!view.HasText("Back to board") || m.liveStale || m.liveDisconnected {
				t.Fatalf("optional transport failure escaped the task guard: %v", view.Texts())
			}
			click(t, view, "Retry")
			if detail.sourceTransportRetry != comments || !comments.loading || comments.retryPage != "" ||
				body.loading || header.loading || view.HasText("Protected") {
				t.Fatal("retry did not target the first Comments page while keeping prior data masked")
			}

			if code == "IPC_TIMEOUT" {
				m.finishConnectorTaskSegment(task.ID, comments, "", common.WorkbenchTaskDetail{Version: "v1", Items: []protocol.DetailItem{{
					ID: "comment", Label: "Newly confirmed comment",
				}}}, nil)
				view.Frame()
				if detail.sourceTransportRetry != nil || !view.HasText("Protected body") || !view.HasText("Protected key") ||
					!view.HasText(task.Locator) || !view.HasText("Newly confirmed comment") {
					t.Fatalf("confirmed first page did not restore the source detail: %v", view.Texts())
				}
			} else {
				m.finishConnectorTaskSegment(task.ID, comments, "", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Scope revoked"))
				view.Frame()
				if detail.sourceTransportRetry != nil || detail.connectorDetail != nil || detail.connectorHeader != nil || detail.sourceSegments != nil ||
					view.HasText("Protected") || view.HasText(task.Locator) || !view.HasText("Source access denied") || !view.HasText("Back to board") {
					t.Fatalf("denial did not clear the source detail: %v", view.Texts())
				}
			}
		})
	}
}
