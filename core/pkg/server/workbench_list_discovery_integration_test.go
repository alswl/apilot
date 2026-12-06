//go:build darwin || linux

package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/dal"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/danielgtaylor/huma/v2"
)

func TestWorkbenchListDiscoveryHTTPAndCLI(t *testing.T) {
	dir := t.TempDir()
	runtime, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	remote := services.NewRemote(config.SocketPath(dir))
	_, err = remote.Call("workbench.task.import", common.WorkbenchImport{Tasks: []common.WorkbenchImportTask{
		{Key: "alpha", Title: "Alpha rollout", State: "open"},
		{Key: "beta", Title: "Beta rollout", State: "open"},
		{Key: "closed", Title: "Closed rollout", State: "done"},
	}})
	if err != nil {
		t.Fatal(err)
	}

	dialer := &net.Dialer{}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "unix", config.HTTPSocketPath(dir))
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	cli := os.Getenv("APILOT_QUERY_FIXTURE_CLI")
	if cli == "" {
		t.Log("APILOT_QUERY_FIXTURE_CLI is unset; exercising raw HTTP only")
	}
	request := func(input common.WorkbenchTaskQuery, httpStatus, cliStatus int, response any) {
		t.Helper()
		payload, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://apilot/v1/workbench/task-query", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if err := json.NewDecoder(res.Body).Decode(response); err != nil || res.StatusCode != httpStatus {
			t.Fatalf("HTTP %d, want %d: %+v (%v)", res.StatusCode, httpStatus, response, err)
		}
		if cli == "" {
			return
		}
		actual, status := runQueryFixtureCLI(t, cli, dir, input)
		if status != cliStatus {
			t.Fatalf("CLI exited %d, want %d: %+v", status, cliStatus, actual)
		}
		switch want := response.(type) {
		case *common.WorkbenchTaskQueryResult:
			var got common.WorkbenchTaskQueryResult
			if err := json.Unmarshal(actual.Data, &got); err != nil || got.QueryTotal != want.QueryTotal ||
				got.SortOverride != want.SortOverride || got.PageToken != want.PageToken || !slices.Equal(listDiscoveryHTTPIDs(got), listDiscoveryHTTPIDs(*want)) {
				t.Fatalf("CLI result differs from HTTP: %s (%v)", actual.Data, err)
			}
		case *huma.ErrorModel:
			if actual.Error == nil || actual.Error.Message != want.Detail {
				t.Fatalf("CLI error differs from HTTP: %+v / %+v", actual.Error, want)
			}
			for _, detail := range want.Errors {
				if detail.Location == "code" && actual.Error.Code != detail.Message ||
					(detail.Location == "line" || detail.Location == "column") && actual.Error.Details[detail.Location] != detail.Value {
					t.Fatalf("CLI detail differs from HTTP: %+v / %+v", actual.Error, detail)
				}
			}
		}
	}

	input := common.WorkbenchTaskQuery{Timezone: "UTC", Limit: 1, ListQuery: `rollout status:Open OR Closed rollout`,
		States: []string{"open"}, Display: common.WorkbenchQueryDisplay{SortBy: "task.title"}}
	var first, second common.WorkbenchTaskQueryResult
	request(input, http.StatusOK, 0, &first)
	input.Offset, input.RequiredRevision, input.AsOfDate, input.PageToken = 1, first.Revision, first.AsOfDate, first.PageToken
	request(input, http.StatusOK, 0, &second)
	if first.QueryTotal != 2 || second.QueryTotal != 2 || len(first.Items) != 1 || len(second.Items) != 1 ||
		first.Items[0].Task.Title != "Alpha rollout" || second.Items[0].Task.Title != "Beta rollout" || first.Items[0].Task.ID == second.Items[0].Task.ID {
		t.Fatalf("unexpected pages: %+v / %+v", first, second)
	}
	input.ListQuery = `rollout status:Open sort:updated-desc`
	var stale huma.ErrorModel
	request(input, http.StatusConflict, 5, &stale)
	if !slices.ContainsFunc(stale.Errors, func(detail *huma.ErrorDetail) bool {
		return detail.Location == "code" && detail.Message == "STALE_REVISION"
	}) {
		t.Fatalf("unexpected continuation error: %+v", stale.Errors)
	}
	input.Offset, input.RequiredRevision, input.AsOfDate, input.PageToken = 0, 0, "", ""
	var renewed common.WorkbenchTaskQueryResult
	request(input, http.StatusOK, 0, &renewed)
	ids := []string{first.Items[0].Task.ID, second.Items[0].Task.ID}
	slices.Sort(ids)
	if renewed.QueryTotal != 2 || renewed.SortOverride != "updated-desc" || !slices.Equal(listDiscoveryHTTPIDs(renewed), ids[:1]) {
		t.Fatalf("unexpected renewed page: %+v", renewed)
	}
	input.ListQuery = "rollout\n(status:Open"
	var problem huma.ErrorModel
	request(input, http.StatusBadRequest, 2, &problem)
	positions := map[string]any{}
	for _, detail := range problem.Errors {
		positions[detail.Location] = detail.Value
	}
	if positions["line"] != float64(2) || positions["column"] != float64(13) {
		t.Fatalf("unexpected position: %+v", problem.Errors)
	}
}

