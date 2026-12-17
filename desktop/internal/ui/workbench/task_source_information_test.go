package workbench

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/egoist/mygo/ui"
)

func TestHostedTaskDetailRendersSourceAndExcerptTogether(t *testing.T) {
	m := newFramework()
	m.hosted = true
	m.live = services.NewRemote(filepath.Join(t.TempDir(), "no-service", "apilot.sock"))
	m.connectionsData = []connection{{ID: "local", Name: "Fixture source", SourceKind: common.WorkbenchLocal}}
	m.objects = []sourceObject{{
		ID: "task", ConnectionID: "local", Kind: common.WorkbenchLocal, Title: "Fixture task",
		State: "open", TargetVersion: "fixture",
		NativeFields: map[string]string{"excerpt": "Fixture source excerpt"},
	}}
	m.openTask(0)

	view := ui.NewTester(m.layoutTaskDetail, 680, 580)
	for _, text := range []string{"Fixture source", "Fixture source excerpt"} {
		if !view.HasText(text) {
			t.Errorf("hosted Links tab did not render %q", text)
		}
	}
}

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
			fields := setTestTaskInventory(m, task, []common.WorkbenchTaskInventoryField{
				testTaskInventoryField("status", "Original status", protocol.Value(protocol.FieldText, "Awaiting Review")),
				testTaskInventoryField("unmapped", "Unmapped", protocol.Value(protocol.FieldText, "Authorized source value")),
				testTaskInventoryField("estimate", "Estimate", protocol.Value(protocol.FieldNumber, 0)),
				testTaskInventoryField("flagged", "Flagged", protocol.Value(protocol.FieldBoolean, false)),
				testTaskInventoryField("empty", "Empty field", protocol.Value(protocol.FieldText, "")),
				testTaskInventoryField("missing", "Missing field", protocol.Value(protocol.FieldText, nil)),
				testTaskInventoryField("link", "Link", protocol.Value(protocol.FieldText, task.Locator)),
			})
			render, width := m.layoutTaskDetail, 680
			if mode == "full page" {
				render, width = m.taskPage, 1190
			}
			view := ui.NewTester(render, width, 580)
			if !view.HasText("Source Information") || !view.HasText("Original body") || !view.HasText("Edit Fields…") || view.HasText("Awaiting Review") {
				t.Fatalf("collapsed disclosure: %v", view.Texts())
			}

			detail.sourceOpen = true
			view = ui.NewTester(render, width, 580)
			for _, text := range []string{"Original body", "Awaiting Review", "Authorized source value", "0", "false", "Empty", "Missing", "Open link"} {
				if !view.HasText(text) {
					t.Errorf("%q missing from expanded disclosure: %v", text, view.Texts())
				}
			}

			m.finishConnectorTaskSegment(task.ID, fields, "", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Revoked"))
			view = ui.NewTester(render, width, 580)
			if !view.HasText("Source details unavailable") || view.HasText("Original body") || view.HasText("Authorized source value") {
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
		Version: "v1", NextPage: "page2", CapturedAt: captured,
		Fields: map[string]protocol.FieldValue{"zero": protocol.Value(protocol.FieldNumber, 0)},
		Items:  []protocol.DetailItem{{ID: "first"}},
	}, nil)
	m.finishConnectorTaskSegment(task.ID, state, "page2", common.WorkbenchTaskDetail{
		Version: "v1", NextPage: "page3", Fields: map[string]protocol.FieldValue{"false": protocol.Value(protocol.FieldBoolean, false)},
		Items: []protocol.DetailItem{{ID: "second"}},
	}, nil)
	if state.page.Cached || len(state.page.Fields) != 2 ||
		len(state.page.Items) != 2 || state.page.NextPage != "page3" {
		t.Fatalf("compatible pages lost content: %+v", state.page)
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

func TestTaskSourceRevalidationRejectsCachedAndLateResponses(t *testing.T) {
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
	currentBody := m.taskDescriptionState(task, detail)
	currentBody.loading = true
	currentHeader := m.taskHeaderState(task)
	currentHeader.loading = true
	currentInventory := m.taskFieldInventoryState(task, detail)
	render := func() *ui.Tester { return ui.NewTester(m.layoutTaskDetail, 900, 620) }
	if view := render(); view.HasText("Previously loaded") || view.HasText("Old raw status") || view.HasText("Old snapshot field") {
		t.Fatalf("unconfirmed content remained visible: %v", view.Texts())
	}
	bodyPage.Cached, bodyPage.CapturedAt = true, time.Now()
	m.finishConnectorTaskSegment(task.ID, currentBody, "", bodyPage, nil)
	m.finishConnectorTaskSegment(task.ID, currentInventory, "", common.WorkbenchTaskDetail{Version: "v1", Cached: true}, nil)
	if view := render(); view.HasText("Cached") || view.HasText("Previously loaded body") ||
		view.HasText("Previously loaded key") || view.HasText("Old raw status") || view.HasText("Old snapshot field") {
		t.Fatalf("cached or stale content was displayed: %v", view.Texts())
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
			m := connectorUIFixture()
			task := sourceObject{ID: "note", Kind: common.WorkbenchObsidianTasks, ConnectionID: "notes"}
			setTestTaskInventory(m, &task, []common.WorkbenchTaskInventoryField{
				testTaskInventoryField("checkbox", "Checkbox", protocol.Value(protocol.FieldText, tc.mark)),
			})
			m.inventorySourceFields(c, &task, m.taskDetailUI(task.ID))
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
	setTestTaskInventory(m, task, []common.WorkbenchTaskInventoryField{
		testTaskInventoryField("key", "Key", protocol.Value(protocol.FieldText, "Protected key value")),
	})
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
	setTestTaskInventory(m, task, []common.WorkbenchTaskInventoryField{
		testTaskInventoryField("key", "Key", protocol.Value(protocol.FieldText, "Protected key value")),
	})
	view.Frame()
	if detail.sourceDenied || !view.HasText("Protected source body") || !view.HasText("Protected key value") || !view.HasText(task.Locator) {
		t.Fatalf("successful scoped retry did not recover the detail: %v", view.Texts())
	}
}

func TestTaskSourceContinuationFailureRequiresFreshFirstPage(t *testing.T) {
	for _, code := range []string{"CONFLICT", "IPC_TIMEOUT", "IPC_UNAVAILABLE"} {
		t.Run(code, func(t *testing.T) {
			m := connectorUIFixture()
			task := &m.objects[0]
			detail := m.taskDetailUI(task.ID)
			state := m.newSourceSegment(task, "comments")
			detail.sourceSegments = map[string]*connectorTaskDetailState{"comments": state}
			previous := setTestTaskInventory(m, task, []common.WorkbenchTaskInventoryField{
				testTaskInventoryField("key", "Key", protocol.Value(protocol.FieldText, "Protected field")),
			})
			m.finishConnectorTaskSegment(task.ID, state, "", common.WorkbenchTaskDetail{
				Version: "v1", NextPage: "page2", Items: []protocol.DetailItem{{ID: "first"}},
			}, nil)
			m.finishConnectorTaskSegment(task.ID, state, "page2", common.WorkbenchTaskDetail{}, common.Err(code, "Fixture outage"))
			if state.retryPage != "" || state.page.NextPage != "" || len(state.page.Items) != 0 ||
				detail.fieldInventory != nil || state.problem == "" {
				t.Fatalf("failure retained a previous authorization or continuation: %+v", state)
			}
			m.finishConnectorTaskSegment(task.ID, previous, "", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Late denial"))
			if detail.sourceDenied {
				t.Fatal("detached inventory response changed the active visit")
			}
			m.finishConnectorTaskSegment(task.ID, state, "", common.WorkbenchTaskDetail{
				Version: "v1", NextPage: "fresh", Items: []protocol.DetailItem{{ID: "replacement"}},
			}, nil)
			if len(state.page.Items) != 1 || state.page.Items[0].ID != "replacement" || detail.sourceTransportRetry != nil {
				t.Fatalf("fresh first page did not recover: %+v", state.page)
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
			setTestTaskInventory(m, task, []common.WorkbenchTaskInventoryField{
				testTaskInventoryField("key", "Key", protocol.Value(protocol.FieldText, "Protected key")),
			})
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
				if detail.connectorDetail == body || detail.connectorHeader == header || view.HasText("Protected") {
					t.Fatalf("retry restored unconfirmed body or header: %v", view.Texts())
				}
				m.finishConnectorTaskSegment(task.ID, detail.connectorDetail, "", body.page, nil)
				m.finishConnectorTaskSegment(task.ID, detail.connectorHeader, "", header.page, nil)
				setTestTaskInventory(m, task, []common.WorkbenchTaskInventoryField{
					testTaskInventoryField("key", "Key", protocol.Value(protocol.FieldText, "Protected key")),
				})
				view.Frame()
				if detail.sourceTransportRetry != nil || !view.HasText("Protected body") || !view.HasText("Protected key") ||
					!view.HasText("Open source task") || !view.HasText("Newly confirmed comment") {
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

func TestTaskSourceInformationUsesOnlyCurrentOriginals(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	task := &m.objects[0]
	task.NativeFields = map[string]string{"native.stale": "Untrusted snapshot"}
	m.openTask(0)
	m.prepareTaskSource(task)
	detail := m.taskDetailUI(task.ID)
	detail.sourceOpen = true

	field := func(id, label, value string) common.WorkbenchTaskInventoryField {
		return testTaskInventoryField(id, label, protocol.Value(protocol.FieldText, value))
	}
	headers := []common.WorkbenchTaskInventoryField{
		field("a", "Estimate", "Authorized estimate"),
		field("b", "Flagged", "Authorized flag"),
		field("c", "Queue", "Authorized queue"),
	}
	layoutFields := append(append([]common.WorkbenchTaskInventoryField{}, headers...),
		field("layout-only", "Layout-only field", "Layout-only value"))
	first := setTestTaskInventory(m, task, layoutFields)
	first.page.Inventory.Originals = headers
	first.page.Inventory.OriginalsComplete = false

	view := ui.NewTester(func(c *ui.Context) { m.sourceInformation(c, task) }, 700, 580)
	if !view.HasText("Source field information is incomplete") || !view.HasText("Authorized estimate") ||
		!view.HasText("Authorized flag") || !view.HasText("Authorized queue") || view.HasText("Layout-only value") ||
		view.HasText("Untrusted snapshot") || view.HasText("No source details") {
		t.Fatalf("partial source originals: %v", view.Texts())
	}

	originals := append(append([]common.WorkbenchTaskInventoryField{}, headers...),
		field("d", "Empty source field", ""), field("e", "Source option", "Original option"),
		field("f", "Source URL", "https://fixture.invalid/task"), field("g", "Only in Source Information", "Source-only value"))
	newest := setTestTaskInventory(m, task, layoutFields)
	newest.page.Inventory.Originals = originals
	view.Frame()
	for _, row := range originals {
		if !view.HasText(row.Label) {
			t.Fatalf("complete originals missing %q: %v", row.Label, view.Texts())
		}
	}
	if view.HasText("Source field information is incomplete") || view.HasText("Layout-only value") ||
		view.HasText("Untrusted snapshot") || !view.HasText("Empty") {
		t.Fatalf("complete source originals: %v", view.Texts())
	}
	for _, row := range detailFields(currentFieldInventory(detail)) {
		if row.name == "Only in Source Information · Source" {
			t.Fatal("original-only field became configurable")
		}
	}

	detail.invalidateFieldEvidence()
	m.finishConnectorTaskSegment(task.ID, newest, "", newest.page, nil)
	view.Frame()
	if view.HasText("Source-only value") || view.HasText("Authorized estimate") || !view.HasText("Loading source details") {
		t.Fatalf("detached response was shown: %v", view.Texts())
	}
	pending := detail.fieldInventory
	cached := newest.page
	cached.Cached = true
	m.finishConnectorTaskSegment(task.ID, pending, "", cached, nil)
	view.Frame()
	if view.HasText("Source-only value") || !view.HasText("Retry") {
		t.Fatalf("cached result supplied originals or lost retry: %v", view.Texts())
	}
	m.finishConnectorTaskSegment(task.ID, pending, "", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Revoked"))
	m.finishConnectorTaskSegment(task.ID, pending, "", newest.page, nil)
	view.Frame()
	if !detail.sourceDenied || view.HasText("Source-only value") || view.HasText("Authorized estimate") {
		t.Fatalf("denial did not detach original values: %v", view.Texts())
	}
}

func TestTaskSourceInformationDistinguishesEmptyFromIncomplete(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	task := &m.objects[0]
	m.openTask(0)
	m.prepareTaskSource(task)
	m.taskDetailUI(task.ID).sourceOpen = true
	state := setTestTaskInventory(m, task, nil)
	view := ui.NewTester(func(c *ui.Context) { m.sourceInformation(c, task) }, 680, 580)
	if !view.HasText("No source details") || view.HasText("Source field information is incomplete") {
		t.Fatalf("legitimate empty was not rendered: %v", view.Texts())
	}
	state.page.Inventory.OriginalsComplete = false
	view.Frame()
	if view.HasText("No source details") || !view.HasText("Source field information is incomplete") {
		t.Fatalf("unconfirmed empty was rendered as authoritative: %v", view.Texts())
	}
}

func TestTaskSourceOrdinaryRefreshKeepsAuthorizedPages(t *testing.T) {
	m := connectorUIFixture()
	task := &m.objects[0]
	m.openTask(0)
	m.prepareTaskSource(task)
	detail := m.taskDetailUI(task.ID)
	state := setTestTaskInventory(m, task, nil)
	detail.sourceSegments = make(map[string]*connectorTaskDetailState)
	for _, segment := range []string{"comments", "attachments", "links", "history"} {
		page := m.newSourceSegment(task, segment)
		page.page = common.WorkbenchTaskDetail{Version: "v1", NextPage: "page2", Items: []protocol.DetailItem{{ID: "first"}}}
		page.loading, page.loaded = true, true
		detail.sourceSegments[segment] = page
	}
	pages := detail.sourceSegments
	m.loadConnectorTaskSegment(task.ID, state, "")
	m.receiveLiveEvent(common.WorkbenchEvent{Type: "changed"})
	m.finishConnectorTaskSegment(task.ID, state, "", state.page, nil)
	for segment, page := range pages {
		if detail.sourceSegments[segment] != page || !page.loading || page.page.NextPage != "page2" {
			t.Fatalf("ordinary refresh discarded %s", segment)
		}
	}
	comment := pages["comments"]
	m.finishConnectorTaskSegment(task.ID, comment, "page2", common.WorkbenchTaskDetail{
		Version: "v1", Items: []protocol.DetailItem{{ID: "second"}},
	}, nil)
	if len(comment.page.Items) != 2 {
		t.Fatal("refresh discarded in-flight continuation")
	}
	inventory := *state.page.Inventory
	inventory.AuthorizationGeneration++
	result := state.page
	result.Inventory = &inventory
	m.finishConnectorTaskSegment(task.ID, state, "", result, nil)
	m.finishConnectorTaskSegment(task.ID, pages["attachments"], "page2", comment.page, nil)
	if len(detail.sourceSegments) != 0 {
		t.Fatal("changed authorization or late response left a protected page")
	}
}

func TestTaskSourceThirdPageTemporaryFailureKeepsConfirmedComments(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	for _, outcome := range []string{"recover", "denied", "switch-task", "switch-scope", "authorization", "unconfirmed", "cached", "wrong-response-scope"} {
		t.Run(outcome, func(t *testing.T) {
			m := connectorUIFixture()
			task := &m.objects[0]
			task.Kind = "qa-jira"
			m.connectorParents[0].Connection.ConnectorID = task.Kind
			m.prepareTaskSource(task)
			detail := m.taskDetailUI(task.ID)
			detail.sourceOpen, detail.sourceSection = true, "来源评论"
			evidence := setTestTaskInventory(m, task, nil)
			state := m.newSourceSegment(task, "comments")
			detail.sourceSegments = map[string]*connectorTaskDetailState{"comments": state}
			page := func(next, id, label string) common.WorkbenchTaskDetail {
				return common.WorkbenchTaskDetail{
					TaskID: task.ID, ScopeID: task.ConnectionID, Segment: "comments", Version: "v1", NextPage: next,
					Items: []protocol.DetailItem{{ID: id, Label: label}},
				}
			}
			m.finishConnectorTaskSegment(task.ID, state, "", page("page2", "a", "First comment"), nil)
			m.finishConnectorTaskSegment(task.ID, state, "page2", page("page3", "b", "Second comment"), nil)
			view := ui.NewTester(func(c *ui.Context) { m.sourceInformation(c, task) }, 700, 620)
			if !view.HasText("First comment") || !view.HasText("Second comment") {
				t.Fatalf("missing test setup pages: %v", view.Texts())
			}
			click(t, view, "Load more")
			switch outcome {
			case "unconfirmed":
				m.finishConnectorTaskSegment(task.ID, evidence, "", common.WorkbenchTaskDetail{}, common.Err("SOURCE_UNAVAILABLE", "No current inventory"))
				m.finishConnectorTaskSegment(task.ID, state, "page3", page("", "c", "Third comment"), nil)
			case "cached":
				cached := page("", "c", "Third comment")
				cached.Cached = true
				m.finishConnectorTaskSegment(task.ID, state, "page3", cached, nil)
			case "wrong-response-scope":
				wrong := page("", "c", "Third comment")
				wrong.ScopeID = "different-scope"
				m.finishConnectorTaskSegment(task.ID, state, "page3", wrong, nil)
			default:
				m.finishConnectorTaskSegment(task.ID, state, "page3", common.WorkbenchTaskDetail{}, common.Err("SOURCE_UNAVAILABLE", "Temporary fault"))
				view.Frame()
				if !view.HasText("First comment") || !view.HasText("Second comment") ||
					!view.HasText("Showing previously loaded pages") || !view.HasText("Retry") ||
					view.HasText("Load more") || state.retryPage != "page3" || detail.fieldInventory != evidence {
					t.Fatalf("temporary fault lost pages, retry cursor or current evidence: %v, cursor %q", view.Texts(), state.retryPage)
				}
				click(t, view, "Retry")
				if !state.loading || !view.HasText("First comment") || !view.HasText("Second comment") {
					t.Fatal("retry hid the confirmed prefix")
				}
				switch outcome {
				case "recover":
					recovered := page("", "c", "Third comment")
					recovered.Items = append([]protocol.DetailItem{{ID: "b", Label: "Second comment"}}, recovered.Items...)
					m.finishConnectorTaskSegment(task.ID, state, "page3", recovered, nil)
					view.Frame()
					if len(state.page.Items) != 3 || state.page.Items[0].ID != "a" || state.page.Items[1].ID != "b" ||
						state.page.Items[2].ID != "c" || !view.HasText("Third comment") || view.HasText("Retry") {
						t.Fatalf("continuation did not recover in order without duplicate items: %v, %+v", view.Texts(), state.page.Items)
					}
					return
				case "denied":
					m.finishConnectorTaskSegment(task.ID, state, "page3", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Access revoked"))
					if !detail.sourceDenied {
						t.Fatal("authorization denial did not invalidate the visit")
					}
				case "switch-task":
					m.prepareTaskSource(&m.objects[1])
				case "switch-scope":
					task.ConnectionID = m.objects[1].ConnectionID
					m.prepareTaskSource(task)
				case "authorization":
					inventory := *evidence.page.Inventory
					inventory.AuthorizationGeneration++
					result := evidence.page
					result.Inventory = &inventory
					m.finishConnectorTaskSegment(task.ID, evidence, "", result, nil)
				}
				m.finishConnectorTaskSegment(task.ID, state, "page3", page("", "c", "Third comment"), nil)
			}
			view.Frame()
			if view.HasText("First comment") || view.HasText("Second comment") || view.HasText("Third comment") {
				t.Fatalf("unconfirmed pages reached the UI: %v", view.Texts())
			}
		})
	}
}
