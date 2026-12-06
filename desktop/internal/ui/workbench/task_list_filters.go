package workbench

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

type taskListFilterPicker struct {
	open                                    bool
	anchor, field, valueSearch, returnFocus string
}

func (m *mockup) listFilterControlsEnabled() bool {
	return m.customQuery.path != "" && !m.taskBoard
}

func (m *mockup) editableTaskSearch() (terms []searchTerm, opaque bool) {
	groups, problem := m.parseSearch()
	if problem != "" || len(groups) > 1 {
		return nil, true
	}
	if len(groups) == 0 {
		return nil, false
	}
	terms = groups[0]
	if slices.ContainsFunc(terms, func(term searchTerm) bool { return term.excluded }) {
		return nil, true
	}
	return terms, false
}

func (m *mockup) replaceTaskSearchTerm(term searchTerm, replacement string) {
	m.search = strings.TrimSpace(m.search[:term.start] + replacement + m.search[term.end:])
}

func (m *mockup) clearListFilters() {
	terms, _ := m.editableTaskSearch()
	changed := false
	for i := len(terms) - 1; i >= 0; i-- {
		term := terms[i]
		if term.field == "" || term.field == "label" {
			m.search = m.search[:term.start] + m.search[term.end:]
			changed = true
		}
	}
	if changed {
		m.search = strings.TrimSpace(m.search)
	}
	m.statusFilter = "全部状态"
}

func (m *mockup) showListEmptyFilterReset() bool {
	return m.listFilterControlsEnabled() &&
		(m.live == nil || (m.liveLoaded && !m.liveError)) &&
		(m.search != "" || m.hasTaskStatusFilter() || m.sourceFilter != "全部来源" || m.taskWatchOnly) &&
		len(m.taskRows()) == 0
}

// Empty results offer a full reset alongside the condition row's local clear.
func (m *mockup) taskListClearAllFilters(c *ui.Context) {
	if ui.Button(c, tr("清除全部筛选")).Clicked() {
		m.search, m.statusFilter = "", "全部状态"
		m.sourceFilter, m.sourceFilterID, m.taskWatchOnly = "全部来源", "", false
		m.restoreTaskFocus, m.keyboard.focusSearch = false, true
	}
}

func (m *mockup) listFilterAnchor(c *ui.Context, key, label, field string, term searchTerm, terms []searchTerm, opaque bool) {
	picker := &m.listFilterPicker
	button := ui.Button(c, label).MaxWidth(260)
	if picker.returnFocus == key {
		button.Focus()
		picker.returnFocus = ""
	}
	if button.Clicked() {
		*picker = taskListFilterPicker{open: true, anchor: key, field: field}
	}
	if !picker.open || picker.anchor != key {
		return
	}
	m.taskControlsPopover(c.Key("values"), button, &picker.open, func() {
		switch picker.field {
		case "":
			if ui.Button(c.Key("status"), tr("状态")).Clicked() {
				picker.field = "status"
			}
			if ui.Button(c.Key("label"), tr("标签")).Disabled(opaque).Clicked() {
				picker.field = "label"
			}
		case "status":
			for _, status := range m.taskStatusOptions()[1:] {
				if ui.Button(c.Key(status), tr(status)).Label(fmt.Sprintf(tr("选择状态 %s"), tr(status))).Clicked() {
					m.statusFilter = status
					picker.open = false
				}
			}
		case "label":
			query := ui.TextInput(c.Key("label-search"), &picker.valueSearch).Label(tr("搜索标签")).Placeholder(tr("搜索标签"))
			if query.Focused() {
				m.keyboard.editingText = true
			}
			shown := false
			for _, label := range m.taskSearchLabels() {
				if !strings.Contains(strings.ToLower(label), strings.ToLower(picker.valueSearch)) {
					continue
				}
				shown = true
				present := slices.ContainsFunc(terms, func(other searchTerm) bool {
					return other.field == "label" && other.exact && strings.EqualFold(other.value, label)
				})
				if ui.Button(c.Key(label), label).Disabled(present).Clicked() {
					token := "label:=" + strconv.Quote(label)
					if field == "label" {
						m.replaceTaskSearchTerm(term, token)
					} else {
						m.search = strings.TrimSpace(m.search + " " + token)
					}
					picker.open = false
				}
			}
			if !shown {
				components.Muted(c.Key("empty"), tr("无匹配标签"))
			}
		}
	})
	if !picker.open {
		picker.returnFocus = key
	}
}

type taskListCondition struct {
	key, label, field string
	term              searchTerm
}