func listDiscoveryHTTPIDs(result common.WorkbenchTaskQueryResult) []string {
	ids := make([]string, 0, len(result.Items))
	for _, item := range result.Items {
		ids = append(ids, item.Task.ID)
	}
	return ids
}

type listDiscoverySeedRow struct {
	Title, Kind, State, Repository, Number, Assignee string
	Updated                                          string   `json:"source_updated"`
	SourceLabels                                     []string `json:"source_labels"`
	WorkspaceLabels                                  []string `json:"workspace_labels"`
}

type listDiscoveryIdentity struct {
	TaskID       string `json:"task_id"`
	ConnectionID string `json:"connection_id"`
}

type listDiscoveryTransport func(*http.Request) (*http.Response, error)

func (f listDiscoveryTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestGenerateWorkbenchListDiscoveryFixture(t *testing.T) {
	root := os.Getenv("APILOT212_FIXTURE_OUTPUT")
	if root == "" {
		t.Skip("set APILOT212_FIXTURE_OUTPUT to generate a stopped fixture")
	}
	seedPath, cli := os.Getenv("APILOT212_FIXTURE_SEED"), os.Getenv("APILOT_QUERY_FIXTURE_CLI")
	for _, path := range []string{root, seedPath, cli} {
		if !filepath.IsAbs(path) {
			t.Fatal("fixture output, input and CLI must be absolute paths")
		}
	}
	t.Setenv("APILOT_DEV_CONNECTOR_MANIFEST", "")
	seedBytes := listDiscoveryRead(t, seedPath)
	var seed map[string]listDiscoverySeedRow
	if err := json.Unmarshal(seedBytes, &seed); err != nil {
		t.Fatal(err)
	}
	roles := []string{"a", "b", "workspace", "closed", "local"}
	if len(seed) != len(roles) {
		t.Fatalf("expected five roles, got %d", len(seed))
	}
	for _, role := range roles {
		if seed[role].Title == "" {
			t.Fatalf("missing seed role %s", role)
		}
	}
	synced := syncListDiscoverySeed(t, seed, roles)
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(root, "data")
	if err := os.Mkdir(dataDir, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dataDir, "apilot.db")
	writeListDiscoverySnapshot(t, dbPath, seed, roles, synced)
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(dbPath + suffix); !os.IsNotExist(err) {
			t.Fatalf("unexpected SQLite sidecar %s: %v", suffix, err)
		}
	}
	database := listDiscoveryRead(t, dbPath)
	sha := sha256.Sum256(database)
	clone := t.TempDir()
	if err := os.WriteFile(filepath.Join(clone, "apilot.db"), database, 0600); err != nil {
		t.Fatal(err)
	}
	ids := verifyListDiscoveryFixtureCLI(t, cli, clone, seed, roles, synced, root)
	if sha256.Sum256(listDiscoveryRead(t, dbPath)) != sha {
		t.Fatal("CLI readback changed the stopped fixture")
	}
	listDiscoveryWriteJSON(t, filepath.Join(root, "observed.json"), struct {
		DatabaseSHA string                           `json:"database_sha256"`
		Tasks       map[string]listDiscoveryIdentity `json:"tasks"`
	}{fmt.Sprintf("%x", sha), ids})
	t.Logf("seed sha256=%x, database sha256=%x, fixture=%s", sha256.Sum256(seedBytes), sha, root)
}

