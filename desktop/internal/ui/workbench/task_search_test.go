package workbench

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTaskQueryCombinesLabelsAndSourceProperties(t *testing.T) {
	m := newMockup()
	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"label:=customer", []int{1}},
		{"#refund -label:customer", []int{2, 0}},
		{"source:obsidian title:退款", []int{1, 0}},
		{"source:github repo:=example/payments assignee:lin milestone:refund", []int{2}},
		{"source:obsidian repo:payments", nil},
		{"title:回复 | id:#40", []int{1, 2}},
		{"has:repo", []int{2}},
		{"-has:repo", []int{1, 0}},
	} {
		m.search = tc.query
		if got := m.taskRows(); !slices.Equal(got, tc.want) {
			t.Errorf("query %q matched %v, want %v", tc.query, got, tc.want)
		}
	}
}

func TestTaskQueryReportsMalformedConditions(t *testing.T) {
	m := newMockup()
	for _, query := range []string{"unknown:x", `title:"refund`, "label:", "label:=refund |", "has:missing"} {
		m.search = query
		if _, message := m.parseSearch(); message == "" {
			t.Errorf("expected diagnostic for %q", query)
		}
	}
}

func TestTaskSearchFieldsAndLabelPicker(t *testing.T) {
	m := newMockup()
	m.navigate(tasksPage)
	m.sourceFilter = "支付发布"
	p := ui.NewTester(m.view, 1190, 730)
	click(t, p, "搜索字段")
	if texts := p.Texts(); !slices.Contains(texts, "repo:") || slices.Contains(texts, "path:") ||
		slices.Contains(texts, "新建任务") {
		t.Fatal("field guide must list the selected source's properties and skip the old New Task button")
	}
	click(t, p, "#documentation")
	if m.search != `label:="documentation"` || !p.Focused("搜索任务") ||
		!slices.Equal(m.taskRows(), []int{2}) {
		t.Fatal("clicking a label must apply the exact filter and return focus to search")
	}
	m.sourceFilter, m.sourceFilterID = "工作 vault", "vault"
	p.Frame()
	if !m.searchExpanded {
		click(t, p, "搜索字段")
	}
	for _, field := range []string{"path:", "section:", "file:", "scheduled:", "recurrence:", "repo:"} {
		if p.HasText(field) {
			t.Errorf("scoped search help offered %s", field)
		}
	}
	if !p.HasText("title:") || !p.HasText("status:") {
		t.Fatal("scoped search help lost shared fields")
	}
}

func TestObsidianSourceLinkAndTaskFields(t *testing.T) {
	if got := obsidianNoteURL("/Vaults/我的 Vault", "Work/Plan + 1.md"); got != "obsidian://open?path=%2FVaults%2F%E6%88%91%E7%9A%84%20Vault%2FWork%2FPlan%20%2B%201.md" {
		t.Fatalf("unexpected Obsidian URI: %q", got)
	}
	if obsidianNoteURL("/Vaults/Test", "../Other.md") != "" {
		t.Fatal("accepted a note outside the configured vault")
	}
	m := newMockup()
	m.connectionsData = []connection{{ID: "vault", Name: "Test vault", SourceKind: obsidianTasks}}
	task := sourceObject{ConnectionID: "vault", Kind: obsidianTasks, Title: "Check plan", State: "open",
		Locator: "Work/UniquePath.md:8", Labels: []string{"#release"}, NativeFields: map[string]string{
			"path": "Work/UniquePath.md", "recurrence": "every week", "depends_on": "one,two",
			"section": "UniqueSection", "scheduled": "2026-11-24",
		}}
	for _, input := range []string{`file:=UniquePath.md`, `-has:recurrence`, `title:check | depends_on:=two`} {
		m.search = input
		if query, problem := m.parseSearch(); query != nil || problem == "" {
			t.Fatalf("retired predicate accepted: %q %s", input, problem)
		}
	}
	for _, tc := range []struct {
		query string
		match bool
	}{
		{"uniquePath", false}, {"uniquesection", false}, {`"every week"`, false},
		{`"CHECK PLAN" status:=open label:=release source:=vault`, true},
		{`label:=#release`, true},
	} {
		m.search = tc.query
		query, problem := m.parseSearch()
		if problem != "" || m.matchesTask(task, query) != tc.match {
			t.Fatalf("search %q: expected %v, got %s", tc.query, tc.match, problem)
		}
	}
	preview := ui.NewTester(func(c *ui.Context) { m.taskProperties(c, &task) }, 680, 580)
	for _, expected := range []string{"UniquePath.md", "Work/UniquePath.md", "UniqueSection", "every week", "one,two", "2026-11-24"} {
		if !preview.HasText(expected) {
			t.Errorf("missing source detail %q", expected)
		}
	}
}

func TestSourceLogoFiltersToggleConnection(t *testing.T) {
	m := newMockup()
	m.connectionsData = []connection{
		{ID: "one", Name: "First vault", SourceKind: obsidianTasks},
		{ID: "two", Name: "Second vault", SourceKind: obsidianTasks},
	}
	p := ui.NewTester(m.sourceLogoFilters, 380, 100)
	click(t, p, "First vault")
	if m.sourceFilter != "First vault" {
		t.Fatalf("source filter after click: %q", m.sourceFilter)
	}
	click(t, p, "First vault")
	if m.sourceFilter != "全部来源" {
		t.Fatalf("source filter after repeated click: %q", m.sourceFilter)
	}
}
