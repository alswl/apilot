package workbench

import (
	"testing"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

func TestTaskDetail164ManagedEditorUsesCurrentTypedInputs(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	for _, tc := range []struct {
		name, raw, payload string
	}{
		{"existing", `["existing, too"]`, `["existing, too","second"]`},
		{"explicit-empty", `[]`, `["second"]`},
		{"null", `null`, ""},
		{"missing", "", ""},
		{"wrong-shape", `"second"`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := connectorUIFixture()
			task := &m.objects[0]
			task.Labels = []string{"stale snapshot"}
			task.NativeFields = map[string]string{"native.labels": `{"type":"labels","value":["stale native"]}`}
			detail := m.taskDetailUI(task.ID)
			state := m.newSourceSegment(task, "field_inventory")
			detail.fieldInventory = state
			editor := &connectorTaskEditor{
				task: *task, detail: detail, inventory: state, loading: true,
				scopeAccess: taskScopeAccess(m.connectorParents, task.ConnectionID),
				fields: []protocol.FieldDefinition{
					{ID: "labels", Type: protocol.FieldLabels, Writable: true, Options: []protocol.Option{{ID: "second", Label: "second"}}},
					{ID: "priority", Type: protocol.FieldNumber, Writable: true},
					{ID: "due_date", Type: protocol.FieldDate, Writable: true},
					{ID: "assignees", Type: protocol.FieldAccounts, Writable: true},
					{ID: "description", Type: protocol.FieldRichText, Writable: true},
				},
				values: map[string]string{}, original: map[string]string{},
			}
			m.connectorTaskEditor = editor
			inventory := &common.WorkbenchTaskFieldInventory{ConnectorID: task.Kind, Evidence: "live_connector",
				Namespace: "test", SchemaVersion: 1, Common: map[string]protocol.FieldValue{
					"priority":    protocol.Value(protocol.FieldNumber, 0),
					"due_date":    protocol.Value(protocol.FieldDate, nil),
					"assignees":   protocol.Value(protocol.FieldAccounts, []protocol.Option{{ID: "42", Label: "Alex"}}),
					"description": protocol.Value(protocol.FieldRichText, "Current body"),
				}}
			if tc.raw != "" {
				inventory.Common["labels"] = protocol.FieldValue{Type: protocol.FieldLabels, Value: []byte(tc.raw)}
			}
			page := common.WorkbenchTaskDetail{TaskID: task.ID, ScopeID: task.ConnectionID, Segment: "field_inventory", Version: "v1", Inventory: inventory}
			m.finishConnectorTaskSegment(task.ID, state, "", page, nil)
			view := ui.NewTester(m.connectorTaskEditorDialog, 700, 650)
			if view.HasText("stale snapshot") || view.HasText("stale native") || editor.values["priority"] != "0" ||
				editor.values["due_date"] != "" || editor.values["assignees"] != "Alex" || editor.values["description"] != "Current body" {
				t.Fatalf("typed controls or stale input: %v / %v", editor.values, view.Texts())
			}
			if tc.payload != "" {
				if tc.name == "existing" && !view.HasText("existing, too") {
					t.Fatal("current labels did not initialize the control")
				}
				click(t, view, "Add repository label")
				if err := view.ChooseMenuItem("second"); err != nil {
					t.Fatal(err)
				}
				request, ok := editor.editRequest()
				if !ok || string(request.Fields["labels"].Value) != tc.payload {
					t.Fatalf("label patch: %+v", request.Fields)
				}
			} else {
				if view.HasText("Add repository label") {
					t.Fatalf("unknown labels offered an editor: %v", view.Texts())
				}
				editor.repositoryLabels = []string{"second"}
				if request, ok := editor.editRequest(); ok || request.Fields["labels"].Value != nil {
					t.Fatalf("unknown labels entered patch: %+v", request.Fields)
				}
			}
			editor.values["priority"] = "3"
			editor.values["due_date"] = "2026-12-07"
			editor.values["assignees"] = "42, Other"
			request, ok := editor.editRequest()
			if !ok || string(request.Fields["priority"].Value) != "3" ||
				string(request.Fields["due_date"].Value) != `"2026-12-07"` ||
				string(request.Fields["assignees"].Value) != `[{"id":"42","label":"Alex"},{"id":"Other","label":"Other"}]` {
				t.Fatalf("typed patch lost input: %+v", request.Fields)
			}
			state.loading = true
			m.submitConnectorEditor(editor)
			if m.liveTaskRequests[task.ID].RequestID != "" {
				t.Fatal("pending renewal admitted a write")
			}
			m.finishConnectorTaskSegment(task.ID, state, "", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Revoked"))
			m.submitConnectorEditor(editor)
			view.Frame()
			if m.connectorTaskEditor != nil || view.HasText("existing, too") ||
				view.HasText("Add repository label") || m.liveTaskRequests[task.ID].RequestID != "" {
				t.Fatalf("revocation retained a draft or allowed a protected write: %v", view.Texts())
			}
		})
	}
}

func TestTaskDetail164ManagedActionUsesScopedCapability(t *testing.T) {
	editor := connectorTaskEditor{actionMode: true, action: "resolve", actionValues: map[string]string{"resolution": "completed"},
		actions: []protocol.StateAction{{ID: "resolve", Required: []protocol.FieldDefinition{{ID: "resolution", Type: protocol.FieldText}}}}}
	request, ok := editor.editRequest()
	if !ok || request.Action != "resolve" || string(request.ActionFields["resolution"].Value) != `"completed"` {
		t.Fatalf("scoped action did not preserve required input: %+v", request)
	}
	editor.actions = nil
	if _, ok := editor.editRequest(); ok {
		t.Fatal("an action absent from metadata was accepted")
	}
}
