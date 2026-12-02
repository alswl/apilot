package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/integrations"
)

const scopeEditFixtureID = "synthetic-scope-edit"

func openScopeEditFixture(t *testing.T, mode string) (uc01TestAPI, common.WorkbenchConnectorAuthorization, string, *Runtime) {
	t.Helper()
	t.Setenv("APILOT_DEV_CONNECTOR_MANIFEST", "")
	packages, dir := t.TempDir(), t.TempDir()
	const connector = scopeEditFixtureID
	cmd := exec.Command("bash", "../../../scripts/build-scoped-connector-fixture.sh", packages, "0.1.0", connector, mode)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build synthetic package: %v\n%s", err, out)
	}
	trust, err := os.ReadFile(filepath.Join(packages, "connector-publishers.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "connector-publishers.json"), trust, 0600); err != nil {
		t.Fatal(err)
	}
	runtime, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Error(err)
		}
	})
	router, _ := workbenchRouter(runtime.Service)
	api := uc01TestAPI{t: t, handler: router}
	api.call(http.MethodPost, "/plugins/import", map[string]string{"path": filepath.Join(packages, connector+"-0.1.0.apilotconnector")}, nil)
	var auth common.WorkbenchConnectorAuthorization
	api.call(http.MethodPost, "/connector-authorizations", common.WorkbenchConnectorLoginInput{ConnectorID: connector}, &auth)
	if got := api.status(auth.ID, func(a common.WorkbenchConnectorAuthorization) bool { return a.Status != "waiting" }); got.Status != "authorized" {
		t.Fatalf("authorization: %+v", got)
	}
	return api, auth, dir, runtime
}

