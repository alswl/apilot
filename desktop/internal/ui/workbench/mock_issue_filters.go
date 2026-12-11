package workbench

import (
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
)

type mockIssueFacet int

const (
	mockIssueLabel mockIssueFacet = iota
	mockIssueAssignee
	mockIssueFacetCount
)

type mockIssueFilters [mockIssueFacetCount]string

func (m *mockup) enableMockIssueList() {
	m.mockIssueList = true
	m.statusFilter = "未完成"
}

func (m *mockup) mockIssueFacetValues(task sourceObject, facet mockIssueFacet) []string {
	if facet == mockIssueLabel {
		return m.searchValues(task, "label")
	}
	return m.searchValues(task, "assignee")
}

func (m *mockup) matchesMockIssueFilters(task sourceObject) bool {
	for facet, value := range m.mockIssueFilters {
		if value != "" && !slices.Contains(m.mockIssueFacetValues(task, mockIssueFacet(facet)), value) {
			return false
		}
	}
	return true
}

func (m *mockup) mockIssueFilterMenu(menu *ui.Menu, facet mockIssueFacet) {
	current := m.mockIssueFilters[facet]
	if menu.Item(tr("任意值")).Checked(current == "").Chosen() {
		m.mockIssueFilters[facet] = ""
	}
	options := map[string]bool{}
	for _, task := range m.objects {
		for _, value := range m.mockIssueFacetValues(task, facet) {
			if value != "" {
				options[value] = true
			}
		}
	}
	for _, value := range slices.Sorted(maps.Keys(options)) {
		if menu.Item(value).Checked(current == value).Chosen() {
			m.mockIssueFilters[facet] = value
		}
	}
}

func (m *mockup) mockIssueFilterLabel(facet mockIssueFacet, title string) string {
	if value := m.mockIssueFilters[facet]; value != "" {
		return title + " · " + value
	}
	return title
}

func (m *mockup) clearMockIssueFilters() {
	m.mockIssueFilters = mockIssueFilters{}
	m.search, m.statusFilter, m.sourceFilter, m.sourceFilterID = "", "全部状态", "全部来源", ""
}
