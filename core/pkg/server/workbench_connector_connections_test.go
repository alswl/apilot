package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
)

func TestWorkbenchConnectorUC01HTTP(t *testing.T) {
	api, config := prepareUC01TestAPI(t)
	api.scenarios(config)
}

func prepareUC01TestAPI(t *testing.T) (uc01TestAPI, string) {
	t.Helper()
	return prepareNamedConnectorTestAPI(t, "fixture")
}

func prepareNamedConnectorTestAPI(t *testing.T, connectorID string) (uc01TestAPI, string) {
	t.Helper()
	fixtureDir := t.TempDir()
	binary := filepath.Join(fixtureDir, "apilot-fixture")
	cmd := exec.Command("go", "-C", "../../../connectors/protocol", "build", "-ldflags", "-X main.fixtureConnectorID="+connectorID, "-o", binary, "./cmd/apilot-fixture")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build protocol fixture: %v\n%s", err, out)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	manifest := protocol.Manifest{ManifestVersion: 1, ConnectorID: connectorID, ReleaseVersion: "0.1.0", ProtocolVersions: []int{1}, OS: runtime.GOOS, Arch: runtime.GOARCH,
		Entrypoint: "apilot-fixture", EntrypointSHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	manifestPath := filepath.Join(fixtureDir, "fixture.json")
	writeUC01JSON(t, manifestPath, manifest)
	t.Setenv("APILOT_DEV_CONNECTOR_MANIFEST", manifestPath)
	dir := t.TempDir()
	s, err := OpenService(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	router, _ := workbenchRouter(s)
	namespace := "development-connectors"
	if connectorID == "fixture" {
		namespace = "connectors"
	}
	path := filepath.Join(dir, namespace, connectorID, "fixture.json")
	api := uc01TestAPI{t: t, handler: router}

	return api, path
}

type uc01TestAPI struct {
	t       *testing.T
	handler http.Handler
}

func (api uc01TestAPI) call(method, path string, input, result any) {
	api.t.Helper()
	var body []byte
	if input != nil {
		var err error
		body, err = json.Marshal(input)
		if err != nil {
			api.t.Fatal(err)
		}
	}
	request := httptest.NewRequest(method, workbenchPath+path, bytes.NewReader(body))
	request.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	api.handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		api.t.Fatalf("%s %s: %d %s", method, path, response.Code, response.Body.String())
	}
	if result != nil && json.Unmarshal(response.Body.Bytes(), result) != nil {
		api.t.Fatalf("invalid response %s", response.Body.String())
	}
}

func (api uc01TestAPI) status(id string, match func(common.WorkbenchConnectorAuthorization) bool) common.WorkbenchConnectorAuthorization {
	api.t.Helper()
	var result common.WorkbenchConnectorAuthorization
	uc01Wait(api.t, func() bool {
		result = common.WorkbenchConnectorAuthorization{}
		api.call(http.MethodGet, "/connector-authorizations/"+id, nil, &result)
		return match(result)
	})
	return result
}

func (api uc01TestAPI) start(connection string) string {
	api.t.Helper()
	var auth common.WorkbenchConnectorAuthorization
	api.call(http.MethodPost, "/connector-authorizations", common.WorkbenchConnectorLoginInput{ConnectorID: "fixture", ConnectionID: connection}, &auth)
	if auth.ID == "" || auth.Status != "waiting" {
		api.t.Fatalf("unexpected authorization: %+v", auth)
	}
	return auth.ID
}

func (api uc01TestAPI) done(id string, match func(map[string]common.WorkbenchConnectorScopeOverview) bool) map[string]common.WorkbenchConnectorScopeOverview {
	api.t.Helper()
	var scopes map[string]common.WorkbenchConnectorScopeOverview
	uc01Wait(api.t, func() bool {
		var overview common.WorkbenchConnectorOverview
		api.call(http.MethodGet, "/connector-connections/"+id, nil, &overview)
		scopes = map[string]common.WorkbenchConnectorScopeOverview{}
		for _, scope := range overview.Scopes {
			if scope.LastRun == nil || scope.LastRun.Status == "running" {
				return false
			}
			scopes[scope.ScopeRef] = scope
		}
		return len(scopes) == 2 && match(scopes)
	})
	return scopes
}

