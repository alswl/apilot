package workbench

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/egoist/mygo/ui"
)

func TestTaskListFilterLifecycle(t *testing.T) {
	previous := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previous) })
	dir := t.TempDir()
	m := openLocationTestWorkspace(dir).model
	m.live = services.NewRemote("")
	connection := common.WorkbenchSnapshot{WorkbenchConnection: common.WorkbenchConnection{ID: "local", Name: "Fixture", Kind: common.WorkbenchLocal}}
	objects := []sourceObject{
		{ID: "A", ConnectionID: "local", Kind: common.WorkbenchLocal, Title: "rollout notes", State: "open", Labels: []string{"release"}},
		{ID: "B", ConnectionID: "local", Kind: common.WorkbenchLocal, Title: "rollout guide", State: "open", Labels: []string{"docs"}},
		{ID: "C", ConnectionID: "local", Kind: common.WorkbenchLocal, Title: "rollout check", State: "in_progress", Labels: []string{"release"}},
		{ID: "D", ConnectionID: "local", Kind: common.WorkbenchLocal, Title: "cleanup", State: "open", Labels: []string{"release"}},
	}
	m.applyLive([]common.WorkbenchSnapshot{connection}, objects)
	beta := savedTaskView{ID: "beta", Name: "Beta", State: defaultTaskViewState("")}
	beta.State.Query = "cleanup"
	if err := m.saveNamedTaskView(beta); err != nil {
		t.Fatal(err)
	}

	p := ui.NewTester(m.view, 1190, 730)
	assertIDs := func(want ...string) {
		t.Helper()
		var got []string
		for _, row := range m.taskRows() {
			got = append(got, m.objects[row].ID)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("query %q state %q matched %v, want %v", m.search, m.statusFilter, got, want)
		}
	}
	assertButton := func(label string) {
		t.Helper()
		if _, ok := p.AccessByRole(ui.RoleButton, label); !ok {
			t.Fatalf("missing accessible button %q", label)
		}
	}
	assertIDs("A", "B", "C", "D")
	click(t, p, "Search tasks")
	p.Type("rollout")
	assertIDs("A", "B", "C")
	click(t, p, "Add filter", "Status", "Select status To do")
	assertIDs("A", "B")
	click(t, p, "Add filter", "Labels", "Search labels")
	p.Type("release")
	click(t, p, "release")
	assertIDs("A")
	click(t, p, "Add filter", "Labels", "docs")
	assertIDs()
	if !p.HasText("No matching tasks") || !p.HasText("Unsaved changes") {
		t.Fatal("zero results and the draft state must remain visible")
	}
	for _, button := range []string{"Keyword: rollout", "Status: To do", "Label: release", "Label: docs", "Clear filters", "Discard filter changes", "Save as view"} {
		assertButton(button)
	}
	click(t, p, "Remove filter Label: docs")
	assertIDs("A")
	click(t, p, "Remove filter Status: To do")
	assertIDs("A", "C")
	click(t, p, "Add filter", "Status", "Select status To do")
	click(t, p, "Save as view")
	p.Type("Alpha")
	click(t, p, "Save")
	alpha := m.taskView
	if alpha == "" || m.currentSavedView().Name != "Alpha" || m.taskFiltersChanged() {
		t.Fatal("save as did not establish the new baseline")
	}

	m.taskColumnsHidden["due"] = true
	p.Frame()
	click(t, p, "Remove filter Status: To do")
	assertIDs("A", "C")
	click(t, p, "Beta")
	assertIDs("D")
	click(t, p, "Alpha")
	assertIDs("A", "C")
	click(t, p, "Discard filter changes")
	assertIDs("A")
	if !m.taskColumnsHidden["due"] || m.taskFiltersChanged() || !p.HasText("Unsaved changes") {
		t.Fatal("discard must preserve the independent Fields draft")
	}

	click(t, p, "Remove filter Status: To do")
	config := m.customQuery.path
	m.customQuery.path = filepath.Join(dir, "missing", "task-views.v2.json")
	click(t, p, "Update view")
	if !m.taskFiltersChanged() || !p.HasText("Could not save view") || m.currentSavedView().State.Status != "待处理" {
		t.Fatal("failed save did not retain the draft and saved baseline")
	}
	m.customQuery.path = config
	click(t, p, "Update view", "Beta", "Alpha")
	assertIDs("A", "C")
	reopened := openLocationTestWorkspace(dir).model
	if reopened.taskView != alpha || reopened.search != m.search || reopened.statusFilter != "全部状态" || reopened.taskFiltersChanged() {
		t.Fatalf("reopen did not restore the saved filter state: %+v", reopened.viewState())
	}
	click(t, p, "Fixture")
	click(t, p, "Clear filters")
	assertIDs("A", "B", "C", "D")
	if m.sourceFilterID != "local" {
		t.Fatal("clear filters changed the independent source scope")
	}
	p.SetSize(680, 580)
	click(t, p, "Add filter")
	p.Key(0, ui.KeyEscape)
	if m.listFilterPicker.open || !p.Focused("Add filter") {
		t.Fatal("Escape must close the filter picker and restore its trigger focus")
	}
}

func TestTaskListFiltersPreserveAdvancedSearch(t *testing.T) {
	m := openLocationTestWorkspace(t.TempDir()).model
	m.search = `  "rollout notes"  label:="a \"quote\""  source:local   "尾部"  `
	terms, opaque := m.editableTaskSearch()
	if opaque || len(terms) != 4 {
		t.Fatalf("expected editable conditions, got %+v", terms)
	}
	m.replaceTaskSearchTerm(terms[1], "")
	if query, problem := m.parseSearch(); problem != "" || !reflect.DeepEqual([]string{query[0][0].value, query[0][1].value, query[0][2].value}, []string{"rollout notes", "local", "尾部"}) {
		t.Fatalf("removing the quoted label altered a neighboring term: %q (%s)", m.search, problem)
	}
	m.clearListFilters()
	if m.search != "source:local" {
		t.Fatalf("clear altered the independent source term: %q", m.search)
	}
	for _, opaque := range []string{`a | label:="release"`, `a -label:="release"`, `path:"old/file.md"`, `"unfinished`} {
		m.search = opaque
		if _, blocked := m.editableTaskSearch(); !blocked {
			t.Fatalf("advanced search can be structurally edited: %q", opaque)
		}
		m.clearListFilters()
		if m.search != opaque {
			t.Fatalf("advanced search changed: %q", m.search)
		}
	}
}