func (m *mockup) listFilterConditions(c *ui.Context, terms []searchTerm, opaque bool) {
	var conditions []taskListCondition
	if m.hasTaskStatusFilter() {
		conditions = append(conditions, taskListCondition{key: "status", label: fmt.Sprintf(tr("状态：%s"), tr(m.statusFilter)), field: "status"})
	}
	if opaque && strings.TrimSpace(m.search) != "" {
		conditions = append(conditions, taskListCondition{key: "advanced", label: fmt.Sprintf(tr("高级查询：%s"), m.search), field: "advanced"})
	}
	for i, term := range terms {
		condition := taskListCondition{key: strconv.Itoa(i), field: term.field, term: term}
		switch term.field {
		case "":
			condition.label = fmt.Sprintf(tr("关键词：%s"), term.value)
		case "label":
			condition.label = fmt.Sprintf(tr("标签：%s"), term.value)
			if !term.exact {
				condition.field = "label-text"
				condition.label = fmt.Sprintf(tr("标签包含 %s"), term.value)
			}
		default:
			condition.field = "advanced"
			condition.label = fmt.Sprintf(tr("高级查询：%s"), m.search[term.start:term.end])
		}
		conditions = append(conditions, condition)
	}
	if len(conditions) == 0 {
		return
	}
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		for i, condition := range conditions {
			ui.Row(c.Key(condition.key)).Gap(2).AlignItems(ui.Center).Children(func() {
				switch condition.field {
				case "status", "label":
					m.listFilterAnchor(c.Key("edit"), condition.key, condition.label, condition.field, condition.term, terms, opaque)
				default:
					button := ui.Button(c.Key("edit"), condition.label).MaxWidth(260).Tooltip(condition.label)
					if m.listFilterPicker.returnFocus == condition.key {
						button.Focus()
						m.listFilterPicker.returnFocus = ""
					}
					if button.Clicked() {
						m.keyboard.focusSearch = true
					}
				}
				if condition.field == "advanced" {
					return
				}
				if components.IconButton(c.Key("remove"), "xmark", fmt.Sprintf(tr("移除筛选条件 %s"), condition.label), false).Clicked() {
					if condition.field == "status" {
						m.statusFilter = "全部状态"
					} else {
						m.replaceTaskSearchTerm(condition.term, "")
					}
					m.listFilterPicker.returnFocus = "add"
					switch {
					case i+1 < len(conditions):
						m.listFilterPicker.returnFocus = conditions[i+1].key
						if condition.field != "status" {
							m.listFilterPicker.returnFocus = condition.key
						}
					case i > 0:
						m.listFilterPicker.returnFocus = conditions[i-1].key
					}
				}
			})
		}
		if slices.ContainsFunc(conditions, func(condition taskListCondition) bool { return condition.field != "advanced" }) &&
			ui.Button(c.Key("clear"), tr("清除筛选")).Clicked() {
			m.clearListFilters()
			m.listFilterPicker.returnFocus = "add"
		}
	})
}

func (m *mockup) savedTaskQuery() *taskQueryView {
	if saved := m.currentSavedView(); saved != nil {
		return saved.Query
	}
	return nil
}

// Filter changes exclude presentation edits, which must survive a discard.
func taskFilterQuery(view *taskQueryView) taskQueryView {
	if view == nil {
		return taskQueryView{}
	}
	return taskQueryView{
		SyntaxMode: view.SyntaxMode, QuerySyntax: view.QuerySyntax, Keyword: view.Keyword,
		Expression: view.Expression, ChipBase: view.ChipBase, Chips: view.Chips,
		StableSourceID: view.StableSourceID, IssueRepository: view.IssueRepository, IssueNumber: view.IssueNumber,
	}
}

func (m *mockup) taskFiltersChanged() bool {
	baseline := m.taskViewBaseline()
	return m.search != baseline.Query || m.statusFilter != baseline.Status ||
		!reflect.DeepEqual(taskFilterQuery(m.taskQueryDraft()), taskFilterQuery(m.savedTaskQuery()))
}

func (m *mockup) discardTaskFilters() {
	baseline := m.taskViewBaseline()
	m.search, m.statusFilter = baseline.Query, baseline.Status
	draft, saved := m.taskQueryDraft(), m.savedTaskQuery()
	delete(m.customQuery.drafts, m.taskView)
	if draft != nil && draft.Engine == "cel" && saved != nil && saved.Engine == "cel" {
		restored := *saved
		restored.List, restored.Board, restored.Widths = draft.List, draft.Board, draft.Widths
		m.changeTaskQuery(restored)
	}
	m.customQuery.slice, m.customQuery.page = nil, 0
	m.invalidateTaskQuery()
	m.restoreTaskFocus, m.keyboard.focusSearch = false, true
}

func (m *mockup) taskFilterDraftActions(c *ui.Context) {
	if !m.listFilterControlsEnabled() || (!m.taskFiltersChanged() && !m.taskViewChanged() && !m.customQueryChanged()) {
		return
	}
	ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		components.StatusLabel(c.Key("dirty"), components.Status{Text: tr("未保存的更改"), Icon: "circle.fill", Color: c.Theme().Warning})
		if m.taskFiltersChanged() && ui.Button(c.Key("discard"), tr("放弃筛选更改")).Clicked() {
			m.discardTaskFilters()
		}
	})
}