func (api uc01TestAPI) scenarios(config string) {
	t := api.t
	writeUC01JSON(t, config, map[string]any{"login_delay_ms": 5000})
	id := api.start("")
	first := api.status(id, func(a common.WorkbenchConnectorAuthorization) bool { return a.VerificationURL != "" })
	if first.UserCode == "" {
		t.Fatal("browser code missing")
	}
	var cancelled common.WorkbenchConnectorAuthorization
	api.call(http.MethodDelete, "/connector-authorizations/"+id, nil, &cancelled)
	if cancelled.Status != "cancelled" || cancelled.VerificationURL != "" || cancelled.UserCode != "" {
		t.Fatalf("cancelled: %+v", cancelled)
	}
	var parents workbenchItems[common.WorkbenchConnectorOverview]
	api.call(http.MethodGet, "/connector-connections", nil, &parents)
	if len(parents.Items) != 0 {
		t.Fatal("cancelled login created a connection")
	}

	writeUC01JSON(t, config, map[string]any{"login_result": "expired"})
	expired := api.status(api.start(""), func(a common.WorkbenchConnectorAuthorization) bool { return a.Status != "waiting" })
	if expired.Status != "expired" || expired.ErrorKind != "auth_required" {
		t.Fatalf("expired: %+v", expired)
	}

	writeUC01JSON(t, config, map[string]any{})
	login := api.status(api.start(""), func(a common.WorkbenchConnectorAuthorization) bool { return a.Status != "waiting" })
	if login.Status != "authorized" {
		t.Fatalf("login: %+v", login)
	}
	var options protocol.ConfigOptions
	api.call(http.MethodGet, "/connectors/fixture/options?field=project&authorization_id="+login.ID, nil, &options)
	if len(options.Items) != 1 || options.Items[0].Value != "PAY" || options.NextPage == "" {
		t.Fatalf("options: %+v", options)
	}
	api.call(http.MethodGet, "/connectors/fixture/options?field=project&authorization_id="+login.ID+"&page="+options.NextPage, nil, &options)
	if len(options.Items) != 1 || options.Items[0].Value != "OPS" {
		t.Fatalf("options page 2: %+v", options)
	}
	input := common.WorkbenchConnectorSaveInput{AuthorizationID: login.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1}
	for _, name := range []string{"PAY", "OPS", "PAY"} {
		input.Scopes = append(input.Scopes, common.WorkbenchConnectorSelection{Config: map[string]any{"project": name}})
	}
	var healthy common.WorkbenchConnectorSaveResult
	api.call(http.MethodPut, "/connector-connections", input, &healthy)
	healthyRuns := api.done(healthy.ConnectionID, func(_ map[string]common.WorkbenchConnectorScopeOverview) bool { return true })
	for _, scope := range healthyRuns {
		run := scope.LastRun
		if run.Trigger != "initial" || run.Mode != "full" || run.Status != "success" ||
			run.Changed != 2 || scope.LastFullSuccess == nil {
			t.Fatalf("dual-scope first run: %+v", run)
		}
	}
	var connected common.WorkbenchConnectorOptions
	api.call(http.MethodGet, "/connectors/fixture/options?field=project&authorization_id="+login.ID, nil, &connected)
	if len(connected.ConnectedValues) != 1 || connected.ConnectedValues[0] != "PAY" {
		t.Fatalf("options should mark only the connected scope on this page: %+v", connected)
	}
	api.call(http.MethodDelete, "/connector-connections/"+healthy.ConnectionID, nil, nil)

	writeUC01JSON(t, config, map[string]any{"fail_second_page": "OPS"})
	var saved common.WorkbenchConnectorSaveResult
	api.call(http.MethodPut, "/connector-connections", input, &saved)
	if len(saved.Scopes) != 3 || saved.Scopes[0].Status != "queued" || saved.Scopes[1].Status != "queued" ||
		saved.Scopes[2].Status != "duplicate_selection" || saved.Scopes[2].ScopeID != saved.Scopes[0].ScopeID {
		t.Fatalf("duplicate selection: %+v", saved)
	}
	result := api.done(saved.ConnectionID, func(_ map[string]common.WorkbenchConnectorScopeOverview) bool { return true })
	if result["PAY"].LastRun.Status != "success" || result["PAY"].LastRun.Fetched != 2 || result["OPS"].LastRun.Status != "failed" ||
		result["OPS"].LastSuccess != nil || result["OPS"].LastRun.Fetched != 1 || !result["OPS"].LastRun.UsageComplete {
		t.Fatalf("first range isolation: %+v", result)
	}
	var page common.WorkbenchPage
	api.call(http.MethodGet, "/tasks", nil, &page)
	if page.Total != 2 {
		t.Fatalf("staged page became visible: %+v", page)
	}
	firstTasks := append([]common.WorkbenchTask(nil), page.Items...)
	var repeated common.WorkbenchConnectorSaveResult
	api.call(http.MethodPut, "/connector-connections", input, &repeated)
	if repeated.ConnectionID != saved.ConnectionID || repeated.Scopes[0].Status != "already_connected" ||
		repeated.Scopes[1].Status != "already_connected" || repeated.Scopes[1].ScopeID != saved.Scopes[1].ScopeID {
		t.Fatalf("repeat save: %+v", repeated)
	}

	writeUC01JSON(t, config, map[string]any{})
	api.call(http.MethodPost, "/connector-connections/"+saved.ConnectionID+"/sync", nil, nil)
	result = api.done(saved.ConnectionID, func(scopes map[string]common.WorkbenchConnectorScopeOverview) bool {
		return scopes["PAY"].LastRun.Mode == "delta" && scopes["OPS"].LastRun.Status == "success"
	})
	if result["PAY"].LastRun.Changed != 0 || result["PAY"].LastRun.Requests != 1 || result["OPS"].LastRun.Mode != "full" {
		t.Fatalf("retry and empty delta: %+v", result)
	}
	api.call(http.MethodGet, "/tasks", nil, &page)
	if page.Total != 4 {
		t.Fatalf("expected four published tasks: %+v", page)
	}

	successPAY, successOPS := result["PAY"], result["OPS"]
	writeUC01JSON(t, config, map[string]any{"resolve_temporary": "PAY", "empty_scope": "PAY", "fail_second_page": "OPS"})
	api.call(http.MethodPost, "/connector-connections/"+saved.ConnectionID+"/sync?mode=full", nil, nil)
	result = api.done(saved.ConnectionID, func(scopes map[string]common.WorkbenchConnectorScopeOverview) bool {
		return scopes["PAY"].LastRun.FailedStage == "resolve" && scopes["OPS"].LastRun.FailedStage == "read"
	})
	for _, previous := range []common.WorkbenchConnectorScopeOverview{successPAY, successOPS} {
		current := result[previous.ScopeRef]
		if current.LastSuccess == nil || !current.LastSuccess.Equal(*previous.LastSuccess) || current.SnapshotVersion != previous.SnapshotVersion {
			t.Fatalf("failed reconciliation changed the last confirmed snapshot: %+v", current)
		}
	}
	api.call(http.MethodGet, "/tasks", nil, &page)
	if page.Total != 4 {
		t.Fatalf("failed reconciliation removed tasks: %+v", page)
	}

	writeUC01JSON(t, config, map[string]any{"empty_scope": "PAY", "denied_scope": "OPS"})
	api.call(http.MethodPost, "/connector-connections/"+saved.ConnectionID+"/sync?mode=full", nil, nil)
	result = api.done(saved.ConnectionID, func(scopes map[string]common.WorkbenchConnectorScopeOverview) bool {
		return scopes["PAY"].LastRun.Mode == "full" && scopes["OPS"].LastRun.Status == "access_denied"
	})
	if result["PAY"].LastRun.Status != "success" || result["PAY"].LastRun.Changed != 2 || result["PAY"].LastRun.Requests != 2 ||
		result["OPS"].AccessState != "access_denied" {
		t.Fatalf("full reconciliation / loss: %+v", result)
	}
	api.call(http.MethodGet, "/tasks", nil, &page)
	if page.Total != 0 {
		t.Fatalf("removed or denied tasks are visible: %+v", page)
	}

	writeUC01JSON(t, config, map[string]any{"account": "wrong-account"})
	wrong := api.status(api.start(saved.ConnectionID), func(a common.WorkbenchConnectorAuthorization) bool { return a.Status != "waiting" })
	if wrong.Status != "failed" || wrong.ErrorKind != "access_denied" {
		t.Fatalf("relogin accepted a different account: %+v", wrong)
	}
	writeUC01JSON(t, config, map[string]any{})
	same := api.status(api.start(saved.ConnectionID), func(a common.WorkbenchConnectorAuthorization) bool { return a.Status != "waiting" })
	if same.Status != "authorized" {
		t.Fatalf("same account: %+v", same)
	}
	api.done(saved.ConnectionID, func(scopes map[string]common.WorkbenchConnectorScopeOverview) bool {
		return scopes["PAY"].LastRun.Trigger == "relogin" && scopes["OPS"].LastRun.Status == "success"
	})
	api.call(http.MethodGet, "/tasks", nil, &page)
	if page.Total != 4 || page.Items[2].ID != firstTasks[0].ID || page.Items[3].ID != firstTasks[1].ID {
		t.Fatalf("task IDs changed after return to scope: %+v", page)
	}
}

