package services

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
)

type listDiscoveryStore struct {
	Store
	scopes []common.WorkbenchQueryScope
	tasks  []common.WorkbenchTask
}

func (s listDiscoveryStore) WorkbenchQuerySnapshot(_ context.Context, boundaryOnly bool) (int64, []common.WorkbenchQueryScope, []common.WorkbenchTask, error) {
	if boundaryOnly {
		return 42, s.scopes, nil, nil
	}
	return 42, s.scopes, s.tasks, nil
}

func listDiscoveryService() *Service {
	repoA := common.WorkbenchConnection{ID: "repo-a", Kind: common.WorkbenchGitHubRepository, Repository: "owner/a"}
	repoB := common.WorkbenchConnection{ID: "repo-b", Kind: common.WorkbenchGitHubRepository, Repository: "owner/b"}
	local := common.WorkbenchConnection{ID: "local", Kind: common.WorkbenchLocal}
	return &Service{store: listDiscoveryStore{
		scopes: []common.WorkbenchQueryScope{{WorkbenchConnection: repoA}, {WorkbenchConnection: repoB}, {WorkbenchConnection: local}},
		tasks: []common.WorkbenchTask{
			{ID: "issue-a", ConnectionID: repoA.ID, Kind: repoA.Kind, NativeID: "7", Title: "Alpha rollout", State: "open",
				Labels: []string{"release", "status:In review"}, Assignees: []string{"octocat"}, NativeFields: map[string]string{"updated_at": "2026-01-01T10:00:00Z"}},
			{ID: "issue-b", ConnectionID: repoB.ID, Kind: repoB.Kind, NativeID: "7", Title: "Beta rollout", State: "open",
				Labels: []string{"release"}, NativeFields: map[string]string{"updated_at": "2026-01-01T11:00:00Z"}},
			{ID: "issue-workspace", ConnectionID: repoA.ID, Kind: repoA.Kind, Title: "Gamma rollout", State: "open",
				WorkbenchLabels: []common.WorkbenchLabel{{Name: "status:In review"}}, NativeFields: map[string]string{"updated_at": "2026-01-01T12:00:00+01:00"}},
			{ID: "issue-done", ConnectionID: repoA.ID, Kind: repoA.Kind, Title: "Closed rollout", State: "done", Labels: []string{"release"}},
			{ID: "local-task", ConnectionID: local.ID, Kind: local.Kind, Title: "Local rollout foo:bar", State: "open"},
		},
	}}
}

func TestWorkbenchListDiscoveryConditions(t *testing.T) {
	service := listDiscoveryService()
	read := func(input common.WorkbenchTaskQuery, want ...string) common.WorkbenchTaskQueryResult {
		t.Helper()
		input.Timezone = "UTC"
		input.Display.SortBy = "task.title"
		result, err := service.QueryWorkbenchTasks(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(result.Items))
		for _, item := range result.Items {
			ids = append(ids, item.Task.ID)
		}
		if result.QueryTotal != len(want) || !slices.Equal(ids, want) {
			t.Fatalf("%+v: got total %d and IDs %v, want %v", input, result.QueryTotal, ids, want)
		}
		return result
	}
	input := common.WorkbenchTaskQuery{
		ListQuery: `rollout is:issue (status:"In review" OR repo:owner/b) OR Closed rollout`,
		States:    []string{"open"}, SourceIDs: []string{"repo-a"}, Expression: `"release" in task.labels`,
	}
	result := read(input, "issue-a")
	if result.Items[0].Task.NativeID != "7" || !slices.Equal(result.Items[0].Task.Assignees, []string{"octocat"}) {
		t.Fatalf("task display data lost: %+v", result.Items[0].Task)
	}
	input.SourceIDs = nil
	read(input, "issue-a", "issue-b")
	input.States = []string{"done"}
	read(input, "issue-done")
	input.States = []string{"unknown"}
	read(input)
	read(common.WorkbenchTaskQuery{ListQuery: `Alpha rollout OR Gamma rollout`, Expression: `"release" in task.labels`}, "issue-a")
	read(common.WorkbenchTaskQuery{ListQuery: `rollout status:"In review"`}, "issue-a")
	read(common.WorkbenchTaskQuery{ListQuery: `rollout`, Expression: `"status:In review" in task.labels`}, "issue-a", "issue-workspace")
	read(common.WorkbenchTaskQuery{ListQuery: `rollout`, Expression: `"release" in task.labels`}, "issue-a", "issue-b", "issue-done")
	read(common.WorkbenchTaskQuery{ListQuery: `rollout`}, "issue-a", "issue-b", "issue-done", "issue-workspace", "local-task")
	read(common.WorkbenchTaskQuery{ListQuery: `"Alpha rollout" OR Beta AND repo:owner/b`}, "issue-a", "issue-b")
	read(common.WorkbenchTaskQuery{ListQuery: `(Alpha OR Beta) AND repo:owner/b`}, "issue-b")
	read(common.WorkbenchTaskQuery{ListQuery: `ALPHA ROLLOUT`}, "issue-a")
	read(common.WorkbenchTaskQuery{ListQuery: `rollout "Alpha"`}, "issue-a")
	read(common.WorkbenchTaskQuery{ListQuery: `rollout Alpha`})
	read(common.WorkbenchTaskQuery{ListQuery: `LOCAL rollout foo:bar`}, "local-task")
	read(common.WorkbenchTaskQuery{ListQuery: `"status:In review" AND rollout`}, "issue-a", "issue-workspace")

	legacy := common.WorkbenchTaskQuery{Keyword: `foo:bar`, Expression: `task.status == "open"`}
	read(legacy, "local-task")
	legacy.Keyword = "rollout"
	legacy.QuerySyntax = `is:issue sort:updated-desc (status:"In review" OR repo:owner/b)`
	result = read(legacy, "issue-b", "issue-a")
	encoded, err := json.Marshal(result)
	if err != nil || strings.Contains(string(encoded), `"sort_override"`) {
		t.Fatalf("legacy result changed: %s (%v)", encoded, err)
	}
	legacy.ListQuery = " \t\n\u2003"
	blank := read(legacy, "issue-b", "issue-a")
	if blank.SortOverride != result.SortOverride || blank.PageToken != result.PageToken {
		t.Fatalf("blank query sort/token %q/%q, omitted query %q/%q", blank.SortOverride, blank.PageToken, result.SortOverride, result.PageToken)
	}
}

