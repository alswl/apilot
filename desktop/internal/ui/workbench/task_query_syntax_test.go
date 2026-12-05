package workbench

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/server"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/egoist/mygo/ui"
)

func TestTaskQuerySyntaxSwitchAndSaveView(t *testing.T) {
	previousLanguage := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	dir := t.TempDir()
	m := newFramework()
	m.useAdaptiveLayout()
	m.loadHostedNavigation(dir)

	legacy := savedTaskView{ID: "existing", Name: "Existing view", State: defaultTaskViewState("")}
	legacy.State.Query = "QA158"
	if err := m.saveNamedTaskView(legacy); err != nil {
		t.Fatal(err)
	}
	m.selectTaskView(legacy.ID)
	if m.activeTaskQuery() != nil || m.search != "QA158" {
		t.Fatal("existing text view did not restore")
	}
	preview := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Gap(8).Children(func() {
			m.taskListControls(c.Key("tasks"))
			m.savedTaskViewDialog(c.Key("save"))
		})
	}, 860, 580)
	if _, ok := preview.AccessByRole(ui.RoleButton, "Query Syntax"); !ok {
		t.Fatal("query syntax mode has no accessible entry")
	}
	click(t, preview, "Query Syntax")
	field, ok := preview.AccessByRole(ui.RoleTextField, "Task query")
	if !ok || !field.Multiline || field.ReadOnly || !preview.Focused("Task query") {
		t.Fatalf("expected an editable, focused query field: %+v, %v", field, ok)
	}
	const syntax = "is:issue repo:alswl/issues sort:updated-desc\n (status:\"In progress\" OR status:\"In review\") "
	preview.Type(syntax)
	view := m.activeTaskQuery()
	if view == nil {
		t.Fatal("query syntax mode was not selected")
	}
	input := m.queryInput(*view)
	if input.QuerySyntax != syntax || input.Keyword != "" || input.Expression != "" || m.search != "QA158" {
		t.Fatalf("query syntax or text draft changed: %+v, text=%q", input, m.search)
	}
	click(t, preview, "Text Search")
	if m.activeTaskQuery() != nil || m.search != "QA158" || !preview.Focused("Search tasks") {
		t.Fatal("switching back did not restore the text search and focus")
	}

	m.selectTaskView("")
	preview.Frame()
	click(t, preview, "Query Syntax")
	preview.Type(syntax)
	m.customQuery.valid = true
	m.customQuery.result = &common.WorkbenchTaskQueryResult{}
	preview.Frame()
	click(t, preview, "Save view")
	preview.Type("Syntax view")
	click(t, preview, "Save")
	if m.currentSavedView() == nil || m.currentSavedView().Name != "Syntax view" {
		t.Fatal("view was not saved")
	}

	reopened := newFramework()
	reopened.useAdaptiveLayout()
	reopened.loadHostedNavigation(dir)
	view = reopened.activeTaskQuery()
	if view == nil || !view.SyntaxMode || reopened.queryInput(*view).QuerySyntax != syntax {
		t.Fatalf("saved mode and exact query did not reopen: %+v", view)
	}
	reopened.setTaskSyntaxMode(false)
	reopened.saveCurrentTaskView()
	cfg, err := readTaskQueryConfig(filepath.Join(dir, "task-views.v2.json"))
	if err != nil || cfg.Views[1].Query.SyntaxMode || cfg.Views[1].Query.QuerySyntax != syntax {
		t.Fatalf("text mode did not persist with its syntax draft: %+v, %v", cfg, err)
	}
	reopened.selectTaskView(legacy.ID)
	if reopened.activeTaskQuery() != nil || reopened.search != "QA158" {
		t.Fatal("saving the syntax view changed the existing text view")
	}
}