func uc01Wait(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("timed out waiting for a Connector result")
}

func writeUC01JSON(t *testing.T, path string, input any) {
	t.Helper()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".next", data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".next", path); err != nil {
		t.Fatal(err)
	}
}

func TestThirdPartyReadOnlyFullSync(t *testing.T) {
	api, config := prepareNamedConnectorTestAPI(t, "external-sample")
	var catalog workbenchItems[services.WorkbenchConnector]
	api.call(http.MethodGet, "/connectors", nil, &catalog)
	found := false
	for _, item := range catalog.Items {
		if item.Kind == "external-sample" {
			found = true
		}
	}
	if !found {
		t.Fatal("third-party connector missing from catalog")
	}
	var auth common.WorkbenchConnectorAuthorization
	api.call(http.MethodPost, "/connector-authorizations", common.WorkbenchConnectorLoginInput{ConnectorID: "external-sample"}, &auth)
	auth = api.status(auth.ID, func(a common.WorkbenchConnectorAuthorization) bool { return a.Status != "waiting" })
	if auth.Status != "authorized" {
		t.Fatalf("authorization: %+v", auth)
	}
	var invalid common.WorkbenchConnectorSaveResult
	api.call(http.MethodPut, "/connector-connections", common.WorkbenchConnectorSaveInput{AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1, Scopes: []common.WorkbenchConnectorSelection{{Config: map[string]any{"project": "INVALID"}}}}, &invalid)
	if invalid.ConnectionID != "" || len(invalid.Scopes) != 1 || invalid.Scopes[0].Status != "rejected" {
		t.Fatalf("invalid config: %+v", invalid)
	}
	var saved common.WorkbenchConnectorSaveResult
	api.call(http.MethodPut, "/connector-connections", common.WorkbenchConnectorSaveInput{AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1, Scopes: []common.WorkbenchConnectorSelection{{Config: map[string]any{"project": "PAY"}, WriteEnabled: true}}}, &saved)
	if saved.ConnectionID == "" || len(saved.Scopes) != 1 {
		t.Fatalf("save: %+v", saved)
	}
	var overview common.WorkbenchConnectorOverview
	uc01Wait(t, func() bool {
		api.call(http.MethodGet, "/connector-connections/"+saved.ConnectionID, nil, &overview)
		return len(overview.Scopes) == 1 && overview.Scopes[0].LastRun != nil && overview.Scopes[0].LastRun.Status == "success"
	})
	var snapshot common.WorkbenchSnapshot
	api.call(http.MethodGet, "/connections/"+overview.Scopes[0].ScopeID, nil, &snapshot)
	if snapshot.WriteEnabled {
		t.Fatal("third-party connection became writable")
	}

	request := httptest.NewRequest(http.MethodPut, workbenchPath+"/connections", bytes.NewBufferString(fmt.Sprintf(`{"id":%q,"kind":"external-sample","name":"External","version":%d,"write_enabled":true}`, snapshot.ID, snapshot.Version)))
	request.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	api.handler.ServeHTTP(response, request)
	if response.Code == http.StatusOK {
		t.Fatalf("write permission accepted: %s", response.Body.String())
	}
	runID := overview.Scopes[0].LastRun.ID
	api.call(http.MethodPost, "/connector-connections/"+saved.ConnectionID+"/sync", nil, nil)
	uc01Wait(t, func() bool {
		api.call(http.MethodGet, "/connector-connections/"+saved.ConnectionID, nil, &overview)
		return overview.Scopes[0].LastRun != nil && overview.Scopes[0].LastRun.ID != runID && overview.Scopes[0].LastRun.Status == "success"
	})
	if overview.Scopes[0].LastRun.Mode != "full" {
		t.Fatalf("sync mode: %+v", overview.Scopes[0].LastRun)
	}
	var page common.WorkbenchPage
	api.call(http.MethodGet, "/tasks?scope_id="+overview.Scopes[0].ScopeID, nil, &page)
	if page.Total != 2 {
		t.Fatalf("tasks: %+v", page)
	}
	var detail common.WorkbenchTaskDetail
	api.call(http.MethodGet, "/tasks/"+page.Items[0].ID+"/detail?segment=description", nil, &detail)
	if len(detail.Items) == 0 {
		t.Fatal("description missing")
	}

	writeInput, err := json.Marshal(common.WorkbenchTaskWrite{RequestID: "external-write", ConnectionID: snapshot.ID, ConnectionVersion: snapshot.Version, SourceObjectID: page.Items[0].ID, TargetVersion: page.Items[0].TargetVersion, Title: "Changed"})
	if err != nil {
		t.Fatal(err)
	}
	writeRequest := httptest.NewRequest(http.MethodPost, workbenchPath+"/task-operations", bytes.NewReader(writeInput))
	writeRequest.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
	writeRequest.Header.Set("Content-Type", "application/json")
	writeResponse := httptest.NewRecorder()
	api.handler.ServeHTTP(writeResponse, writeRequest)
	if writeResponse.Code == http.StatusOK {
		t.Fatalf("write accepted: %s", writeResponse.Body.String())
	}
	logData, err := os.ReadFile(filepath.Join(filepath.Dir(config), "requests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(logData, []byte(`"method":"tasks.mutate"`)) {
		t.Fatal("mutation reached source")
	}
	taskID := page.Items[0].ID
	api.call(http.MethodPut, "/tasks/"+taskID+"/annotations/note", map[string]string{"body": "Local note"}, nil)
	lastSuccess := *overview.Scopes[0].LastSuccess
	for _, failure := range []map[string]any{{"fail_second_page": "PAY"}} {
		writeUC01JSON(t, config, failure)
		runID = overview.Scopes[0].LastRun.ID
		api.call(http.MethodPost, "/connector-connections/"+saved.ConnectionID+"/sync", nil, nil)
		uc01Wait(t, func() bool {
			api.call(http.MethodGet, "/connector-connections/"+saved.ConnectionID, nil, &overview)
			return overview.Scopes[0].LastRun != nil && overview.Scopes[0].LastRun.ID != runID && overview.Scopes[0].LastRun.Status == "failed"
		})
		api.call(http.MethodGet, "/tasks?scope_id="+overview.Scopes[0].ScopeID, nil, &page)
		var annotations workbenchItems[common.WorkbenchAnnotation]
		api.call(http.MethodGet, "/tasks/"+taskID+"/annotations", nil, &annotations)
		if len(annotations.Items) != 1 || annotations.Items[0].Body != "Local note" {
			t.Fatalf("annotation lost: %+v", annotations)
		}
		if page.Total != 2 || !overview.Scopes[0].LastSuccess.Equal(lastSuccess) {
			t.Fatalf("failed sync changed snapshot: %+v %+v", page, overview.Scopes[0])
		}
	}

	writeUC01JSON(t, config, map[string]any{"empty_scope": "PAY", "unverified_scope": "PAY"})
	runID = overview.Scopes[0].LastRun.ID
	api.call(http.MethodPost, "/connector-connections/"+saved.ConnectionID+"/sync", nil, nil)
	uc01Wait(t, func() bool {
		api.call(http.MethodGet, "/connector-connections/"+saved.ConnectionID, nil, &overview)
		run := overview.Scopes[0].LastRun
		return run != nil && run.ID != runID && (run.Status == "success" || run.Status == "failed")
	})
	if run := overview.Scopes[0].LastRun; run.Status != "success" || run.Changed != 0 {
		t.Fatalf("complete scan with pending members: %+v", run)
	}

	writeUC01JSON(t, config, map[string]any{})
	runID = overview.Scopes[0].LastRun.ID
	api.call(http.MethodPost, "/connector-connections/"+saved.ConnectionID+"/sync", nil, nil)
	uc01Wait(t, func() bool {
		api.call(http.MethodGet, "/connector-connections/"+saved.ConnectionID, nil, &overview)
		return overview.Scopes[0].LastRun != nil && overview.Scopes[0].LastRun.ID != runID && overview.Scopes[0].LastRun.Status == "success"
	})
}

func TestThirdPartyRejectsInvalidPackage(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*protocol.Manifest)
	}{
		{"digest", func(m *protocol.Manifest) { m.EntrypointSHA256 = fmt.Sprintf("%064d", 0) }},
		{"architecture", func(m *protocol.Manifest) { m.Arch = "other" }},
		{"protocol", func(m *protocol.Manifest) { m.ProtocolVersions = []int{999} }},
		{"reserved", func(m *protocol.Manifest) { m.ConnectorID = "local" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			binary := filepath.Join(dir, "connector")
			data := []byte("not a connector")
			if err := os.WriteFile(binary, data, 0700); err != nil {
				t.Fatal(err)
			}
			manifest := protocol.Manifest{ManifestVersion: 1, ConnectorID: "external-sample", ReleaseVersion: "0.1.0", ProtocolVersions: []int{1}, OS: runtime.GOOS, Arch: runtime.GOARCH, Entrypoint: "connector", EntrypointSHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
			tc.change(&manifest)
			path := filepath.Join(dir, "manifest.json")
			writeUC01JSON(t, path, manifest)
			t.Setenv("APILOT_DEV_CONNECTOR_MANIFEST", path)
			s, err := OpenService(t.TempDir())
			if err == nil {
				s.Close()
				t.Fatalf("invalid %s accepted", tc.name)
			}
		})
	}
}