func TestWorkbenchListDiscoveryPaging(t *testing.T) {
	service := listDiscoveryService()
	read := func(input common.WorkbenchTaskQuery) common.WorkbenchTaskQueryResult {
		t.Helper()
		result, err := service.QueryWorkbenchTasks(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	input := common.WorkbenchTaskQuery{Timezone: "UTC", Limit: 1, States: []string{"open"},
		ListQuery: `rollout is:issue`, Expression: `"release" in task.labels`, Display: common.WorkbenchQueryDisplay{SortBy: "task.title"}}
	checkPages := func(input common.WorkbenchTaskQuery, firstID, secondID, sortOverride string) common.WorkbenchTaskQuery {
		t.Helper()
		first := read(input)
		input.Offset, input.RequiredRevision, input.AsOfDate, input.PageToken = 1, first.Revision, first.AsOfDate, first.PageToken
		second := read(input)
		if first.QueryTotal != 2 || second.QueryTotal != 2 || len(first.Items) != 1 || len(second.Items) != 1 ||
			first.Items[0].Task.ID != firstID || second.Items[0].Task.ID != secondID || first.SortOverride != sortOverride || second.SortOverride != sortOverride {
			t.Fatalf("unexpected pages: %+v / %+v", first, second)
		}
		return input
	}
	checkPages(input, "issue-a", "issue-b", "")
	input.ListQuery += ` sort:updated-desc`
	continuation := checkPages(input, "issue-b", "issue-a", "updated-desc")
	resized := continuation
	resized.Limit = 2
	if page := read(resized); len(page.Items) != 1 || page.Items[0].Task.ID != "issue-a" {
		t.Fatalf("changing limit no longer allows continuation: %+v", page)
	}
	for _, change := range []func(*common.WorkbenchTaskQuery){
		func(input *common.WorkbenchTaskQuery) { input.ListQuery = `Alpha rollout` },
		func(input *common.WorkbenchTaskQuery) { input.SourceIDs = []string{"repo-a"} },
		func(input *common.WorkbenchTaskQuery) { input.Expression = `"status:In review" in task.labels` },
		func(input *common.WorkbenchTaskQuery) { input.States = []string{"done"} },
		func(input *common.WorkbenchTaskQuery) { input.Display.Descending = true },
	} {
		changed := continuation
		change(&changed)
		result, err := service.QueryWorkbenchTasks(t.Context(), changed)
		if err == nil || common.ProtocolError(err).Code != "STALE_REVISION" || len(result.Items) != 0 {
			t.Fatalf("changed continuation %+v: got %+v (%v)", changed, result, err)
		}
	}
	input.SourceIDs = []string{"repo-a"}
	if renewed := read(input); renewed.QueryTotal != 1 || len(renewed.Items) != 1 || renewed.Items[0].Task.ID != "issue-a" {
		t.Fatalf("bad renewed page: %+v", renewed)
	}
	ordered := read(common.WorkbenchTaskQuery{Timezone: "UTC", ListQuery: `rollout sort:updated-desc`})
	want := []string{"issue-b", "issue-workspace", "issue-a", "issue-done", "local-task"}
	if len(ordered.Items) != len(want) {
		t.Fatalf("unexpected sort result: %+v", ordered)
	}
	for i, id := range want {
		if ordered.Items[i].Task.ID != id {
			t.Fatalf("sort position %d: got %s, want %s", i, ordered.Items[i].Task.ID, id)
		}
	}
}

func TestWorkbenchListDiscoveryDiagnostics(t *testing.T) {
	service := listDiscoveryService()
	for _, tc := range []struct {
		query string
		line  int
		col   int
	}{
		{"部署 is:issue\n(status:Open", 2, 13},
		{"部署 status:", 1, 11},
		{"rollout AND OR Alpha", 1, 13},
		{"rollout AND", 1, 12},
		{`"Alpha"rollout`, 1, 8},
		{`rollout"Alpha"`, 1, 8},
		{"部署\nrollout\"Alpha\"", 2, 8},
		{`rollout (sort:updated-desc)`, 1, 15},
	} {
		_, err := service.QueryWorkbenchTasks(t.Context(), common.WorkbenchTaskQuery{Timezone: "UTC", ListQuery: tc.query})
		if err == nil {
			t.Fatalf("accepted invalid input %q", tc.query)
		}
		problem := common.ProtocolError(err)
		if problem.Code != "INVALID_ARGUMENT" || problem.Details["line"] != tc.line || problem.Details["column"] != tc.col {
			t.Fatalf("%q: got %+v, want line %d, column %d", tc.query, problem, tc.line, tc.col)
		}
	}
}