func syncListDiscoverySeed(t *testing.T, seed map[string]listDiscoverySeedRow, roles []string) map[string]common.WorkbenchTask {
	t.Helper()
	const token = "apilot212-in-memory-fixture-token"
	repos := map[string]int{"fixture/a": 21201, "fixture/b": 21202}
	responses := map[string]any{"/user": map[string]any{"id": 21200, "login": "qa212-fixture"}}
	issues := map[string][]map[string]any{}
	for i, role := range roles {
		row := seed[role]
		if role == "local" {
			continue
		}
		number, err := strconv.Atoi(row.Number)
		if err != nil || repos[row.Repository] == 0 {
			t.Fatalf("invalid seed row %s: %+v", role, row)
		}
		issue := map[string]any{"id": 21210 + i, "number": number, "title": row.Title, "state": row.State,
			"updated_at": row.Updated, "html_url": "https://github.com/" + row.Repository + "/issues/" + row.Number}
		if row.State == "done" {
			issue["state"], issue["state_reason"] = "closed", "completed"
		}
		labels := make([]map[string]string, 0, len(row.SourceLabels))
		for _, label := range row.SourceLabels {
			labels = append(labels, map[string]string{"name": label})
		}
		issue["labels"] = labels
		if row.Assignee != "" {
			issue["assignees"] = []map[string]any{{"id": 21200, "login": row.Assignee}}
		}
		issues[row.Repository] = append(issues[row.Repository], issue)
	}
	for name, id := range repos {
		responses["/repos/"+name] = map[string]any{"id": id, "full_name": name, "has_issues": true}
		responses["/repos/"+name+"/issues"] = issues[name]
	}
	github := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, ok := responses[r.URL.Path]
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+token || !ok {
			t.Errorf("unexpected mock GitHub request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			t.Error(err)
		}
	}))
	defer github.Close()
	service := openListDiscoveryFixtureService(t, t.TempDir(), services.WorkbenchGitHubDependencies{
		Credentials: &apiGitHubCredentials{}, APIURL: github.URL, Transport: listDiscoveryTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Scheme+"://"+req.URL.Host != github.URL {
				t.Errorf("request outside the local GitHub fixture: %s", req.URL.Host)
				return nil, fmt.Errorf("fixture transport refused external host")
			}
			return github.Client().Transport.RoundTrip(req)
		}),
	})
	defer service.Close()
	for _, repo := range []string{"fixture/a", "fixture/b"} {
		_, err := service.ConfigureWorkbenchGitHub(common.WorkbenchConnection{Kind: common.WorkbenchGitHubRepository, Name: repo, Repository: repo}, token, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	local := seed["local"]
	_, err := service.ImportWorkbench(common.WorkbenchImport{Tasks: []common.WorkbenchImportTask{{Key: "local-212", Title: local.Title, State: local.State}}})
	if err != nil {
		t.Fatal(err)
	}
	var result common.WorkbenchTaskQueryResult
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		result, err = service.QueryWorkbenchTasks(t.Context(), common.WorkbenchTaskQuery{Timezone: "UTC"})
		if err == nil && result.QueryTotal == len(roles) {
			break
		}
		if err != nil && common.ProtocolError(err).Code != "STALE_REVISION" {
			t.Fatal(err)
		}
	}
	if err != nil || len(result.Items) != len(roles) {
		t.Fatalf("incomplete local ingestion: %d (%v)", len(result.Items), err)
	}
	byTitle := make(map[string]common.WorkbenchTask, len(roles))
	for _, item := range result.Items {
		byTitle[item.Task.Title] = item.Task
	}
	for _, role := range roles {
		row := seed[role]
		task := byTitle[row.Title]
		if task.ID == "" || task.State != row.State {
			t.Fatalf("bad ingested task for %s: %+v", role, task)
		}
		if role != "local" && (task.Kind != common.WorkbenchGitHubRepository || task.NativeFields["repository"] != row.Repository || task.NativeID != row.Number) {
			t.Fatalf("bad GitHub ingestion for %s: %+v", role, task)
		}
	}
	return byTitle
}