func (api uc01TestAPI) verificationRun(parent string, scope common.WorkbenchConnectorScopeOverview) common.WorkbenchSyncRun {
	api.t.Helper()
	api.call(http.MethodPost, "/connector-connections/"+parent+"/sync?mode=full", nil, nil)
	scopes := api.done(parent, func(items map[string]common.WorkbenchConnectorScopeOverview) bool {
		return items[scope.ScopeRef].LastRun.ID != scope.LastRun.ID
	})
	var run common.WorkbenchSyncRun
	api.call(http.MethodGet, "/sync-runs/"+scopes[scope.ScopeRef].LastRun.ID, nil, &run)
	return run
}

func requireVerificationRun(t *testing.T, run common.WorkbenchSyncRun, changed, count int) {
	t.Helper()
	if run.Status != "success" || run.Changed != changed || run.PendingVerificationCount == nil || *run.PendingVerificationCount != count {
		t.Fatalf("wanted changed=%d pending=%d, got %+v", changed, count, run)
	}
}

func (api uc01TestAPI) verificationError(method, path string, input any, code int) {
	api.t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		api.t.Fatal(err)
	}
	req := httptest.NewRequest(method, workbenchPath+path, bytes.NewReader(raw))
	req.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	api.handler.ServeHTTP(out, req)
	if out.Code != code {
		api.t.Fatalf("%s %s: want %d, got %d %s", method, path, code, out.Code, out.Body.String())
	}
}

