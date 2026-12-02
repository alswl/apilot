package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/dal"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/egoist/mygo/ui"
)

func TestTaskLayoutFieldsUseSelectedSourceCapabilities(t *testing.T) {
	previousLanguage := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	dir := t.TempDir()
	vault := filepath.Join(dir, "vault")
	if err := os.Mkdir(vault, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, "a-notes.md"), []byte("- [ ] A vault task #release\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, "z-notes.md"), []byte("- [ ] Z vault task #release\n"), 0600); err != nil {
		t.Fatal(err)
	}
	core, err := services.New(dir, func(path string) (services.Store, error) { return dal.Open(path) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	vaultID, err := core.SaveWorkbench(common.WorkbenchConnection{Kind: obsidianTasks, Name: "Vault", Vault: vault})
	if err != nil {
		t.Fatal(err)
	}
	repoID, err := core.SaveWorkbench(common.WorkbenchConnection{Kind: common.WorkbenchGitHubIssues, Name: "Repo", Repository: "alswl/issues"})
	if err != nil {
		t.Fatal(err)
	}
	m := newFramework()
	m.connectionsData = []connection{
		{ID: vaultID, Name: "Vault", SourceKind: obsidianTasks},
		{ID: repoID, Name: "Repo", SourceKind: common.WorkbenchGitHubIssues},
	}
	m.customQuery.config.Timezone = "UTC"
	m.customQuery.config.Fields = []common.WorkbenchQueryField{{
		ID: "mapped-status", Key: "workflow", Name: "Workflow", Type: "single_select",
		Mappings: map[string]common.WorkbenchQueryMapping{
			vaultID: {Kind: "standard", Key: "status"},
			repoID:  {Kind: "standard", Key: "status"},
		},
	}}
	view := m.newTaskQueryView("Existing").Query
	view.List.SortBy, view.List.Descending = "native.file", true
	view.Board.SortBy, view.Board.Descending, view.Board.SumBy = "native.file", true, "native.line"

	baseline := common.WorkbenchTaskQuery{Timezone: "UTC", Fields: m.customQuery.config.Fields, Display: view.List}
	deadline := time.Now().Add(5 * time.Second)
	var result common.WorkbenchTaskQueryResult
	for {
		result, err = core.QueryWorkbenchTasks(t.Context(), baseline)
		if err == nil && slices.ContainsFunc(result.Items, func(item common.WorkbenchQueryItem) bool {
			return item.Task.ConnectionID == vaultID
		}) && slices.ContainsFunc(result.Items, func(item common.WorkbenchQueryItem) bool {
			return item.Task.ConnectionID == repoID
		}) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("mixed connector fixtures failed to load: %v, %d tasks", err, result.QueryTotal)
		}
		time.Sleep(20 * time.Millisecond)
	}
	file, line := queryInfo(result.Fields, "native.file"), queryInfo(result.Fields, "native.line")
	if !file.Sort || !line.Sum {
		t.Fatalf("fixture did not publish native capabilities: %+v %+v", file, line)
	}
	if slices.ContainsFunc(result.Fields, func(field common.WorkbenchQueryFieldInfo) bool {
		return strings.HasPrefix(field.ID, "native.") && field.Group
	}) {
		t.Fatal("the native fixture fields unexpectedly support grouping")
	}
	m.sourceFilter, m.sourceFilterID = "Vault", vaultID
	if input := m.queryInput(*view); input.Display.SortBy != "" {
		t.Fatalf("first scoped query assumed an unverified catalog: %+v", input.Display)
	}
	m.sourceFilter, m.sourceFilterID = "全部来源", ""
	m.customQuery.result = &result
	settings := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() { m.customQueryDisplay(c, *view) })
	}, 860, 730)
	click(t, settings, "Sort field")
	t.Logf("Core mixed catalog file.Sort=%v line.Sum=%v, desktop sort=%q, chooser exposes file=%v", file.Sort, line.Sum, m.queryInput(*view).Display.SortBy, settings.HasText("file"))
	if settings.HasText("file") || !settings.HasText("Workflow") || !settings.HasText("Priority") {
		t.Fatalf("mixed sort choices: %v", settings.Texts())
	}
	settings.Key(0, ui.KeyEscape)

	query := func() common.WorkbenchTaskQueryResult {
		t.Helper()
		input := m.queryInput(*view)
		result, err := core.QueryWorkbenchTasks(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		m.customQuery.result, m.customQuery.resultInput = &result, &input
		return result
	}
	titles := func(result common.WorkbenchTaskQueryResult) []string {
		var titles []string
		for _, row := range result.Items {
			if row.Task.ConnectionID == vaultID {
				titles = append(titles, row.Task.Title)
			}
		}
		return titles
	}
	if got := titles(query()); !slices.Equal(got, []string{"A vault task #release", "Z vault task #release"}) {
		t.Fatalf("mixed view must sort by title without its dormant descending native sort: %v", got)
	}

	m.sourceFilter, m.sourceFilterID = "Vault", vaultID
	if m.taskQueryDisplayResult(*view) != nil {
		t.Fatal("the previous mixed result was accepted after switching to the vault")
	}
	if got := titles(query()); !slices.Equal(got, []string{"Z vault task #release", "A vault task #release"}) {
		t.Fatalf("scoped view must restore native descending order: %v", got)
	}
	settings.Frame()
	click(t, settings, "Sort field")
	if !settings.HasText("file") || !settings.HasText("Workflow") {
		t.Fatalf("scoped sort choices: %v", settings.Texts())
	}
	settings.Key(0, ui.KeyEscape)

	m.taskBoard = true
	view.Board.ColumnBy, view.Board.SliceBy = "mapped-status", "task.status"
	scoped := query()
	if scoped.QueryTotal != 2 || len(scoped.Columns) != 1 || scoped.Columns[0].Sum == nil ||
		*scoped.Columns[0].Sum != "2" || m.queryInput(*view).Display.ColumnBy != "mapped-status" {
		t.Fatalf("scoped board lost the native sum or mapped grouping: %+v", scoped.Columns)
	}
	settings.Frame()
	click(t, settings, "Field sum")
	if !settings.HasText("line") || !settings.HasText("Priority") {
		t.Fatalf("scoped sum choices: %v", settings.Texts())
	}
	settings.Key(0, ui.KeyEscape)
	m.customQuery.slice = new(string)
	m.sourceFilter, m.sourceFilterID = "全部来源", ""
	if m.taskQueryDisplayResult(*view) != nil || m.queryInput(*view).SliceValue != nil {
		t.Fatal("switching source carried a stale result or slice selection")
	}
	m.customQuery.slice = nil
	mixed := query()
	if mixed.QueryTotal <= scoped.QueryTotal || m.queryInput(*view).Display.SumBy != "" {
		t.Fatalf("mixed board did not expand results or suspend native sum: %+v", mixed.Columns)
	}
	for _, group := range mixed.Columns {
		if group.Sum != nil {
			t.Fatalf("mixed board still calculated a native sum: %+v", group)
		}
	}
	settings.Frame()
	click(t, settings, "Field sum")
	if settings.HasText("line") || !settings.HasText("Priority") {
		t.Fatalf("mixed sum choices: %v", settings.Texts())
	}
	if view.List.SortBy != "native.file" || !view.List.Descending || view.Board.SumBy != "native.line" {
		t.Fatal("rendering and execution mutated the saved native layout")
	}
}