func TestTaskQuerySyntaxCoreDiagnosticAndCEL(t *testing.T) {
	previousLanguage := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	dir := t.TempDir()
	runtime, err := server.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	m := newFramework()
	m.loadHostedNavigation(dir)
	cel := m.newTaskQueryView("CEL")
	cel.Query.Expression, cel.Query.Keyword = `task.status == "open"`, "literal:keyword"
	if err := m.saveNamedTaskView(cel); err != nil {
		t.Fatal(err)
	}
	m.selectTaskView(cel.ID)
	m.setTaskSyntaxMode(true)
	view := m.activeTaskQuery()
	view.QuerySyntax = "is:issue\n(status:Open"
	m.changeTaskQuery(*view)
	input := m.queryInput(*view)
	if input.Expression != cel.Query.Expression || input.Keyword != "" || input.QuerySyntax != view.QuerySyntax {
		t.Fatalf("unexpected mode input: %+v", input)
	}
	remote := services.NewRemote(config.SocketPath(dir))
	_, _, err = loadCustomQuery(t.Context(), remote, input, 0)
	if err == nil {
		t.Fatal("Core accepted missing parenthesis")
	}
	problem := common.ProtocolError(err)
	if problem.Details["line"] != float64(2) || problem.Details["column"] != float64(13) {
		t.Fatalf("Core diagnostic lost its position: %+v", problem.Details)
	}
	m.customQuery.diagnostic = err.Error()
	preview := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { m.customQueryControls(c.Key("controls"), *m.activeTaskQuery()) })
	}, 680, 580)
	field, ok := preview.AccessByRole(ui.RoleTextField, "Task query")
	if !ok || field.Description != err.Error() || !preview.HasText(err.Error()) {
		t.Fatalf("diagnostic missing from the editor or its accessibility description: %+v, %v", field, ok)
	}
	click(t, preview, "Text Search")
	input = m.queryInput(*m.activeTaskQuery())
	if input.Expression != cel.Query.Expression || input.Keyword != cel.Query.Keyword || input.QuerySyntax != "" {
		t.Fatalf("existing CEL and literal keyword did not restore: %+v", input)
	}
}

func TestTaskQuerySyntaxControlFitsTaskLayouts(t *testing.T) {
	previousLanguage := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	for _, english := range []bool{true, false} {
		englishUI.Store(english)
		for _, width := range []int{1190, 860, 680} {
			m := newFramework()
			m.useAdaptiveLayout()
			m.loadHostedNavigation(t.TempDir())
			m.connectionsData = []connection{{ID: "one", Name: "One"}, {ID: "two", Name: "Two"}, {ID: "three", Name: "Three"}, {ID: "four", Name: "Four"}}
			preview := ui.NewTester(m.view, width, 730)
			for _, control := range []string{tr("搜索任务"), tr("查询语法")} {
				if node, ok := preview.Access(control); !ok || node.Bounds.W < 28 || node.Bounds.X+node.Bounds.W > float32(width) {
					t.Fatalf("width %v, English %v, inaccessible control %q: %+v", width, english, control, node)
				}
			}
			click(t, preview, tr("查询语法"))
			for _, control := range []string{tr("任务查询"), tr("文本搜索")} {
				if node, ok := preview.Access(control); !ok || node.Bounds.W < 28 || node.Bounds.X+node.Bounds.W > float32(width) {
					t.Fatalf("width %v, English %v, inaccessible control %q: %+v", width, english, control, node)
				}
			}
		}
	}
}

