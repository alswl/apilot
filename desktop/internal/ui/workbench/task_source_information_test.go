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
