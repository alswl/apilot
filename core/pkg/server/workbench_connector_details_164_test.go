package server

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
)

func TestTaskDetail164LiveFieldChain(t *testing.T) {
	api, auth, dir, runtime := openScopeEditFixture(t, "scope-edit-paged")
	var saved common.WorkbenchConnectorSaveResult
	api.call("PUT", "/connector-connections", common.WorkbenchConnectorSaveInput{
		AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
		Scopes: []common.WorkbenchConnectorSelection{{ScopeType: protocol.ScopeSpace, Config: map[string]any{"target": "beta", "filter": "beta-only"}}},
	}, &saved)
	scope := saved.Scopes[0].ScopeID
	uc01Wait(t, func() bool { return api.scopeTasks(scope).Total == 1 })
	task := api.scopeTasks(scope).Items[0]
	read := func(segment, cursor string, scopes ...string) (common.WorkbenchTaskDetail, error) {
		return runtime.Service.WorkbenchConnectorTaskDetail(context.Background(), task.ID, segment, cursor, scopes...)
	}
	mustRead := func(segment, cursor string) common.WorkbenchTaskDetail {
		t.Helper()
		got, err := read(segment, cursor, scope)
		if err != nil || got.Cached || got.TaskID != task.ID || got.ScopeID != scope || got.Segment != segment {
			t.Fatalf("read %s: %+v, %v", segment, got, err)
		}
		return got
	}
	assertUnavailable := func(segment, cursor, expectedCode string, scopes ...string) {
		t.Helper()
		got, err := read(segment, cursor, scopes...)
		if err == nil || common.ProtocolError(err).Code != expectedCode || got.Inventory != nil || len(got.Fields)+len(got.TopFields)+len(got.Items) != 0 || got.NextPage != "" || got.Cached {
			t.Fatalf("read %s: want %s and no source content, got %+v, %v", segment, expectedCode, got, err)
		}
	}
	modePath := filepath.Join(dir, "managed-connectors", scopeEditFixtureID, "top-fields-page-mode")
	setMode := func(mode string) {
		t.Helper()
		if err := os.WriteFile(modePath, []byte(mode), 0600); err != nil {
			t.Fatal(err)
		}
	}

	first := mustRead("fields", "")
	second := mustRead("fields", first.NextPage)
	third := mustRead("fields", second.NextPage)
	if first.NextPage == "" || first.NextPage == "tier" || second.NextPage == "" ||
		third.NextPage != "" || first.Version != third.Version ||
		second.Fields["external_tier"].Type != protocol.FieldOption ||
		third.Fields["reporting_project"].Type != protocol.FieldOption {
		t.Fatalf("field chain: first=%+v second=%+v third=%+v", first, second, third)
	}
	full := mustRead("field_inventory", "")
	if full.Inventory == nil || full.NextPage != "" {
		t.Fatalf("incomplete inventory: %+v", full)
	}
	foundLastPage := false
	for _, field := range full.Inventory.Fields {
		if field.ID == "reporting_project" && field.Value.Type == protocol.FieldOption {
			foundLastPage = true
		}
	}
	if !foundLastPage {
		t.Fatal("field from the last page was absent from the inventory")
	}
	header := mustRead("top_fields", "")
	if len(header.TopFields) != 4 || string(header.TopFields[2].Value.Value) != "false" || string(header.TopFields[3].Value.Value) != "0" {
		t.Fatalf("top fields: %+v", header)
	}
	assertUnavailable("fields", "tier", "INVALID_ARGUMENT", scope)
	assertUnavailable("comments", first.NextPage, "CONFLICT", scope)
	assertUnavailable("fields", first.NextPage, "FORBIDDEN", "other-scope")

	setMode("empty-catalog")
	legacy := mustRead("field_inventory", "").Inventory
	wantLabels := map[string]string{
		"reporting_project": "Reporting project", "external_tier": "Tier", "flagged": "Flagged", "estimate": "Estimate",
	}
	if len(legacy.Fields) != len(wantLabels) || len(legacy.Common) != 0 ||
		len(legacy.Originals) != len(wantLabels) || legacy.OriginalsComplete {
		t.Fatalf("empty catalog disclosed fields outside the header contract: %+v", legacy)
	}
	for _, row := range legacy.Fields {
		if label, exists := wantLabels[row.ID]; !exists || row.Label != label || !row.Synchronized {
			t.Fatalf("unconfirmed legacy row: %+v", row)
		}
	}
	setMode("catalog-hide-tier")
	modern := mustRead("field_inventory", "").Inventory
	for _, row := range modern.Fields {
		if row.ID == "external_tier" {
			t.Fatal("a live declared header field bypassed a nonempty catalog")
		}
	}
	firstCurrently := mustRead("fields", "")
	secondCurrently := mustRead("fields", firstCurrently.NextPage)
	if secondCurrently.Fields["external_tier"].Type != "" ||
		slices.ContainsFunc(mustRead("top_fields", "").TopFields, func(row common.WorkbenchTaskTopField) bool { return row.ID == "external_tier" }) {
		t.Fatal("catalog-hidden field escaped through the ordinary or header route")
	}
	assertUnavailable("fields", first.NextPage, "CONFLICT", scope)
	setMode("duplicate")
	assertUnavailable("fields", "", "CONFLICT", scope)
	assertUnavailable("top_fields", "", "CONFLICT", scope)
	setMode("catalog-null")
	if received := mustRead("field_inventory", "").Inventory; len(received.Fields) != 0 {
		t.Fatalf("null catalog supplied an eligibility grant: %+v", received)
	}
	setMode("catalog-unsupported")
	assertUnavailable("field_inventory", "", "SOURCE_UNAVAILABLE", scope)

	setMode("temporary")
	assertUnavailable("fields", "", "SOURCE_UNAVAILABLE", scope)
	assertUnavailable("field_inventory", "", "SOURCE_UNAVAILABLE", scope)
	assertUnavailable("fields", first.NextPage, "SOURCE_UNAVAILABLE", scope)
	assertUnavailable("top_fields", "", "SOURCE_UNAVAILABLE", scope)
	setMode("mixed")
	assertUnavailable("field_inventory", "", "CONFLICT", scope)
	setMode("cycle")
	assertUnavailable("field_inventory", "", "SOURCE_UNAVAILABLE", scope)
	setMode("limit")
	assertUnavailable("field_inventory", "", "SOURCE_UNAVAILABLE", scope)
	setMode("all-first")
	assertUnavailable("field_inventory", first.NextPage, "INVALID_ARGUMENT", scope)
	assertUnavailable("top_fields", "", "INVALID_ARGUMENT", scope)
	setMode("")
	recovered := mustRead("fields", "")
	if again := mustRead("fields", recovered.NextPage); again.Fields["external_tier"].Type != protocol.FieldOption {
		t.Fatalf("recovered chain: %+v", again)
	}
}

