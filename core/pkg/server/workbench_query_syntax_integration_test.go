//go:build darwin || linux

package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/dal"
	"github.com/alswl/apilot/core/pkg/services"
)

func TestWorkbenchTaskQuerySyntaxConnectors(t *testing.T) {
	dir := t.TempDir()
	if path := os.Getenv("APILOT_QUERY_FIXTURE_DIR"); path != "" {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		dir = path
	}
	// Use GitHub REST issue payloads, including a pull request that the Issue
	// connector must drop and timestamps with offsets and fractional seconds.
	github := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer query-fixture-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body string
		switch r.URL.Path {
		case "/user":
			body = `{"id":17,"login":"synthetic"}`
		case "/repos/alswl/issues":
			body = `{"id":1,"full_name":"alswl/issues","has_issues":true}`
		case "/repos/alswl/other":
			body = `{"id":2,"full_name":"alswl/other","has_issues":true}`
		case "/repos/alswl/issues/issues":
			body = `[
				{"id":101,"number":1,"title":"Progress","state":"open","updated_at":"2026-01-02T01:00:00+02:00","labels":[{"name":"status: In progress "},{"name":"status:IN PROGRESS"}]},
				{"id":102,"number":2,"title":"Review","state":"open","updated_at":"2026-01-01T23:00:00.1Z","labels":[{"name":"status:In review"}]},
				{"id":103,"number":3,"title":"Done","state":"closed","state_reason":"completed","updated_at":"2026-01-02T00:00:00Z"},
				{"id":104,"number":4,"title":"Fallback","state":"open","updated_at":"2026-01-01T23:00:00Z"},
				{"id":105,"number":5,"title":"Ambiguous","state":"open","updated_at":"2026-01-03T00:00:00Z","labels":[{"name":"status:In progress"},{"name":"status:In review"}]},
				{"id":106,"number":6,"title":"Workbench only","state":"open","labels":[{"name":"status: "}]},
				{"id":107,"number":7,"title":"Pull request","state":"open","updated_at":"2026-01-04T00:00:00Z","labels":[{"name":"status:In review"}],"pull_request":{}}
			]`
		case "/repos/alswl/other/issues":
			body = `[{"id":201,"number":2,"title":"Other repository","state":"open","updated_at":"2026-01-04T00:00:00Z","labels":[{"name":"status:In review"}]}]`
		default:
			t.Errorf("unexpected GitHub request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, body)
	}))
	defer github.Close()

	s, err := services.NewWithWorkbenchDependencies(dir, func(path string) (services.Store, error) {
		return dal.Open(path)
	}, services.BuiltinWorkbenchPluginRegistry(), services.ObsidianSyncOptions{}, services.WorkbenchGitHubDependencies{
		Credentials: &apiGitHubCredentials{}, APIURL: github.URL, Transport: github.Client().Transport,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	socket := config.HTTPSocketPath(dir)
	httpServer, err := listenWorkbenchHTTP(s, socket, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer httpServer.close()

	for _, name := range []string{"issues", "other"} {
		_, err := s.ConfigureWorkbenchGitHub(common.WorkbenchConnection{
			Kind: common.WorkbenchGitHubRepository, Name: name, Repository: "alswl/" + name,
		}, "query-fixture-token", nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	vault := filepath.Join(dir, "vault")
	if err := os.Mkdir(vault, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, "QA174-path-only.md"), []byte("# QA174-section-only\n- [/] Same status in Obsidian\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveWorkbench(common.WorkbenchConnection{Kind: common.WorkbenchObsidianTasks, Name: "Vault", Vault: vault}); err != nil {
		t.Fatal(err)
	}

	remote := services.NewRemote(config.SocketPath(dir))
	byTitle := make(map[string]common.WorkbenchTask)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		result, err := remote.QueryWorkbenchTasks(t.Context(), common.WorkbenchTaskQuery{Timezone: "UTC"})
		if err != nil {
			if common.ProtocolError(err).Code == "STALE_REVISION" {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			t.Fatal(err)
		}
		clear(byTitle)
		for _, item := range result.Items {
			byTitle[item.Task.Title] = item.Task
		}
		if len(byTitle) >= 8 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(byTitle) != 8 || byTitle["Pull request"].ID != "" || byTitle["Same status in Obsidian"].State != "in_progress" {
		t.Fatalf("unexpected connector snapshot: %+v", byTitle)
	}
	if err := remote.SetWorkbenchLabels(byTitle["Workbench only"].ID, []string{"status:In review"}); err != nil {
		t.Fatal(err)
	}

	cli := os.Getenv("APILOT_QUERY_FIXTURE_CLI")
	check := func(input common.WorkbenchTaskQuery, total int, ids ...string) common.WorkbenchTaskQueryResult {
		t.Helper()
		assertResult := func(entry string, result common.WorkbenchTaskQueryResult) {
			t.Helper()
			got := make([]string, 0, len(result.Items))
			for _, item := range result.Items {
				got = append(got, item.Task.ID)
			}
			if result.QueryTotal != total || !slices.Equal(got, ids) {
				t.Fatalf("%s %+v: total %d, IDs %v, want %d and %v", entry, input, result.QueryTotal, got, total, ids)
			}
		}
		result, err := remote.QueryWorkbenchTasks(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		assertResult("HTTP", result)
		if cli != "" {
			data, status := runQueryFixtureCLI(t, cli, dir, input)
			var cliResult common.WorkbenchTaskQueryResult
			if status != 0 || json.Unmarshal(data.Data, &cliResult) != nil {
				t.Fatalf("CLI exit %d: %+v", status, data)
			}
			assertResult("CLI", cliResult)
			if result.PageToken != cliResult.PageToken || result.Revision != cliResult.Revision || result.AsOfDate != cliResult.AsOfDate {
				t.Fatal("CLI continuation metadata differs from HTTP")
			}
		}
		return result
	}

	progress, review := byTitle["Progress"].ID, byTitle["Review"].ID
	fallback, workbenchOnly := byTitle["Fallback"].ID, byTitle["Workbench only"].ID
	const scope = "is:issue repo:alswl/issues "
	const syntax = scope + `sort:updated-desc (status:"In progress" OR status:"In review")`
	input := common.WorkbenchTaskQuery{Timezone: "UTC", QuerySyntax: syntax}
	check(input, 2, review, progress)
	input.Expression, input.Keyword = `task.status == "open"`, "Progress"
	check(input, 1, progress)
	input.Expression, input.Keyword = "", ""
	input.QuerySyntax = scope + `status:"in PROGRESS"`
	check(input, 1, progress)
	input.QuerySyntax = scope + `status:"In review"`
	check(input, 1, review)
	input.QuerySyntax = scope + `status:Done`
	check(input, 1, byTitle["Done"].ID)
	input.QuerySyntax = scope + `sort:updated-desc status:Open`
	check(input, 2, fallback, workbenchOnly)
	input.QuerySyntax = `status:"In progress"`
	input.Display.SortBy = "task.title"
	check(input, 2, progress, byTitle["Same status in Obsidian"].ID)
	input.Display = common.WorkbenchQueryDisplay{}

	obsidian := byTitle["Same status in Obsidian"]
	if err := remote.SetWorkbenchLabels(obsidian.ID, []string{"qa-shared"}); err != nil {
		t.Fatal(err)
	}
	input = common.WorkbenchTaskQuery{
		Timezone: "UTC", Keyword: "sAME STATUS", States: []string{"in_progress"},
		Expression: `"qa-shared" in task.labels && task.status == "in_progress"`,
	}
	check(input, 1, obsidian.ID)
	input.SourceIDs = []string{obsidian.ConnectionID}
	input.Display = common.WorkbenchQueryDisplay{Fields: []string{"native.file", "native.path", "native.section"}, SortBy: "native.path"}
	for _, candidate := range []common.WorkbenchTask{obsidian, byTitle["Done"]} {
		inventory, err := s.WorkbenchConnectorTaskDetail(t.Context(), candidate.ID, "field_inventory", "", candidate.ConnectionID)
		if err != nil || inventory.Inventory == nil || inventory.Inventory.Evidence != "source_snapshot" ||
			len(inventory.Inventory.Fields) == 0 || inventory.Inventory.Common["title"].Type == "" {
			t.Fatalf("built-in inventory for %s: %+v %v", candidate.Kind, inventory, err)
		}
	}
	layout := check(input, 1, obsidian.ID)
	for _, key := range []string{"file", "path", "section"} {
		if !slices.ContainsFunc(layout.Sources, func(source common.WorkbenchQuerySource) bool {
			return source.ID == obsidian.ConnectionID && slices.ContainsFunc(source.NativeFields, func(field common.WorkbenchQueryFieldInfo) bool {
				return field.Key == key && field.Display && field.Sort
			})
		}) {
			t.Fatalf("missing Obsidian layout and mapping field %q: %+v", key, layout.Sources)
		}
	}
	item := layout.Items[0]
	detail, err := remote.WorkbenchTask(obsidian.ID)
	if err != nil || !strings.Contains(detail.Locator, "QA174-path-only.md") ||
		detail.NativeFields["section"] != "QA174-section-only" || detail.NativeFields["path"] != "QA174-path-only.md" ||
		item.Task.Locator != detail.Locator ||
		item.Fields["native.path"].Text == nil || *item.Fields["native.path"].Text != detail.NativeFields["path"] ||
		item.Task.NativeFields["file"] != "QA174-path-only.md" ||
		item.Fields["native.file"].Text == nil || *item.Fields["native.file"].Text != "QA174-path-only.md" ||
		item.Fields["native.section"].Text == nil || *item.Fields["native.section"].Text != "QA174-section-only" {
		t.Fatalf("query layout or raw source detail lost: %+v / %+v (%v)", item, detail, err)
	}
	for _, keyword := range []string{"qa174-path-only", "qa174-section-only"} {
		input.Keyword = keyword
		check(input, 0)
	}
	input.Keyword = ""
	input.Fields = []common.WorkbenchQueryField{{
		ID: "heading", Key: "heading", Name: "Heading", Type: "text",
		Mappings: map[string]common.WorkbenchQueryMapping{obsidian.ConnectionID: {Kind: "native", Key: "section"}},
	}}
	input.Expression = `custom.heading == "QA174-section-only"`
	check(input, 1, obsidian.ID)

	for _, expression := range []string{
		`native["section"] == "QA174-section-only"`,
		`native.section == "QA174-section-only"`,
		`!("section" in native)`,
		`!has(native.section)`,
		`"section" in native`,
		`native["sec" + "tion"] == "QA174-section-only"`,
	} {
		for _, sources := range [][]string{input.SourceIDs, nil} {
			bad := common.WorkbenchTaskQuery{Timezone: "UTC", SourceIDs: sources, Expression: expression, Keyword: "matches no task"}
			_, err := remote.QueryWorkbenchTasks(t.Context(), bad)
			problem := common.ProtocolError(err)
			if err == nil || problem.Code != "INVALID_ARGUMENT" || !strings.Contains(problem.Message, "is retired") ||
				!strings.Contains(problem.Message, "custom.<key>") || problem.Details["line"] == nil || problem.Details["column"] == nil {
				t.Fatalf("HTTP retired predicate %s: %v", expression, err)
			}
			if cli != "" {
				data, status := runQueryFixtureCLI(t, cli, dir, bad)
				if status != 2 || data.Error == nil || data.Error.Message != problem.Message ||
					data.Error.Code != problem.Code || data.Error.Details["line"] != problem.Details["line"] ||
					data.Error.Details["column"] != problem.Details["column"] {
					t.Fatalf("CLI retired predicate %s, exit %d: %+v", expression, status, data.Error)
				}
			}
		}
	}

	// Same instant expressed with a different offset. The next page crosses the tie.
	input = common.WorkbenchTaskQuery{Timezone: "UTC", QuerySyntax: scope + `sort:updated-desc (status:Open OR status:"In progress" OR status:"In review")`}
	tied := []string{progress, fallback}
	slices.Sort(tied)
	input.Limit = 2
	first := check(input, 4, review, tied[0])
	input.Offset, input.RequiredRevision, input.AsOfDate, input.PageToken = 2, first.Revision, first.AsOfDate, first.PageToken
	check(input, 4, tied[1], workbenchOnly)
	input.QuerySyntax = strings.Replace(input.QuerySyntax, "sort:updated-desc ", "", 1)
	if _, err := remote.QueryWorkbenchTasks(t.Context(), input); err == nil || common.ProtocolError(err).Code != "STALE_REVISION" {
		t.Fatalf("changed sort accepted a continuation: %v", err)
	}

	// Legacy CEL, literal keyword, exact lookup and display sorting remain available.
	input = common.WorkbenchTaskQuery{Timezone: "UTC", Expression: `task.status == "open" && task.title in ["Progress", "Review"]`, Display: common.WorkbenchQueryDisplay{SortBy: "task.title"}}
	check(input, 2, progress, review)
	input = common.WorkbenchTaskQuery{Timezone: "UTC", Keyword: "status:In review", IssueRepository: "alswl/issues", IssueNumber: "2"}
	check(input, 1, review)
	if cli != "" {
		data, status := runQueryFixtureCLI(t, cli, dir, common.WorkbenchTaskQuery{Timezone: "UTC", QuerySyntax: "is:issue\n(status:Open"})
		if status != 2 || data.Error == nil || data.Error.Code != "INVALID_ARGUMENT" ||
			data.Error.Details["line"] != float64(2) || data.Error.Details["column"] != float64(13) {
			t.Fatalf("CLI exit %d: %+v", status, data.Error)
		}
	}

	t.Logf("HTTP socket=%s profile=%s Review=%s Progress=%s tie=%v missing=%s", socket, dir, review, progress, tied, workbenchOnly)
	if os.Getenv("APILOT_QUERY_FIXTURE_SERVE") == "1" {
		// The packaged Workbench uses HTTP for Tasks and IPC for automation state.
		ipc, err := Listen(s, config.SocketPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		defer ipc.Close()
		ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt)
		defer stop()
		fmt.Printf("READY APILOT_DATA_DIR=%s HTTP_SOCKET=%s REVIEW_ID=%s PROGRESS_ID=%s TIE_IDS=%s\n", dir, socket, review, progress, strings.Join(tied, ","))
		<-ctx.Done()
	}
}

func runQueryFixtureCLI(t *testing.T, cli, dir string, input common.WorkbenchTaskQuery) (struct {
	Data  json.RawMessage
	Error *common.Error
}, int) {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), cli, "workbench", "task", "query", "-", "--json")
	cmd.Env = append(os.Environ(), "APILOT_DATA_DIR="+dir)
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	status := 0
	if err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		status = exit.ExitCode()
	}
	var response struct {
		Data  json.RawMessage
		Error *common.Error
	}
	if err := json.Unmarshal(out, &response); err != nil {
		t.Fatalf("CLI exit %d output %q: %v", status, out, err)
	}
	return response, status
}