func TestConnectorVerificationSelectivePublication(t *testing.T) {
	api, config, parent, scopes := prepareRemainingMVP(t)
	scope := scopes["PAY"]
	b := api.scopeTasks(scope.ScopeID).Items[1]
	api.call(http.MethodPut, "/tasks/"+b.ID+"/annotations/note", map[string]string{"body": "Keep B"}, nil)
	writeUC01JSON(t, config, map[string]any{"verification_case": "selective"})
	run := api.verificationRun(parent, scope)
	requireVerificationRun(t, run, 2, 1)
	page := api.scopeTasks(scope.ScopeID)
	if page.Total != 3 {
		t.Fatalf("selective publication: %+v", page)
	}
	titles := map[string]bool{}
	for _, item := range page.Items {
		titles[item.Title] = true
	}
	if !titles["A updated"] || !titles["PAY task 3"] || !titles["PAY task 2"] {
		t.Fatalf("published titles: %v", titles)
	}
	assertPending := func() {
		t.Helper()
		task := api.task(b.ID)
		if !task.SourceVerificationPending || task.NativeID != "" || task.Locator != "" || task.TargetVersion != "" || task.Title != b.Title {
			t.Fatalf("pending projection: %+v", task)
		}
		var notes workbenchItems[common.WorkbenchAnnotation]
		api.call(http.MethodGet, "/tasks/"+b.ID+"/annotations", nil, &notes)
		if len(notes.Items) != 1 || notes.Items[0].ID != "note" || notes.Items[0].Body != "Keep B" {
			t.Fatalf("annotation: %+v", notes)
		}
	}
	assertPending()
	api.verificationError(http.MethodGet, "/tasks/"+b.ID+"/detail?segment=description", nil, http.StatusForbidden)
	api.verificationError(http.MethodGet, "/tasks/"+b.ID+"/edit-metadata", nil, http.StatusForbidden)
	api.verificationError(http.MethodPost, "/task-operations", common.WorkbenchTaskWrite{
		RequestID: "blocked", ConnectionID: scope.ScopeID, ConnectionVersion: b.ConnectionVersion, SourceObjectID: b.ID, TargetVersion: b.TargetVersion,
		Fields: map[string]protocol.FieldValue{"title": protocol.Value(protocol.FieldText, "Blocked")},
	}, http.StatusForbidden)
	var filtered common.WorkbenchPage
	api.call(http.MethodGet, "/tasks?scope_id="+scope.ScopeID+"&priority=2", nil, &filtered)
	for _, item := range filtered.Items {
		if item.ID == b.ID {
			t.Fatal("pending source priority selected B")
		}
	}
	for _, failure := range []struct {
		config              map[string]any
		stage, kind, status string
	}{
		{map[string]any{"fail_second_page": "PAY"}, "read", "temporary", "failed"},
		{map[string]any{"verification_case": "invalid"}, "resolve", "protocol_failure", "failed"},
		{map[string]any{"account": "expired"}, "read", "auth_required", "auth_required"},
	} {
		scope.LastRun = &run
		writeUC01JSON(t, config, failure.config)
		run = api.verificationRun(parent, scope)
		if run.Status != failure.status || run.FailedStage != failure.stage || run.ErrorKind != failure.kind || run.PendingVerificationCount != nil {
			t.Fatalf("failure boundary: %+v", run)
		}
		if run.Status != "auth_required" {
			assertPending()
			after := api.scopeTasks(scope.ScopeID)
			if after.Revision != page.Revision || after.Total != page.Total {
				t.Fatalf("failure changed task snapshot: %+v", after)
			}
		}
	}
}

