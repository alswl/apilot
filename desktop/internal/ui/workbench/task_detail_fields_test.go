package workbench

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

func testTaskInventoryField(id, label string, value protocol.FieldValue) common.WorkbenchTaskInventoryField {
	return common.WorkbenchTaskInventoryField{ID: id, Label: label, Value: value, Synchronized: true}
}

func setTestTaskInventory(m *mockup, task *sourceObject, rows []common.WorkbenchTaskInventoryField) *connectorTaskDetailState {
	detail := m.taskDetailUI(task.ID)
	state := m.newSourceSegment(task, "field_inventory")
	detail.fieldInventory = state
	evidence := "live_connector"
	if task.Kind == common.WorkbenchObsidianTasks || task.Kind == common.WorkbenchGitHubRepository || task.Kind == common.WorkbenchGitHubIssues {
		evidence = "source_snapshot"
	}
	m.finishConnectorTaskSegment(task.ID, state, "", common.WorkbenchTaskDetail{
		TaskID: task.ID, ScopeID: task.ConnectionID, Version: "v1", Segment: "field_inventory",
		Inventory: &common.WorkbenchTaskFieldInventory{
			Evidence: evidence, ConnectorID: task.Kind, Namespace: "fixture", SchemaVersion: 1,
			AuthorizationGeneration: 1, Fields: rows, Originals: rows, OriginalsComplete: true,
			Common: map[string]protocol.FieldValue{"priority": protocol.Value(protocol.FieldNumber, 0)},
		},
	}, nil)
	return state
}

func TestTaskDetailFieldsEditorAndAuthorization(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	task := &m.objects[0]
	task.NativeFields = map[string]string{"native.custom": "Untrusted list field"}
	m.openTask(0)
	m.prepareTaskSource(task)
	detail := m.taskDetailUI(task.ID)
	detail.connectorDetail = m.newSourceSegment(task, "description")
	detail.connectorDetail.loaded = true
	detail.connectorHeader = m.newSourceSegment(task, "top_fields")
	detail.connectorHeader.loaded = true
	field := testTaskInventoryField("custom", "Custom", protocol.Value(protocol.FieldText, "Authorized value"))
	stale := setTestTaskInventory(m, task, []common.WorkbenchTaskInventoryField{field})
	view := ui.NewTester(func(c *ui.Context) {
		m.taskPageProperties(c.Key("properties"), task)
		m.dispatchKeyboard(c.Key("keyboard"), nil)
	}, 700, 620)
	if !view.HasText("Edit Fields…") || !view.HasText("0") || view.HasText("Authorized value") || view.HasText("Untrusted list field") {
		t.Fatalf("initial fields: %v", view.Texts())
	}
	click(t, view, "Edit Fields…")
	if detail.fieldDraft == nil || !view.Focused("Cancel") {
		t.Fatalf("editor did not receive focus: %v", view.Texts())
	}
	click(t, view, "Custom · Source")
	click(t, view, "Move up Custom · Source")
	click(t, view, "Save")
	if detail.fieldDraft != nil || !view.HasText("Authorized value") || !view.Focused("Edit Fields…") {
		t.Fatalf("saved fields or focus: %v", view.Texts())
	}
	saved := m.detailFieldLayouts.value.Layouts[detailFieldLayoutKey(task.Kind)]
	positions := detailVisiblePositions(saved.Slots, func() map[string]detailFieldRow {
		rows, _ := indexDetailFieldRows(detailFields(currentFieldInventory(detail)))
		return rows
	}())
	if len(positions) != 2 || saved.Slots[positions[0]].Key == "common:priority" {
		t.Fatalf("reorder did not persist: %+v", saved)
	}

	click(t, view, "Edit Fields…")
	click(t, view, "Custom · Source")
	view.Key(0, ui.KeyEscape)
	if detail.fieldDraft != nil || !view.HasText("Authorized value") {
		t.Fatalf("Escape changed saved visibility: %v", view.Texts())
	}

	detail.invalidateFieldEvidence()
	m.finishConnectorTaskSegment(task.ID, stale, "", stale.page, nil)
	view.Frame()
	if view.HasText("Authorized value") || view.HasText("0") {
		t.Fatalf("invalidated or late response supplied fields: %v", view.Texts())
	}
	setTestTaskInventory(m, task, nil)
	view.Frame()
	if view.HasText("Authorized value") || !view.HasText("0") {
		t.Fatalf("withdrawal did not preserve remaining authorized fields: %v", view.Texts())
	}
	field.Label = "Renamed"
	setTestTaskInventory(m, task, []common.WorkbenchTaskInventoryField{field})
	view.Frame()
	if !view.HasText("Authorized value") || !view.HasText("Renamed · Source") {
		t.Fatalf("restored field did not retain its layout: %v", view.Texts())
	}

	click(t, view, "Edit Fields…")
	click(t, view, "Renamed · Source")
	click(t, view, "Save")
	if view.HasText("Authorized value") {
		t.Fatal("hidden row remained visible")
	}
	detail.sourceOpen = true
	source := ui.NewTester(func(c *ui.Context) { m.sourceInformation(c, task) }, 700, 620)
	if !source.HasText("Authorized value") {
		t.Fatalf("source disclosure lost an explicitly hidden original: %v", source.Texts())
	}
}