func TestConnectorScopeEdit(t *testing.T) {
	api, auth, dir, _ := openScopeEditFixture(t, "scope-edit")
	router := api.handler
	const connector = scopeEditFixtureID
	var saved common.WorkbenchConnectorSaveResult
	api.call(http.MethodPut, "/connector-connections", common.WorkbenchConnectorSaveInput{
		AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
		Scopes: []common.WorkbenchConnectorSelection{
			{ScopeType: protocol.ScopeSpace, Config: map[string]any{"target": "alpha", "filter": "all", "include_archived": true, "view": "compact"}, WriteEnabled: true},
			{ScopeType: protocol.ScopeProject, Config: map[string]any{"target": "beta", "filter": "all"}},
		},
	}, &saved)
	scope, sibling := saved.Scopes[0].ScopeID, saved.Scopes[1].ScopeID
	uc01Wait(t, func() bool { return api.scopeTasks(scope).Total == 2 && api.scopeTasks(sibling).Total == 1 })
	beforeTasks := api.scopeTasks(scope).Items
	betaIndex := slices.IndexFunc(beforeTasks, func(task common.WorkbenchTask) bool { return task.NativeID == "beta-1" })
	if betaIndex < 0 {
		t.Fatalf("missing overlap in %+v", beforeTasks)
	}
	beta, alpha := beforeTasks[betaIndex], beforeTasks[1-betaIndex]
	annotations := "/tasks/" + beta.ID + "/annotations"
	api.call(http.MethodPut, annotations+"/qa-note", map[string]string{"body": "Keep this local note"}, nil)

	path := "/connector-scopes/" + scope + "/configuration"
	siblingPath := "/connector-scopes/" + sibling + "/configuration"
	var before, beforeSibling common.WorkbenchConnectorScopeEdit
	api.call(http.MethodGet, path, nil, &before)
	api.call(http.MethodGet, siblingPath, nil, &beforeSibling)
	if before.Boundary.ScopeRef != "space:alpha" || before.Boundary.Config["target"] != "alpha" || before.Boundary.Config["filter"] != "all" ||
		before.Boundary.Config["include_archived"] != true || before.Boundary.Config["view"] != "compact" ||
		before.ConfigSchema.Fields["filter"].Control != "select" {
		t.Fatalf("edit read: %+v", before)
	}
	var options common.WorkbenchConnectorOptions
	api.call(http.MethodGet, path+"/options?revision=1&field=target&scope_type=space&search=beta", nil, &options)
	if len(options.Items) != 1 || options.Items[0].Value != "beta" || options.SelectedOption == nil || options.SelectedOption.Value != "alpha" || len(options.ConnectedValues) != 0 {
		t.Fatalf("current selection or search result unavailable: %+v", options)
	}
	options = common.WorkbenchConnectorOptions{}
	api.call(http.MethodGet, path+"/options?revision=1&field=target&scope_type=project&search=beta", nil, &options)
	if len(options.Items) != 1 || options.Items[0].Value != "beta" || len(options.ConnectedValues) != 0 {
		t.Fatalf("edit choices should leave canonical duplicate checks to save: %+v", options)
	}
	options = common.WorkbenchConnectorOptions{}
	filterOptions := path + "/options?revision=1&field=filter&scope_type=project&scope_config=" + url.QueryEscape(`{"target":"alpha"}`)
	api.call(http.MethodGet, filterOptions, nil, &options)
	if !before.ConfigSchema.Fields["filter"].DynamicOptions || !slices.Equal(options.Items, []protocol.ConfigOption{
		{Value: "all", Label: "all"}, {Value: "beta-only", Label: "beta-only"},
	}) || len(options.ConnectedValues) != 0 {
		t.Fatalf("project alpha must offer the filter 'all' already used by sibling project beta: %+v", options)
	}
	// The Add Connection endpoint keeps its existing selected-target hint.
	options = common.WorkbenchConnectorOptions{}
	api.call(http.MethodGet, "/connectors/"+connector+"/options?authorization_id="+auth.ID+"&field=target&scope_type=project&search=beta", nil, &options)
	if !slices.Equal(options.ConnectedValues, []string{"beta"}) {
		t.Fatalf("Add Connection lost its existing target hint: %+v", options)
	}

	expect := func(method, path string, input any, status int, fragment string) {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, workbenchPath+path, bytes.NewReader(raw))
		req.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != status || !strings.Contains(response.Body.String(), fragment) {
			t.Fatalf("%s %s: got %d %s, want %d %q", method, path, response.Code, response.Body.String(), status, fragment)
		}
	}

	db, err := sql.Open("sqlite3", filepath.Join(dir, "apilot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	type stored struct {
		config, ref, access, checkpoint, last, full string
		revision, snapshot, version                 int64
	}
	persisted := func() stored {
		t.Helper()
		var state stored
		err := db.QueryRow(`SELECT config,scope_ref,access_state,sync_checkpoint,last_success,last_full_success,config_revision,snapshot_version,version
			FROM workbench_connections WHERE id=?`, scope).Scan(&state.config, &state.ref, &state.access, &state.checkpoint,
			&state.last, &state.full, &state.revision, &state.snapshot, &state.version)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	baseline := persisted()
	var sourceKey string
	if err := db.QueryRow("SELECT source_key FROM workbench_objects WHERE id=?", beta.ID).Scan(&sourceKey); err != nil || sourceKey != "beta" {
		t.Fatalf("expected stable source key beta, got %q: %v", sourceKey, err)
	}
	assertPrior := func() {
		t.Helper()
		var read common.WorkbenchConnectorScopeEdit
		api.call(http.MethodGet, path, nil, &read)
		if !reflect.DeepEqual(read, before) || persisted() != baseline || api.scopeTasks(scope).Total != 2 {
			t.Fatalf("failed request changed persisted scope: %+v", read)
		}
	}
	duplicate := common.WorkbenchConnectorScopeDraft{Revision: before.Revision, ScopeType: protocol.ScopeProject,
		Config: map[string]any{"target": "beta", "filter": "beta-only"}, SchemaVersion: before.ConfigSchema.Version}
	var duplicatePreview common.WorkbenchConnectorScopePreview
	api.call(http.MethodPost, path+"/preview", duplicate, &duplicatePreview)
	if duplicatePreview.After.ScopeRef != "project:beta" {
		t.Fatalf("expected occupied canonical scope: %+v", duplicatePreview)
	}
	expect(http.MethodPut, path, common.WorkbenchConnectorScopeUpdate{WorkbenchConnectorScopeDraft: duplicate, PreviewToken: duplicatePreview.PreviewToken},
		http.StatusConflict, "Another scope already uses this Connector target")
	assertPrior()

	draft := common.WorkbenchConnectorScopeDraft{Revision: before.Revision, ScopeType: protocol.ScopeSpace,
		Config:        map[string]any{"target": "beta", "filter": "beta-only", "include_archived": false, "view": "expanded", "metadata": map[string]any{"counter": json.Number("9007199254740993")}},
		SchemaVersion: before.ConfigSchema.Version}
	assertExactCounter := func(wire json.RawMessage) {
		t.Helper()
		if !bytes.Contains(wire, []byte(`"counter":9007199254740993`)) {
			t.Fatalf("Core lost the exact scope value on the wire: %s", wire)
		}
	}
	var preview common.WorkbenchConnectorScopePreview
	var wire json.RawMessage
	api.call(http.MethodPost, path+"/preview", draft, &wire)
	assertExactCounter(wire)
	if err := json.Unmarshal(wire, &preview); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(preview.Before, before.Boundary) || preview.After.ScopeRef != "space:beta" ||
		preview.After.Config["filter"] != "beta-only" || preview.PreviewToken == "" {
		t.Fatalf("preview: %+v", preview)
	}
	assertPrior()
	update := common.WorkbenchConnectorScopeUpdate{WorkbenchConnectorScopeDraft: draft, PreviewToken: preview.PreviewToken}
	invalid := update
	invalid.Config = map[string]any{"target": "beta", "filter": "beta-only", "view": "invalid"}
	expect(http.MethodPut, path, invalid, http.StatusBadRequest, "Connector configuration is invalid")
	assertPrior()
	stale := update
	stale.Config = map[string]any{"target": "beta", "filter": "all"}
	expect(http.MethodPut, path, stale, http.StatusConflict, "preview changed")
	assertPrior()

	flag := filepath.Join(dir, "managed-connectors", connector, "deny-scope-access")
	if err := os.WriteFile(flag, nil, 0600); err != nil {
		t.Fatal(err)
	}
	expect(http.MethodPut, path, update, http.StatusForbidden, "access was denied")
	assertPrior()
	if err := os.Remove(flag); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_scope_persist BEFORE UPDATE ON workbench_revision
		BEGIN SELECT RAISE(ABORT, 'synthetic scope persistence failure'); END`); err != nil {
		t.Fatal(err)
	}
	expect(http.MethodPut, path, update, http.StatusInternalServerError, "")
	assertPrior()
	if _, err := db.Exec("DROP TRIGGER fail_scope_persist"); err != nil {
		t.Fatal(err)
	}

	detailPath := "/tasks/" + beta.ID + "/detail?segment=fields&scope_id=" + scope
	var beforeDetail common.WorkbenchTaskDetail
	api.call(http.MethodGet, detailPath, nil, &beforeDetail)
	wantTop := []common.WorkbenchTaskTopField{
		{TaskTopField: protocol.TaskTopField{ID: "reporting_project", Title: "Reporting project"}, Value: protocol.Value(protocol.FieldOption, protocol.Option{ID: "reporting", Label: "Task Reporting"})},
		{TaskTopField: protocol.TaskTopField{ID: "external_tier", Title: "Tier"}, Value: protocol.Value(protocol.FieldOption, protocol.Option{ID: "tier-2", Label: "tier-2"})},
		{TaskTopField: protocol.TaskTopField{ID: "flagged", Title: "Flagged"}, Value: protocol.Value(protocol.FieldBoolean, false)},
		{TaskTopField: protocol.TaskTopField{ID: "estimate", Title: "Estimate"}, Value: protocol.Value(protocol.FieldNumber, 0)},
	}
	if !reflect.DeepEqual(beforeDetail.TopFields, wantTop) {
		t.Fatalf("top fields: %+v", beforeDetail.TopFields)
	}
	var alphaDetail common.WorkbenchTaskDetail
	api.call(http.MethodGet, "/tasks/"+alpha.ID+"/detail?segment=fields", nil, &alphaDetail)
	wantAlpha := []common.WorkbenchTaskTopField{
		{TaskTopField: protocol.TaskTopField{ID: "reporting_project", Title: "Reporting project"}, Value: protocol.Value(protocol.FieldOption, protocol.Option{ID: "planning", Label: "Task Planning"})},
		wantTop[2],
	}
	if !reflect.DeepEqual(alphaDetail.TopFields, wantAlpha) {
		t.Fatalf("task-specific and absent fields: %+v", alphaDetail.TopFields)
	}

	var updated common.WorkbenchConnectorScopeUpdateResult
	api.call(http.MethodPut, path, update, &wire)
	assertExactCounter(wire)
	if err := json.Unmarshal(wire, &updated); err != nil {
		t.Fatal(err)
	}
	api.call(http.MethodGet, path, nil, &wire)
	assertExactCounter(wire)
	var reopened common.WorkbenchConnectorScopeEdit
	if err := json.Unmarshal(wire, &reopened); err != nil || reopened.Revision != updated.Revision ||
		reopened.Boundary.Config["include_archived"] != false || reopened.Boundary.Config["view"] != "expanded" {
		t.Fatalf("saved boolean and enum readback: %s (%v)", wire, err)
	}
	if updated.ScopeID != scope || updated.Revision != before.Revision+1 || updated.SyncStatus != "queued" ||
		!reflect.DeepEqual(updated.Boundary, preview.After) {
		t.Fatalf("saved scope: %+v", updated)
	}
	uc01Wait(t, func() bool { return api.scopeTasks(scope).Total == 1 })
	after := api.scopeTasks(scope).Items[0]
	if after.ID != beta.ID || after.NativeID != "beta-1" || after.ConnectionVersion == beta.ConnectionVersion {
		t.Fatalf("overlap did not keep its identity or advance its binding: %+v", after)
	}
	expect(http.MethodGet, "/tasks/"+alpha.ID, nil, http.StatusNotFound, "")
	expect(http.MethodPut, path, update, http.StatusConflict, "scope or schema changed")
	expect(http.MethodPost, "/task-operations", common.WorkbenchTaskWrite{
		RequestID: "old-scope-write", ConnectionID: scope, ConnectionVersion: beta.ConnectionVersion,
		SourceObjectID: beta.ID, TargetVersion: beta.TargetVersion,
		Fields: map[string]protocol.FieldValue{"title": protocol.Value(protocol.FieldText, "Stale write")},
	}, http.StatusConflict, "Scope write settings changed")
	expect(http.MethodGet, "/tasks/"+beta.ID+"/detail?scope_id="+sibling, nil, http.StatusForbidden, "")
	var notes workbenchItems[common.WorkbenchAnnotation]
	api.call(http.MethodGet, annotations, nil, &notes)
	if len(notes.Items) != 1 || notes.Items[0].Body != "Keep this local note" {
		t.Fatalf("annotation lost: %+v", notes)
	}
	var detail common.WorkbenchTaskDetail
	api.call(http.MethodGet, detailPath, nil, &detail)
	if !reflect.DeepEqual(detail.TopFields, wantTop) {
		t.Fatalf("scope edit changed task top fields: %+v", detail.TopFields)
	}
	var afterSibling common.WorkbenchConnectorScopeEdit
	api.call(http.MethodGet, siblingPath, nil, &afterSibling)
	if api.scopeTasks(sibling).Total != 1 || !reflect.DeepEqual(afterSibling, beforeSibling) {
		t.Fatalf("sibling changed: %+v", afterSibling)
	}
	var overview common.WorkbenchConnectorOverview
	api.call(http.MethodGet, "/connector-connections/"+saved.ConnectionID, nil, &overview)
	for _, candidate := range overview.Scopes {
		if candidate.ScopeID == scope && (candidate.LastRun == nil || candidate.LastRun.Mode != "full" || candidate.LastRun.Status != "success") {
			t.Fatalf("edited scope did not full sync: %+v", candidate)
		}
	}

}

func TestConnectorScopeConfigOverview(t *testing.T) {
	api, auth, dir, runtime := openScopeEditFixture(t, "scope-edit")
	var saved common.WorkbenchConnectorSaveResult
	api.call(http.MethodPut, "/connector-connections", common.WorkbenchConnectorSaveInput{
		AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
		Scopes: []common.WorkbenchConnectorSelection{
			{ScopeType: protocol.ScopeSpace, Config: map[string]any{"target": "alpha", "filter": "all", "include_archived": false}},
			{ScopeType: protocol.ScopeProject, Config: map[string]any{"target": "beta", "filter": "all"}},
		},
	}, &saved)
	api.done(saved.ConnectionID, func(scopes map[string]common.WorkbenchConnectorScopeOverview) bool {
		return scopes["space:alpha"].LastRun.Status == "success" && scopes["project:beta"].LastRun.Status == "success"
	})
	var wire json.RawMessage
	assertAvailability := func(want bool, authState, runState string) {
		t.Helper()
		check := func(raw json.RawMessage, list bool) {
			t.Helper()
			type wireOverview struct {
				Connection map[string]json.RawMessage
				Scopes     []map[string]json.RawMessage
			}
			var result wireOverview
			if list {
				var rows workbenchItems[wireOverview]
				if err := json.Unmarshal(raw, &rows); err != nil || len(rows.Items) != 1 {
					t.Fatalf("connection list: %s (%v)", raw, err)
				}
				result = rows.Items[0]
			} else if err := json.Unmarshal(raw, &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Scopes) != 2 || result.Connection["config_editable"] != nil ||
				bytes.Contains(raw, []byte(`"account_ref"`)) || bytes.Contains(raw, []byte(`"synthetic-account"`)) ||
				bytes.Contains(raw, []byte(`"include_archived"`)) || bytes.Contains(raw, []byte(`"scope_config"`)) {
				t.Fatalf("unexpected overview contents: %s", raw)
			}
			if string(result.Connection["auth_state"]) != `"`+authState+`"` {
				t.Fatalf("unexpected authorization state: %s", raw)
			}
			for _, row := range result.Scopes {
				value, found := row["config_editable"]
				if found != want || want && string(value) != "true" {
					t.Fatalf("config_editable = %s, present = %v, want %v: %s", value, found, want, raw)
				}
				var run common.WorkbenchSyncRun
				if err := json.Unmarshal(row["last_run"], &run); err != nil || run.Status != runState {
					t.Fatalf("unexpected sync state: %s (%v)", raw, err)
				}
			}
		}
		for _, route := range []struct {
			action, path string
			params       any
		}{
			{"list", "/connector-connections", nil},
			{"show", "/connector-connections/" + saved.ConnectionID, map[string]string{"id": saved.ConnectionID}},
		} {
			api.call(http.MethodGet, route.path, nil, &wire)
			check(wire, route.action == "list")
			raw, err := integrations.Call(config.SocketPath(dir), "workbench.connector.connection."+route.action, route.params)
			if err != nil {
				t.Fatal(err)
			}
			check(raw, route.action == "list")
		}
	}
	assertAvailability(true, "authorized", "success")
	db, err := sql.Open("sqlite3", filepath.Join(dir, "apilot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE workbench_sync_runs SET status='running'"); err != nil {
		t.Fatal(err)
	}
	assertAvailability(true, "authorized", "running")
	if _, err := db.Exec("UPDATE workbench_sync_runs SET status='success'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE workbench_connector_connections SET auth_state='auth_required' WHERE id=?", saved.ConnectionID); err != nil {
		t.Fatal(err)
	}
	assertAvailability(true, "auth_required", "success")
	enable := "/plugins/" + scopeEditFixtureID + "/enabled"
	api.call(http.MethodPut, enable, map[string]bool{"enabled": false}, nil)
	assertAvailability(false, "auth_required", "success")
	api.call(http.MethodPut, enable, map[string]bool{"enabled": true}, nil)
	assertAvailability(true, "auth_required", "success")

	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "connector-packages"), filepath.Join(dir, "unavailable-packages")); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	api.handler, _ = workbenchRouter(restarted.Service)
	assertAvailability(false, "auth_required", "success")
}

func TestConnectorTopFieldsPagination(t *testing.T) {
	api, auth, dir, _ := openScopeEditFixture(t, "scope-edit-paged")
	var saved common.WorkbenchConnectorSaveResult
	api.call(http.MethodPut, "/connector-connections", common.WorkbenchConnectorSaveInput{
		AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
		Scopes: []common.WorkbenchConnectorSelection{{ScopeType: protocol.ScopeSpace, Config: map[string]any{"target": "beta", "filter": "beta-only"}}},
	}, &saved)
	scope := saved.Scopes[0].ScopeID
	uc01Wait(t, func() bool { return api.scopeTasks(scope).Total == 1 })
	task := api.scopeTasks(scope).Items[0]
	path := "/tasks/" + task.ID + "/detail?scope_id=" + scope
	header := path + "&segment=top_fields"
	var first, second, third common.WorkbenchTaskDetail
	api.call(http.MethodGet, path+"&segment=fields", nil, &first)
	if first.NextPage != "tier" || first.Fields["reporting_project"].Type != "" || len(first.TopFields) != 2 {
		t.Fatalf("ordinary initial page: %+v", first)
	}
	api.call(http.MethodGet, path+"&segment=fields&page="+first.NextPage, nil, &second)
	if second.NextPage != "reporting" || second.Fields["external_tier"].Type != protocol.FieldOption || len(second.TopFields) != 1 {
		t.Fatalf("ordinary second page: %+v", second)
	}
	api.call(http.MethodGet, path+"&segment=fields&page="+second.NextPage, nil, &third)
	if third.NextPage != "" || third.Fields["reporting_project"].Type != protocol.FieldOption || len(third.TopFields) != 1 {
		t.Fatalf("ordinary third page: %+v", third)
	}

	var complete common.WorkbenchTaskDetail
	api.call(http.MethodGet, header, nil, &complete)
	want := []common.WorkbenchTaskTopField{
		{TaskTopField: protocol.TaskTopField{ID: "reporting_project", Title: "Reporting project"}, Value: protocol.Value(protocol.FieldOption, protocol.Option{ID: "reporting", Label: "Task Reporting"})},
		{TaskTopField: protocol.TaskTopField{ID: "external_tier", Title: "Tier"}, Value: protocol.Value(protocol.FieldOption, protocol.Option{ID: "tier-2", Label: "tier-2"})},
		{TaskTopField: protocol.TaskTopField{ID: "flagged", Title: "Flagged"}, Value: protocol.Value(protocol.FieldBoolean, false)},
		{TaskTopField: protocol.TaskTopField{ID: "estimate", Title: "Estimate"}, Value: protocol.Value(protocol.FieldNumber, 0)},
	}
	if !reflect.DeepEqual(complete.TopFields, want) || complete.Version != first.Version || complete.Segment != "top_fields" ||
		complete.NextPage != "" || len(complete.Fields) != 0 || len(complete.Items) != 0 || complete.Cached {
		t.Fatalf("aggregated header: %+v", complete)
	}

	modePath := filepath.Join(dir, "managed-connectors", scopeEditFixtureID, "top-fields-page-mode")
	setMode := func(mode string) {
		t.Helper()
		if err := os.WriteFile(modePath, []byte(mode), 0600); err != nil {
			t.Fatal(err)
		}
	}
	expectError := func(path string, status int, message string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, workbenchPath+path, nil)
		req.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
		response := httptest.NewRecorder()
		api.handler.ServeHTTP(response, req)
		if response.Code != status || !strings.Contains(response.Body.String(), message) || strings.Contains(response.Body.String(), `"top_fields":[`) {
			t.Fatalf("GET %s: got %d %s, want %d %q", path, response.Code, response.Body.String(), status, message)
		}
	}
	expectError(header+"&page=tier", http.StatusBadRequest, "do not accept a page cursor")
	setMode("temporary")
	var cached common.WorkbenchTaskDetail
	api.call(http.MethodGet, header, nil, &cached)
	if !cached.Cached || !reflect.DeepEqual(cached.TopFields, want) {
		t.Fatalf("transient later page must fall back to complete aggregate: %+v", cached)
	}
	setMode("mixed")
	expectError(header, http.StatusConflict, "inconsistent versions")
	setMode("cycle")
	expectError(header, http.StatusServiceUnavailable, "repeated a page cursor")
	setMode("limit")
	expectError(header, http.StatusServiceUnavailable, "exceeded the top fields page limit")
	setMode("all-first")
	var early common.WorkbenchTaskDetail
	api.call(http.MethodGet, header, nil, &early)
	if len(early.TopFields) != 5 || early.Cached || early.NextPage != "" {
		t.Fatalf("all declarations on the first page should skip the unused cursor: %+v", early)
	}
}