func TestTaskDetail164SourceInformationAndDenial(t *testing.T) {
	api, fixture, _, scopes := prepareRemainingMVP(t)
	scope := scopes["PAY"].ScopeID
	tasks := api.scopeTasks(scope).Items
	first, second := tasks[0].ID, tasks[1].ID
	var initial, last, fields common.WorkbenchTaskDetail
	api.call("GET", "/tasks/"+first+"/detail?segment=comments", nil, &initial)
	api.call("GET", "/tasks/"+first+"/detail?segment=comments&page="+initial.NextPage, nil, &last)
	api.call("GET", "/tasks/"+first+"/detail?segment=fields", nil, &fields)
	if len(last.Items) != 1 || last.Items[0].ID != "comments-2" || last.NextPage != "" ||
		fields.Fields["promised"].Type != protocol.FieldDate {
		t.Fatalf("source information: comments=%+v fields=%+v", last, fields)
	}
	// A live field omission under the same provider version takes precedence.
	writeUC01JSON(t, fixture, map[string]any{"removed_field": "promised"})
	var changed common.WorkbenchTaskDetail
	api.call("GET", "/tasks/"+first+"/detail?segment=fields", nil, &changed)
	if _, exists := changed.Fields["promised"]; exists || changed.Version != fields.Version {
		t.Fatalf("detail after omission: %+v", changed)
	}
	testTaskDetail164HTTPError(t, api, second, initial.NextPage, 409)
	sibling := api.scopeTasks(scopes["OPS"].ScopeID).Items[0].ID
	testTaskDetail164HTTPError(t, api, sibling, initial.NextPage, 409)
	writeUC01JSON(t, fixture, map[string]any{"detail_error": "denied"})
	testTaskDetail164HTTPError(t, api, first, initial.NextPage, 403)
}