func TestTaskDetailFieldLayoutsPersistDormantSlotsAndConflict(t *testing.T) {
	dir := t.TempDir()
	var initial, stale, restarted detailFieldLayoutStore
	for _, store := range []*detailFieldLayoutStore{&initial, &stale, &restarted} {
		store.load(dir)
	}
	kind := detailFieldLayoutKey(managedGitHub)
	slots := []detailFieldSlot{{Key: "source:one", Visible: true}, {Key: "source:dormant"}, {Key: "source:two", Visible: true}}
	if err := initial.save(kind, 0, slots); err != nil {
		t.Fatal(err)
	}
	if err := stale.save(kind, 0, nil); !errors.Is(err, errDetailFieldLayoutChanged) {
		t.Fatalf("stale writer did not conflict: %v", err)
	}
	restarted.load(dir)
	got := restarted.value.Layouts[kind]
	if got.Revision != 1 || !slices.Equal(got.Slots, slots) || detailFieldLayoutKey(common.WorkbenchGitHubRepository) != kind {
		t.Fatalf("restored layout or family: %+v", got)
	}
	rows := map[string]detailFieldRow{"source:one": {}, "source:two": {}}
	if active := detailVisiblePositions(got.Slots, rows); !slices.Equal(active, []int{0, 2}) {
		t.Fatalf("dormant slot was not reserved: %v", active)
	}
	if other, err := loadDetailFieldLayouts(filepath.Join(t.TempDir(), "task-detail-layouts.json")); err != nil || len(other.Layouts) != 0 {
		t.Fatal("layout crossed profile boundaries")
	}
}

func TestTaskDetailFieldFailuresKeepManualRetryAndDiscardDraft(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	task := &m.objects[0]
	m.openTask(0)
	m.prepareTaskSource(task)
	detail := m.taskDetailUI(task.ID)
	state := setTestTaskInventory(m, task, nil)
	view := ui.NewTester(func(c *ui.Context) { m.taskFields(c, task) }, 700, 620)
	click(t, view, "Edit Fields…")
	header := m.taskHeaderState(task)
	m.finishConnectorTaskSegment(task.ID, header, "", common.WorkbenchTaskDetail{}, common.Err("SOURCE_UNAVAILABLE", "Temporary header outage"))
	if detail.fieldInventory != state || currentFieldInventory(detail) == nil {
		t.Fatal("header failure cleared independent current inventory")
	}
	m.finishConnectorTaskSegment(task.ID, state, "", common.WorkbenchTaskDetail{}, common.Err("SOURCE_UNAVAILABLE", "Temporary inventory outage"))
	for range 3 {
		view.Frame()
		if detail.fieldDraft != nil || detail.fieldInventory != state || detail.connectorHeader != header ||
			state.loading || header.loading || !view.HasText("Retry") {
			t.Fatalf("inventory failure lost the stable retry or kept the draft: %v", view.Texts())
		}
	}
	click(t, view, "Retry")
	if !state.loading {
		t.Fatal("manual retry did not start")
	}
	setTestTaskInventory(m, task, nil)
	view.Frame()
	click(t, view, "Edit Fields…")
	m.setLiveStale(true)
	m.finishConnectorTaskSegment(task.ID, state, "", common.WorkbenchTaskDetail{}, common.Err("FORBIDDEN", "Late response"))
	if detail.fieldDraft != nil || detail.fieldInventory != nil || detail.sourceDenied {
		t.Fatal("stale response changed a newer access state")
	}
}