func openListDiscoveryFixtureService(t *testing.T, dir string, github services.WorkbenchGitHubDependencies) *services.Service {
	t.Helper()
	service, err := services.NewWithWorkbenchDependencies(dir, func(path string) (services.Store, error) {
		return dal.Open(path)
	}, services.BuiltinWorkbenchPluginRegistry(), services.ObsidianSyncOptions{}, github)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func writeListDiscoverySnapshot(t *testing.T, path string, seed map[string]listDiscoverySeedRow, roles []string, synced map[string]common.WorkbenchTask) {
	t.Helper()
	db, err := dal.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	groups := make(map[string][]common.WorkbenchTask)
	connections := make(map[string]common.WorkbenchConnection)
	for _, role := range roles {
		row := seed[role]
		task := synced[row.Title]
		connection := common.WorkbenchConnection{ID: task.ConnectionID, Kind: row.Kind, Mode: task.Mode, Version: 1}
		if row.Repository != "" {
			// Publish the QA snapshot as paused mock scopes, without persisting live authorization records.
			connection.Name, connection.Repository, connection.Mode, connection.Paused = row.Repository, row.Repository, "mock", true
			task.Kind, task.Mode = connection.Kind, connection.Mode
		}
		groups[connection.ID] = append(groups[connection.ID], task)
		connections[connection.ID] = connection
	}
	observed := time.Now().UTC()
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		if err := db.CommitWorkbenchImport(connections[id], nil, nil, groups[id], &observed); err != nil {
			t.Fatal(err)
		}
	}
	for _, role := range roles {
		row := seed[role]
		if len(row.WorkspaceLabels) > 0 {
			if err := db.SetWorkbenchLabels(synced[row.Title].ID, row.WorkspaceLabels); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func verifyListDiscoveryFixtureCLI(t *testing.T, cli, clone string, seed map[string]listDiscoverySeedRow, roles []string, synced map[string]common.WorkbenchTask, evidence string) map[string]listDiscoveryIdentity {
	t.Helper()
	service := openListDiscoveryFixtureService(t, clone, services.WorkbenchGitHubDependencies{
		Credentials: &apiGitHubCredentials{}, Transport: listDiscoveryTransport(func(req *http.Request) (*http.Response, error) {
			t.Errorf("offline fixture attempted outbound HTTP: %s", req.URL.Host)
			return nil, fmt.Errorf("fixture readback denied outbound HTTP")
		}),
	})
	defer service.Close()
	httpServer, err := listenWorkbenchHTTP(service, config.HTTPSocketPath(clone), clone)
	if err != nil {
		t.Fatal(err)
	}
	defer httpServer.close()
	run := func(stdin string, args ...string) json.RawMessage {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), cli, args...)
		cmd.Env = append(os.Environ(), "APILOT_DATA_DIR="+clone)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("CLI %v: %v (%s)", args, err, out)
		}
		t.Logf("%s %q stdin=%q exit=%d", cli, args, stdin, cmd.ProcessState.ExitCode())
		var response struct{ Data json.RawMessage }
		if err := json.Unmarshal(out, &response); err != nil || len(response.Data) == 0 {
			t.Fatalf("CLI %v invalid JSON envelope: %s (%v)", args, out, err)
		}
		return response.Data
	}
	inventory := run(`{"timezone":"UTC","limit":100}`, "workbench", "task", "query", "-", "--json")
	var result common.WorkbenchTaskQueryResult
	if err := json.Unmarshal(inventory, &result); err != nil || result.QueryTotal != len(roles) || len(result.Items) != len(roles) {
		t.Fatalf("invalid inventory: %s (%v)", inventory, err)
	}
	byID := make(map[string]common.WorkbenchTask, len(roles))
	for _, item := range result.Items {
		byID[item.Task.ID] = item.Task
	}
	ids := make(map[string]listDiscoveryIdentity, len(roles))
	for _, role := range roles {
		row := seed[role]
		original := synced[row.Title]
		task := byID[original.ID]
		assertListDiscoverySeedRow(t, role, row, task, original)
		ids[role] = listDiscoveryIdentity{TaskID: task.ID, ConnectionID: task.ConnectionID}
		t.Logf("%s task=%s connection=%s assertions OK", role, task.ID, task.ConnectionID)
	}
	if ids["a"].ConnectionID == ids["b"].ConnectionID || ids["a"].ConnectionID != ids["workspace"].ConnectionID || ids["b"].ConnectionID != ids["closed"].ConnectionID {
		t.Fatalf("incorrect GitHub scope identities: %+v", ids)
	}
	readback := map[string]json.RawMessage{"inventory": inventory}
	for _, role := range []string{"a", "b"} {
		detail := run("", "workbench", "task", "show", ids[role].TaskID, "--json")
		var task common.WorkbenchTask
		if err := json.Unmarshal(detail, &task); err != nil || task.ID != ids[role].TaskID {
			t.Fatalf("bad detail for %s: %s (%v)", role, detail, err)
		}
		assertListDiscoverySeedRow(t, role, seed[role], task, synced[seed[role].Title])
		readback[role] = detail
	}
	listDiscoveryWriteJSON(t, filepath.Join(evidence, "cli-readback.json"), readback)
	return ids
}