func TestRetiredObsidianQueriesReopenForEditing(t *testing.T) {
	dir := t.TempDir()
	runtime, err := server.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	remote := services.NewRemote(config.SocketPath(dir))
	vault, err := remote.SaveWorkbench(common.WorkbenchConnection{Kind: common.WorkbenchObsidianTasks, Name: "QA Vault", Vault: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	open := func() *mockup {
		m := newFramework()
		m.loadHostedNavigation(dir)
		m.connectionsData = []connection{{ID: vault.ID, Name: vault.Name, SourceKind: obsidianTasks}}
		return m
	}
	first := open()
	legacy := savedTaskView{ID: "old-text", Name: "Old Text", State: defaultTaskViewState("")}
	legacy.State.Query = `title:plan | -has:section`
	legacy.State.SourceID, legacy.State.Source = vault.ID, vault.Name
	savedCEL := first.newTaskQueryView("Old CEL")
	savedCEL.State.SourceID, savedCEL.State.Source = vault.ID, vault.Name
	savedCEL.Query.Expression = `!has(native.section)`
	for _, view := range []savedTaskView{legacy, savedCEL} {
		if err := first.saveNamedTaskView(view); err != nil {
			t.Fatal(err)
		}
	}
	reopened := open()
	reopened.selectTaskView(legacy.ID)
	if reopened.search != legacy.State.Query || len(reopened.taskRows()) != 0 {
		t.Fatal("legacy reopen lost text or broadened results")
	}
	legacyPreview := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			reopened.taskListControls(c.Key("controls"))
			reopened.taskListResults(c.Key("results"), 0)
		})
	}, 860, 580)
	if field, ok := legacyPreview.AccessByRole(ui.RoleTextField, tr("搜索任务")); !ok || field.ReadOnly ||
		!legacyPreview.HasText(retiredObsidianSearchMessage("section")) {
		t.Fatal("legacy diagnostic or editable search box missing")
	}

	reopened.selectTaskView(savedCEL.ID)
	view := reopened.activeTaskQuery()
	if view == nil || view.Expression != savedCEL.Query.Expression {
		t.Fatalf("CEL view did not reopen with its original expression: %+v", view)
	}
	input := reopened.queryInput(*view)
	if len(input.SourceIDs) != 1 || input.SourceIDs[0] != vault.ID {
		t.Fatalf("saved source scope changed: %v", input.SourceIDs)
	}
	_, _, err = loadCustomQuery(t.Context(), remote, input, 0)
	if err == nil || common.ProtocolError(err).Code != "INVALID_ARGUMENT" {
		t.Fatalf("expected Core retired-field diagnostic: %v", err)
	}
	reopened.customQuery.diagnostic = err.Error()
	celPreview := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { reopened.customQueryControls(c.Key("controls"), *reopened.activeTaskQuery()) })
	}, 860, 580)
	if !celPreview.HasText(err.Error()) || len(reopened.taskRows()) != 0 {
		t.Fatal("CEL diagnostic missing or query returned rows")
	}
	click(t, celPreview, tr("自定义表达式"))
	if field, ok := celPreview.AccessByRole(ui.RoleTextField, tr("CEL 表达式")); !ok || field.ReadOnly || field.Value != savedCEL.Query.Expression {
		t.Fatalf("original CEL is not editable: %+v", field)
	}
	cfg, err := readTaskQueryConfig(filepath.Join(dir, "task-views.v2.json"))
	if err != nil || cfg.Views[0].State.Query != legacy.State.Query || cfg.Views[1].Query.Expression != savedCEL.Query.Expression {
		t.Fatalf("opening views changed storage: %+v %v", cfg.Views, err)
	}
}

func TestTaskConditionPickerUsesSourceFilterCapabilities(t *testing.T) {
	m := newFramework()
	m.connectionsData = []connection{{ID: "vault", Name: "Vault", SourceKind: obsidianTasks}, {ID: "repo", Name: "GitHub", SourceKind: githubIssues}}
	field := func(id string) common.WorkbenchQueryFieldInfo { return common.WorkbenchQueryFieldInfo{ID: id} }
	result := &common.WorkbenchTaskQueryResult{
		Fields: []common.WorkbenchQueryFieldInfo{field("task.status"), field("heading"), field("native.file"), field("native.section"), field("native.repo")},
		Sources: []common.WorkbenchQuerySource{
			{ID: "vault", NativeFields: []common.WorkbenchQueryFieldInfo{field("native.file"), field("native.section")}},
			{ID: "repo", NativeFields: []common.WorkbenchQueryFieldInfo{field("native.section"), field("native.repo")}},
		},
	}
	for _, tc := range []struct {
		source, id string
		want       []string
	}{
		{"全部来源", "", []string{"task.status", "heading", "native.repo"}},
		{"Vault", "vault", []string{"task.status", "heading"}},
		{"GitHub", "repo", []string{"task.status", "heading", "native.section", "native.repo"}},
	} {
		m.sourceFilter, m.sourceFilterID = tc.source, tc.id
		var got []string
		for _, field := range m.queryConditionFields(result) {
			got = append(got, field.ID)
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("source %s: got %v, want %v", tc.source, got, tc.want)
		}
	}
}