func TestTaskDetailFieldSaveKeepsDraftOnConflictAndWriteFailure(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	task := &m.objects[0]
	m.openTask(0)
	m.prepareTaskSource(task)
	detail := m.taskDetailUI(task.ID)
	setTestTaskInventory(m, task, nil)
	dir := t.TempDir()
	m.detailFieldLayouts.load(dir)
	var other detailFieldLayoutStore
	other.load(dir)
	key := detailFieldLayoutKey(task.Kind)
	view := ui.NewTester(func(c *ui.Context) { m.taskFields(c, task) }, 700, 620)
	click(t, view, "Edit Fields…")
	draft := detail.fieldDraft
	click(t, view, "Priority")
	edited := slices.Clone(draft.slots)
	if err := other.save(key, 0, []detailFieldSlot{{Key: "common:priority", Visible: true}}); err != nil {
		t.Fatal(err)
	}
	click(t, view, "Save")
	if detail.fieldDraft != draft || !slices.Equal(draft.slots, edited) || m.detailFieldLayouts.value.Layouts[key].Revision != 1 {
		t.Fatal("conflict lost the draft or the other writer's revision")
	}
	path := m.detailFieldLayouts.path
	m.detailFieldLayouts.path = filepath.Join(path, "bad-parent.json")
	click(t, view, "Save")
	if detail.fieldDraft != draft || !slices.Equal(draft.slots, edited) || m.detailFieldLayouts.value.Layouts[key].Revision != 1 {
		t.Fatal("failed local write changed the draft or last saved data")
	}
	m.detailFieldLayouts.path = path
	click(t, view, "Save")
	var restarted detailFieldLayoutStore
	restarted.load(dir)
	if saved := restarted.value.Layouts[key]; detail.fieldDraft != nil || saved.Revision != 2 || !slices.Equal(saved.Slots, edited) {
		t.Fatalf("retry did not persist the retained draft: %+v", saved)
	}
}

func TestTaskDetailFieldsManagedGitHubStatusUsesCurrentCommon(t *testing.T) {
	old := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(old) })
	m := connectorUIFixture()
	task := &m.objects[0]
	task.State = "open"
	m.openTask(0)
	m.prepareTaskSource(task)
	state := setTestTaskInventory(m, task, nil)
	state.page.Inventory.Common["state"] = protocol.Value(protocol.FieldText, "cancelled")
	view := ui.NewTester(func(c *ui.Context) { m.taskFields(c, task) }, 700, 620)
	if !view.HasText(tr(workbenchStateLabel("cancelled"))) || view.HasText(tr(workbenchStateLabel("open"))) {
		t.Fatalf("default Status did not use current Common state: %v", view.Texts())
	}
}

func TestTaskDetailFieldsQueryPropertiesUseCurrentAuthorizedValues(t *testing.T) {
	m := connectorUIFixture()
	task := &m.objects[0]
	m.openTask(0)
	m.prepareTaskSource(task)
	field := common.WorkbenchQueryField{
		ID: "effort", Name: "Query Effort", Type: "text",
		Mappings: map[string]common.WorkbenchQueryMapping{task.ConnectionID: {Kind: "native", Key: "effort"}},
	}
	m.customQuery.config.Fields = []common.WorkbenchQueryField{field}
	old := "Old query value"
	m.customQuery.result = &common.WorkbenchTaskQueryResult{Items: []common.WorkbenchQueryItem{{
		Task: common.WorkbenchTask{ID: task.ID}, Fields: map[string]common.WorkbenchQueryValue{field.ID: {Text: &old}},
	}}}
	state := setTestTaskInventory(m, task, nil)
	state.page.Inventory.Originals = []common.WorkbenchTaskInventoryField{
		testTaskInventoryField("effort", "Unconfigured original", protocol.Value(protocol.FieldText, "Current query input")),
	}
	properties := ui.NewTester(func(c *ui.Context) { m.taskProperties(c, task) }, 700, 620)
	fields := ui.NewTester(func(c *ui.Context) { m.taskFields(c, task) }, 700, 620)
	if !properties.HasText("Query Effort") || !properties.HasText("Current query input") ||
		properties.HasText(old) || fields.HasText("Query Effort") || fields.HasText("Current query input") {
		t.Fatalf("query properties used a stale projection or populated Fields: %v / %v", properties.Texts(), fields.Texts())
	}
	state.page.Inventory.Originals = nil
	properties.Frame()
	if properties.HasText("Query Effort") || properties.HasText("Current query input") || properties.HasText(old) {
		t.Fatalf("withdrawn query input remained visible: %v", properties.Texts())
	}
}