func testTaskDetail164HTTPError(t *testing.T, api uc01TestAPI, id, page string, status int) {
	t.Helper()
	req := httptest.NewRequest("GET", workbenchPath+"/tasks/"+id+"/detail?segment=comments&page="+page, nil)
	req.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
	response := httptest.NewRecorder()
	api.handler.ServeHTTP(response, req)
	if response.Code != status || strings.Contains(response.Body.String(), `"items":`) || strings.Contains(response.Body.String(), `"next_page":`) {
		t.Fatalf("want HTTP %d and no detail payload, got %d %s", status, response.Code, response.Body.String())
	}
}

func TestTaskDetail164InventoryDisclosure(t *testing.T) {
	api, fixture := prepareUC01TestAPI(t)
	connect := func(account string) (string, string, string) {
		t.Helper()
		writeUC01JSON(t, fixture, map[string]any{"inventory_fixture": true, "account": account})
		auth := api.status(api.start(""), func(a common.WorkbenchConnectorAuthorization) bool { return a.Status != "waiting" })
		if auth.Status != "authorized" {
			t.Fatalf("authorization: %+v", auth)
		}
		var saved common.WorkbenchConnectorSaveResult
		api.call("PUT", "/connector-connections", common.WorkbenchConnectorSaveInput{
			AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
			Scopes: []common.WorkbenchConnectorSelection{{Config: map[string]any{"project": "PAY"}}},
		}, &saved)
		scope := saved.Scopes[0].ScopeID
		uc01Wait(t, func() bool { return api.scopeTasks(scope).Total == 2 })
		task := api.scopeTasks(scope).Items[0]
		return saved.ConnectionID, scope, task.ID
	}
	connectionA, scopeA, taskA := connect("inventory-a")
	connectionB, scopeB, taskB := connect("inventory-b")
	if connectionA == connectionB || scopeA == scopeB || taskA == taskB {
		t.Fatal("fixture did not produce isolated connections")
	}
	inventory := func(task, scope string) (common.WorkbenchTaskDetail, map[string]common.WorkbenchTaskInventoryField) {
		t.Helper()
		var detail common.WorkbenchTaskDetail
		api.call("GET", "/tasks/"+task+"/detail?segment=field_inventory&scope_id="+scope, nil, &detail)
		if detail.Inventory == nil || detail.Cached || detail.NextPage != "" || detail.ScopeID != scope || detail.TaskID != task {
			t.Fatalf("invalid inventory response: %+v", detail)
		}
		fields := map[string]common.WorkbenchTaskInventoryField{}
		for _, row := range detail.Inventory.Fields {
			fields[row.ID] = row
		}
		return detail, fields
	}
	api.call("PUT", "/tasks/"+taskA+"/labels", map[string]any{"names": []string{"local-only"}}, nil)
	a, fieldsA := inventory(taskA, scopeA)
	b, fieldsB := inventory(taskB, scopeB)
	noteA, noteB := fieldsA["inventory_note"], fieldsB["inventory_note"]
	if a.Inventory.Namespace == "" || a.Inventory.Namespace != b.Inventory.Namespace ||
		noteA.Label != "Inventory note" || !noteA.Synchronized || !noteB.Synchronized || len(noteA.CommonFields) != 0 ||
		!strings.HasPrefix(string(noteA.Value.Value), `"inventory-a/PAY/`) ||
		!strings.HasPrefix(string(noteB.Value.Value), `"inventory-b/PAY/`) {
		t.Fatalf("isolated positive evidence: %+v %+v", noteA, noteB)
	}
	for id, want := range map[string]string{"inventory_zero": "0", "inventory_false": "false", "inventory_empty": `""`} {
		if got := fieldsA[id]; !got.Synchronized || string(got.Value.Value) != want {
			t.Errorf("%s: %+v", id, got)
		}
	}
	if _, exists := fieldsA["inventory_missing"]; exists {
		t.Fatal("catalog-only field was disclosed")
	}

	for _, blank := range []string{"", " 	 "} {
		writeUC01JSON(t, fixture, map[string]any{"inventory_fixture": true, "account": "inventory-b", "inventory_label": blank})
		_, fields := inventory(taskA, scopeA)
		got := fields[noteA.ID]
		if got.ID != noteA.ID || got.Label != noteA.ID || !got.Synchronized || !protocol.FieldEqual(got.Value, noteA.Value) {
			t.Fatalf("authorized fallback for label %q: %+v", blank, got)
		}
	}
	writeUC01JSON(t, fixture, map[string]any{
		"inventory_fixture": true, "account": "inventory-b", "inventory_label": "", "inventory_hide_catalog": true,
	})
	hiddenResult, hidden := inventory(taskA, scopeA)
	if slices.ContainsFunc(hiddenResult.Inventory.Originals, func(row common.WorkbenchTaskInventoryField) bool { return row.ID == noteA.ID }) {
		t.Fatal("a field omitted by the modern catalog remained in originals")
	}
	if _, exists := hidden[noteA.ID]; exists {
		t.Fatal("field missing from the live catalog was disclosed")
	}

	writeUC01JSON(t, fixture, map[string]any{"inventory_fixture": true, "account": "inventory-b", "inventory_label": "", "removed_field": "inventory_note"})
	after, changed := inventory(taskA, scopeA)
	if _, exists := changed["inventory_note"]; exists || after.Version != a.Version ||
		after.Inventory.SnapshotVersion != a.Inventory.SnapshotVersion {
		t.Fatalf("stale field after withdrawal: %+v", after.Inventory)
	}
	if slices.ContainsFunc(after.Inventory.Originals, func(row common.WorkbenchTaskInventoryField) bool { return row.ID == noteA.ID }) {
		t.Fatal("withdrawn field remained in originals")
	}
	writeUC01JSON(t, fixture, map[string]any{
		"inventory_fixture": true, "account": "inventory-b",
		"inventory_catalog_status": "complete", "inventory_catalog_empty": true,
	})
	empty, _ := inventory(taskA, scopeA)
	if !empty.Inventory.OriginalsComplete || len(empty.Inventory.Originals) != 0 || len(empty.Inventory.Fields) != 0 {
		t.Fatalf("authoritative empty catalog was treated as unsupported: %+v", empty.Inventory)
	}
	writeUC01JSON(t, fixture, map[string]any{
		"inventory_fixture": true, "account": "inventory-b",
		"inventory_catalog_status": "unsupported", "inventory_catalog_empty": true,
	})
	detailOnly, configurable := inventory(taskA, scopeA)
	originals := make(map[string]common.WorkbenchTaskInventoryField)
	for _, row := range detailOnly.Inventory.Originals {
		originals[row.ID] = row
	}
	if !detailOnly.Inventory.OriginalsComplete || len(detailOnly.Inventory.Common) != 0 ||
		string(originals["inventory_empty"].Value.Value) != `""` ||
		!protocol.FieldEqual(configurable[noteA.ID].Value, noteA.Value) || configurable[noteA.ID].Label != noteA.ID {
		t.Fatalf("live unsupported-catalog originals/configurable partition: %+v", detailOnly.Inventory)
	}
	if raw, exists := originals["promised"]; !exists || raw.Synchronized || configurable["promised"].ID != "" {
		t.Fatalf("detail-only field had incorrect eligibility: %+v / %+v", raw, configurable["promised"])
	}
	var snapshot common.WorkbenchTask
	api.call("GET", "/tasks/"+taskA, nil, &snapshot)
	page := api.scopeTasks(scopeA)
	if len(snapshot.NativeFields) != 0 || len(page.Items[0].NativeFields) != 0 || snapshot.Priority != nil || page.Items[0].Priority != nil {
		t.Fatalf("snapshot disclosure or list projection changed: %+v %+v", snapshot, page.Items[0])
	}
	writeUC01JSON(t, fixture, map[string]any{"inventory_fixture": true, "account": "inventory-b", "inventory_label": "Renamed note"})
	restoredInventory, restored := inventory(taskA, scopeA)
	if restored["inventory_note"].Label != "Renamed note" || string(restored["inventory_note"].Value.Value) != string(noteA.Value.Value) {
		t.Fatal("fresh authorization did not restore the expected field")
	}
	if string(restoredInventory.Inventory.Common["priority"].Value) != "2" {
		t.Fatal("authorized common priority was not returned by inventory")
	}
	writeUC01JSON(t, fixture, map[string]any{"inventory_fixture": true, "account": "inventory-b", "removed_field": "priority"})
	withoutPriority, _ := inventory(taskA, scopeA)
	if _, exists := withoutPriority.Inventory.Common["priority"]; exists {
		t.Fatal("withdrawn common priority was disclosed")
	}
	if len(withoutPriority.Inventory.LocalLabels) != 1 || withoutPriority.Inventory.LocalLabels[0].Name != "local-only" {
		t.Fatalf("independent local label was lost: %+v", withoutPriority.Inventory.LocalLabels)
	}
	var filtered common.WorkbenchPage
	api.call("GET", "/tasks?scope_id="+scopeA+"&priority=2", nil, &filtered)
	if filtered.Total != 2 || filtered.Items[0].Priority != nil || filtered.Items[0].Title == "" || filtered.Items[0].TargetVersion == "" {
		t.Fatalf("filter or task identity changed: %+v", filtered)
	}
	var query common.WorkbenchTaskQueryResult
	api.call("POST", "/task-query", common.WorkbenchTaskQuery{
		Timezone: "UTC", SourceIDs: []string{scopeA}, Expression: "task.priority == 2",
	}, &query)
	if query.QueryTotal != 2 || len(query.Items) != 2 || query.Items[0].Task.Priority != nil {
		t.Fatalf("query filtering or embedded snapshot changed: %+v", query)
	}
}