func TestConnectorVerificationOnlyPagination(t *testing.T) {
	api, config, parent, scopes := prepareRemainingMVP(t)
	scope := scopes["PAY"]
	b := api.scopeTasks(scope.ScopeID).Items[1]
	api.call(http.MethodPut, "/tasks/"+b.ID+"/annotations/note", map[string]string{"body": "Identical B"}, nil)
	var first common.WorkbenchSyncRun
	api.call(http.MethodGet, "/sync-runs/"+scope.LastRun.ID, nil, &first)
	requireVerificationRun(t, first, 2, 0)
	query := common.WorkbenchTaskQuery{Timezone: "UTC", SourceIDs: []string{scope.ScopeID}, Limit: 1}
	for _, transition := range []struct {
		fixture string
		count   int
	}{{"pending", 1}, {"present", 0}} {
		var before, after common.WorkbenchTaskQueryResult
		api.call(http.MethodPost, "/task-query", query, &before)
		writeUC01JSON(t, config, map[string]any{"verification_case": transition.fixture})
		run := api.verificationRun(parent, scope)
		requireVerificationRun(t, run, 0, transition.count)
		scope.LastRun = &run
		old := query
		old.Offset, old.PageToken, old.RequiredRevision, old.AsOfDate = 1, before.PageToken, before.Revision, before.AsOfDate
		api.verificationError(http.MethodPost, "/task-query", old, http.StatusConflict)
		api.call(http.MethodPost, "/task-query", query, &after)
		task := api.task(b.ID)
		var notes workbenchItems[common.WorkbenchAnnotation]
		api.call(http.MethodGet, "/tasks/"+b.ID+"/annotations", nil, &notes)
		if after.Revision <= before.Revision || task.SourceVerificationPending != (transition.count == 1) ||
			task.Title != b.Title || len(notes.Items) != 1 || notes.Items[0].ID != "note" || notes.Items[0].Body != "Identical B" {
			t.Fatalf("verification-only transition: task=%+v notes=%+v revisions=%d,%d", task, notes, before.Revision, after.Revision)
		}
	}
	var metadata protocol.EditMetadataResult
	api.call(http.MethodGet, "/tasks/"+b.ID+"/edit-metadata", nil, &metadata)
	if len(metadata.Fields) == 0 {
		t.Fatal("eligible source operations did not recover")
	}
}