func assertListDiscoverySeedRow(t *testing.T, role string, row listDiscoverySeedRow, task, original common.WorkbenchTask) {
	t.Helper()
	if task.ID == "" || task.ID != original.ID || task.ConnectionID != original.ConnectionID || task.Title != row.Title || task.Kind != row.Kind || task.State != row.State {
		t.Fatalf("incorrect identity or state for %s: %+v", role, task)
	}
	if row.Repository != "" {
		raw := row.State
		if raw == "done" {
			raw = "closed"
		}
		if task.NativeID != row.Number || task.NativeFields["repository"] != row.Repository || task.NativeFields["state"] != raw ||
			task.NativeFields["updated_at"] != row.Updated || task.Locator != "https://github.com/"+row.Repository+"/issues/"+row.Number {
			t.Fatalf("incorrect source fields for %s: %+v", role, task)
		}
	}
	var workspaceLabels []string
	for _, label := range task.WorkbenchLabels {
		workspaceLabels = append(workspaceLabels, label.Name)
	}
	if !slices.Equal(task.Labels, row.SourceLabels) || !slices.Equal(workspaceLabels, row.WorkspaceLabels) {
		t.Fatalf("incorrect label origins for %s: source %v, workspace %v", role, task.Labels, workspaceLabels)
	}
	if row.Assignee == "" && len(task.Assignees) != 0 || row.Assignee != "" && !slices.Equal(task.Assignees, []string{row.Assignee}) {
		t.Fatalf("incorrect assignees for %s: %v", role, task.Assignees)
	}
}

func listDiscoveryRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func listDiscoveryWriteJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}