func TestTaskDetail164LateManagedInventory(t *testing.T) {
	api, fixture, _, scopes := prepareRemainingMVP(t)
	scope := scopes["PAY"].ScopeID
	task := api.scopeTasks(scope).Items[0]
	writeUC01JSON(t, fixture, map[string]any{"inventory_barrier": true})
	dir := filepath.Dir(fixture)
	path := workbenchPath + "/tasks/" + task.ID + "/detail?segment=field_inventory&scope_id=" + scope
	request := httptest.NewRequest("GET", path, nil)
	request.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
	response := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		api.handler.ServeHTTP(response, request)
		close(done)
	}()
	release := func() {
		if err := os.WriteFile(filepath.Join(dir, "inventory-release"), nil, 0600); err != nil {
			t.Error(err)
		}
	}
	defer release()
	uc01Wait(t, func() bool {
		_, err := os.Stat(filepath.Join(dir, "inventory-entered"))
		return err == nil
	})
	api.call("PUT", "/connections/"+scope+"/paused", map[string]any{"version": task.ConnectionVersion, "paused": true}, nil)
	release()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight inventory did not return")
	}
	if response.Code != 409 || strings.Contains(response.Body.String(), `"inventory":`) {
		t.Fatalf("old observation published after pause: %d %s", response.Code, response.Body.String())
	}
}

func TestTaskDetail164LocalInventory(t *testing.T) {
	api, _ := prepareUC01TestAPI(t)
	receipt := api.submit(common.WorkbenchTaskWrite{
		RequestID: "local-164", ConnectionID: common.DefaultWorkbenchLocalID, ConnectionVersion: 1,
		Title: "Local task", Body: "Local body",
	}, "confirmed")
	api.call("PUT", "/tasks/"+receipt.SourceObjectID+"/labels", map[string]any{"names": []string{"local-only"}}, nil)
	var detail common.WorkbenchTaskDetail
	api.call("GET", "/tasks/"+receipt.SourceObjectID+"/detail?segment=field_inventory&scope_id="+common.DefaultWorkbenchLocalID, nil, &detail)
	if detail.Inventory == nil || detail.Inventory.Evidence != "local" ||
		string(detail.Inventory.Common["title"].Value) != `"Local task"` ||
		len(detail.Inventory.LocalLabels) != 1 || detail.Inventory.LocalLabels[0].Name != "local-only" {
		t.Fatalf("local inventory: %+v", detail.Inventory)
	}
}