func TestConnectorVerificationReceiptBoundary(t *testing.T) {
	api, config, parent, scopes := prepareRemainingMVP(t)
	scope := scopes["PAY"]
	b := api.scopeTasks(scope.ScopeID).Items[1]
	input := func(id string) common.WorkbenchTaskWrite {
		return common.WorkbenchTaskWrite{RequestID: id, ConnectionID: scope.ScopeID, ConnectionVersion: b.ConnectionVersion,
			SourceObjectID: b.ID, TargetVersion: b.TargetVersion,
			Fields: map[string]protocol.FieldValue{"title": protocol.Value(protocol.FieldText, "Proposed B")}}
	}
	setup := func(result string) {
		writeUC01JSON(t, config, map[string]any{"verification_case": "baseline", "write_result": result})
	}
	setup("conflict")
	history := api.submit(input("verification-history"), "conflict")
	if history.Conflict == nil || history.Reason == "" {
		t.Fatalf("historical control missing guarded fields: %+v", history)
	}
	setup("unconfirmed")
	api.submit(input("verification-uncertain"), "needs_review")
	setup("late_conflict")
	const late, queued = "verification-late", "verification-queued"
	trace := filepath.Join(filepath.Dir(config), "requests.jsonl")
	rpc := func() []byte {
		t.Helper()
		data, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	api.call(http.MethodPost, "/task-operations", input(late), nil)
	uc01Wait(t, func() bool {
		for _, line := range bytes.Split(rpc(), []byte("\n")) {
			if bytes.Contains(line, []byte(`"method":"tasks.mutate"`)) && bytes.Contains(line, []byte(late)) {
				return true
			}
		}
		return false
	})
	api.call(http.MethodPost, "/task-operations", input(queued), nil)
	writeUC01JSON(t, config, map[string]any{"verification_case": "pending"})
	pendingRun := api.verificationRun(parent, scope)
	requireVerificationRun(t, pendingRun, 0, 1)
	var aggregate struct {
		PendingWrites []map[string]any `json:"pending_writes"`
	}
	api.call(http.MethodGet, "/connections/"+scope.ScopeID+"/sync", nil, &aggregate)
	foundHistory := false
	for _, item := range aggregate.PendingWrites {
		if item["request_id"] == history.RequestID {
			foundHistory = true
			if len(item) != 4 || item["source_object_id"] != b.ID || item["sync_state"] != "conflict" {
				t.Errorf("sync aggregate returned a non-minimal historical receipt: %+v", item)
			}
		}
	}
	if !foundHistory {
		t.Error("sync aggregate omitted visible B's historical operation")
	}
	before := rpc()
	check := func(method, suffix, id, state string, body any) bool {
		t.Helper()
		var view map[string]any
		api.call(method, "/task-operations"+suffix, body, &view)
		delete(view, "$schema")
		if len(view) != 4 || view["request_id"] != id || view["connection_id"] != scope.ScopeID || view["source_object_id"] != b.ID || view["sync_state"] == nil {
			t.Fatalf("receipt disclosed fields or lost identity: %+v", view)
		}
		return view["sync_state"] == state
	}
	if !check(http.MethodGet, "/"+history.RequestID, history.RequestID, "conflict", nil) ||
		!check(http.MethodPost, "", history.RequestID, "conflict", input(history.RequestID)) ||
		!check(http.MethodPost, "/verification-uncertain/reconcile", "verification-uncertain", "needs_review", nil) {
		t.Fatal("pending history, replay or reconcile changed the stored state")
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(config), "verification-release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	uc01Wait(t, func() bool { return check(http.MethodGet, "/"+late, late, "conflict", nil) })
	uc01Wait(t, func() bool { return check(http.MethodGet, "/"+queued, queued, "not_executed", nil) })
	if after := rpc(); !bytes.Equal(before, after) {
		t.Fatalf("unexpected Connector calls after pending publication: %s", after[len(before):])
	}
	if task := api.task(b.ID); !task.SourceVerificationPending || task.Title != b.Title {
		t.Fatalf("late response changed B: %+v", task)
	}
	var connection common.WorkbenchSnapshot
	api.call(http.MethodGet, "/connections/"+scope.ScopeID, nil, &connection)
	if len(connection.PendingWrites) != 0 {
		t.Fatalf("connection view disclosed receipts: %+v", connection.PendingWrites)
	}
	var connections workbenchItems[common.WorkbenchSnapshot]
	api.call(http.MethodGet, "/connections", nil, &connections)
	for _, item := range connections.Items {
		if len(item.PendingWrites) != 0 {
			t.Fatalf("connection list disclosed receipts: %+v", item.PendingWrites)
		}
	}
	scope.LastRun = &pendingRun
	writeUC01JSON(t, config, map[string]any{"verification_case": "access_denied"})
	requireVerificationRun(t, api.verificationRun(parent, scope), 1, 0)
	aggregate.PendingWrites = nil
	api.call(http.MethodGet, "/connections/"+scope.ScopeID+"/sync", nil, &aggregate)
	for _, item := range aggregate.PendingWrites {
		if item["source_object_id"] == b.ID {
			t.Fatalf("sync aggregate disclosed a hidden member receipt: %+v", item)
		}
	}
}

func TestConnectorVerificationDefinitiveOutcomes(t *testing.T) {
	for _, outcome := range []string{"deleted", "out_of_scope", "access_denied", "auth_resolve"} {
		t.Run(outcome, func(t *testing.T) {
			api, config, parent, scopes := prepareRemainingMVP(t)
			scope := scopes["PAY"]
			b := api.scopeTasks(scope.ScopeID).Items[1]
			api.call(http.MethodPut, "/tasks/"+b.ID+"/annotations/note", map[string]string{"body": "Keep locally"}, nil)
			writeUC01JSON(t, config, map[string]any{"verification_case": "pending"})
			pending := api.verificationRun(parent, scope)
			requireVerificationRun(t, pending, 0, 1)
			scope.LastRun = &pending
			writeUC01JSON(t, config, map[string]any{"verification_case": outcome})
			run := api.verificationRun(parent, scope)
			if outcome == "auth_resolve" {
				if run.Status != "auth_required" || run.FailedStage != "resolve" || run.PendingVerificationCount != nil {
					t.Fatalf("authorization failure became publishable: %+v", run)
				}
			} else {
				requireVerificationRun(t, run, 1, 0)
			}
			api.verificationError(http.MethodGet, "/tasks/"+b.ID+"/detail?segment=description", nil, http.StatusNotFound)
			api.verificationError(http.MethodGet, "/tasks/"+b.ID+"/edit-metadata", nil, http.StatusNotFound)

			writeUC01JSON(t, config, map[string]any{})
			if outcome == "auth_resolve" {
				relogin := api.status(api.start(parent), func(a common.WorkbenchConnectorAuthorization) bool { return a.Status != "waiting" })
				if relogin.Status != "authorized" {
					t.Fatalf("relogin: %+v", relogin)
				}
				api.done(parent, func(items map[string]common.WorkbenchConnectorScopeOverview) bool {
					return items["PAY"].LastRun.Trigger == "relogin" && items["PAY"].LastRun.Status == "success"
				})
			} else {
				scope.LastRun = &run
				requireVerificationRun(t, api.verificationRun(parent, scope), 1, 0)
			}
			var notes workbenchItems[common.WorkbenchAnnotation]
			api.call(http.MethodGet, "/tasks/"+b.ID+"/annotations", nil, &notes)
			if len(notes.Items) != 1 || notes.Items[0].Body != "Keep locally" || api.task(b.ID).SourceVerificationPending {
				t.Fatalf("recovery lost local record: %+v", notes)
			}
		})
	}
}

func TestConnectorVerificationInFlightDetail(t *testing.T) {
	api, config, parent, scopes := prepareRemainingMVP(t)
	scope := scopes["PAY"]
	b := api.scopeTasks(scope.ScopeID).Items[1]
	writeUC01JSON(t, config, map[string]any{"inventory_barrier": true})
	req := httptest.NewRequest(http.MethodGet, workbenchPath+"/tasks/"+b.ID+"/detail?segment=fields", nil)
	req.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
	out := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		api.handler.ServeHTTP(out, req)
	}()
	dir := filepath.Dir(config)
	release := filepath.Join(dir, "inventory-release")
	t.Cleanup(func() {
		_ = os.WriteFile(release, nil, 0600)
		<-done
	})
	uc01Wait(t, func() bool {
		_, err := os.Stat(filepath.Join(dir, "inventory-entered"))
		return err == nil
	})
	writeUC01JSON(t, config, map[string]any{"verification_case": "pending"})
	requireVerificationRun(t, api.verificationRun(parent, scope), 0, 1)
	if err := os.WriteFile(release, nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("old detail request did not return")
	}
	if out.Code != http.StatusForbidden || bytes.Contains(out.Body.Bytes(), []byte("Fixture task")) {
		t.Fatalf("previously issued detail returned protected content: %d %s", out.Code, out.Body.Bytes())
	}
}
