package workbench

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

type searchTerm struct {
	field, value    string
	exact, excluded bool
	start, end      int
}

// Search groups are ORed. Each group contains terms that must all match.
type taskQuery [][]searchTerm

func parseTaskQuery(text string, fields, retired map[string]bool) (taskQuery, string) {
	var groups taskQuery
	var terms []searchTerm
	var token strings.Builder
	quoted, escaped := false, false
	separator, start := -1, -1
	flush := func(end int) string {
		raw := token.String()
		token.Reset()
		at, from := separator, start
		separator, start = -1, -1
		if raw == "" {
			return ""
		}
		term := searchTerm{value: raw, start: from, end: end}
		if raw[0] == '-' && len(raw) > 1 {
			term.excluded, raw = true, raw[1:]
			at--
		}
		term.value = raw
		if at >= 0 {
			term.field, term.value = strings.ToLower(raw[:at]), raw[at+1:]
			if strings.HasPrefix(term.value, "=") {
				term.exact = true
				term.value = term.value[1:]
			}
			field := term.field
			if field == "has" && term.value != "" {
				field = strings.ToLower(term.value)
			}
			if retired[field] {
				return retiredObsidianSearchMessage(field)
			}
			if !fields[field] {
				return tr("未知搜索字段：") + field
			}
		} else if strings.HasPrefix(raw, "#") {
			term.field, term.value = "label", raw[1:]
		}
		if term.value == "" {
			return tr("请输入搜索字段的值")
		}
		terms = append(terms, term)
		return ""
	}
	for index, char := range text {
		if start < 0 && !unicode.IsSpace(char) && char != '|' {
			start = index
		}
		switch {
		case escaped:
			token.WriteRune(char)
			escaped = false
		case quoted && char == '\\':
			escaped = true
		case char == '"':
			quoted = !quoted
		case !quoted && (unicode.IsSpace(char) || char == '|'):
			if problem := flush(index); problem != "" {
				return nil, problem
			}
			if char == '|' {
				if len(terms) == 0 {
					return nil, tr("请在 | 两侧填写条件")
				}
				groups, terms = append(groups, terms), nil
			}
		case !quoted && char == ':' && separator < 0:
			separator = token.Len()
			token.WriteRune(char)
		default:
			token.WriteRune(char)
		}
	}
	if quoted {
		return nil, tr("搜索条件缺少结束引号")
	}
	if problem := flush(len(text)); problem != "" {
		return nil, problem
	}
	if len(terms) > 0 {
		groups = append(groups, terms)
	} else if len(groups) > 0 {
		return nil, tr("请在 | 两侧填写条件")
	}
	return groups, ""
}

var commonSearchFields = []string{"source", "label", "status", "priority", "due", "id", "title", "assignee", "has"}

var obsidianDetailSearchKeys = []string{
	"file", "path", "section", "line", "created", "start", "scheduled", "done",
	"cancelled", "recurrence", "depends_on", "on_completion", "checkbox",
}

func retiredObsidianSearchMessage(field string) string {
	return tr("Obsidian 搜索字段已停用，请改用任务字段或自定义映射。") + " " + field
}

func legacySourceSearchFields(conn connection) []string {
	if conn.SourceKind == obsidianTasks {
		return nil
	}
	return conn.SearchFields
}

func (m *mockup) parseSearch() (taskQuery, string) {
	fields := make(map[string]bool)
	for _, field := range commonSearchFields {
		fields[field] = true
	}
	otherFields := make(map[string]bool)
	obsidianInScope := false
	for _, conn := range m.connectionsData {
		if m.matchesTaskSource(conn.ID) {
			obsidianInScope = obsidianInScope || conn.SourceKind == obsidianTasks
		}
		for _, field := range legacySourceSearchFields(conn) {
			fields[field] = true
			if m.matchesTaskSource(conn.ID) {
				otherFields[field] = true
			}
		}
	}
	retired := make(map[string]bool)
	for _, key := range obsidianDetailSearchKeys {
		// Recognize old saved conditions even when their vault is disconnected.
		retired[key] = obsidianInScope || !otherFields[key]
	}
	return parseTaskQuery(m.search, fields, retired)
}

func obsidianTaskFile(task sourceObject) string {
	if file := task.NativeFields["file"]; file != "" {
		return file
	}
	if note := task.NativeFields["path"]; note != "" {
		return path.Base(note)
	}
	return ""
}

func taskDueValue(task sourceObject) string {
	if task.DueDate != "" {
		return task.DueDate
	}
	return task.NativeFields["due"]
}

func taskPriorityValue(task sourceObject) string {
	if native := task.NativeFields["priority"]; task.Kind == obsidianTasks && native != "" {
		return native
	}
	if task.Priority != nil {
		return strconv.Itoa(*task.Priority)
	}
	return task.NativeFields["priority"]
}

func taskDisplayPriority(task sourceObject) string {
	value := taskPriorityValue(task)
	if value == "none" || value == "无优先级" {
		return ""
	}
	return value
}

var obsidianPriorityLabels = map[string]string{
	"highest": "最高", "high": "高", "medium": "中",
	"normal": "普通", "low": "低", "lowest": "最低", "none": "无优先级",
}

func taskPriorityLabel(value string) string {
	if label := obsidianPriorityLabels[value]; label != "" {
		return tr(label)
	}
	return tr(value)
}

func (m *mockup) isObsidianTask(object sourceObject) bool {
	if object.Kind == obsidianTasks {
		return true
	}
	conn := m.taskConnection(object)
	return conn != nil && conn.SourceKind == obsidianTasks
}

func (m *mockup) searchValues(object sourceObject, field string) []string {
	obsidian := m.isObsidianTask(object)
	switch field {
	case "source":
		for _, conn := range m.connectionsData {
			if conn.ID == object.ConnectionID {
				return append([]string{conn.ID, conn.Name, conn.ConnectorID}, conn.SearchAliases...)
			}
		}
	case "label":
		labels := taskLabelValues(object)
		if obsidian {
			for i, label := range labels {
				labels[i] = strings.TrimPrefix(label, "#")
			}
		}
		return labels
	case "id":
		if obsidian {
			return []string{object.ID}
		}
		return []string{object.ID, object.NativeID, displayTaskID(object)}
	case "assignee":
		return object.Assignees
	case "repo":
		if obsidian {
			return nil
		}
		if value := object.NativeFields["repository"]; value != "" {
			return []string{value}
		}
		if value := object.NativeFields["repo"]; value != "" {
			return []string{value}
		}
	case "title":
		return []string{object.Title}
	case "status":
		if obsidian && object.State != "" {
			return []string{object.State, m.taskStateLabel(object)}
		}
		return []string{object.State, object.NativeFields[field], m.taskStateLabel(object)}
	case "priority", "due":
		value := taskDueValue(object)
		if field == "priority" {
			value = taskPriorityValue(object)
		}
		if value != "" {
			return []string{value}
		}
	case "":
		values := []string{object.Title}
		values = append(values, taskLabelValues(object)...)
		values = append(values, object.Assignees...)
		if !obsidian {
			values = append(values, object.NativeID, object.Locator, m.connectionName(object.ConnectionID))
			for _, value := range object.NativeFields {
				values = append(values, value)
			}
		} else {
			for _, label := range object.Labels {
				values = append(values, strings.TrimPrefix(label, "#"))
			}
		}
		return values
	default:
		for _, conn := range m.connectionsData {
			if conn.ID == object.ConnectionID && slices.Contains(legacySourceSearchFields(conn), field) {
				if value := object.NativeFields[field]; value != "" {
					return []string{value}
				}
			}
		}
	}
	return nil
}

func (m *mockup) matchesTask(object sourceObject, query taskQuery) bool {
	if len(query) == 0 {
		return true
	}
	obsidian := m.isObsidianTask(object)
	for _, group := range query {
		if !slices.ContainsFunc(group, func(term searchTerm) bool {
			var found bool
			if term.field == "has" {
				found = len(m.searchValues(object, strings.ToLower(term.value))) > 0
			} else {
				wanted := strings.ToLower(term.value)
				if obsidian && term.field == "label" {
					wanted = strings.TrimPrefix(wanted, "#")
				}
				for _, value := range m.searchValues(object, term.field) {
					candidates := []string{strings.ToLower(value)}
					if term.field != "" || !obsidian {
						candidates = append(candidates, strings.ToLower(tr(value)))
					}
					for _, candidate := range candidates {
						if candidate == wanted || (!term.exact && strings.Contains(candidate, wanted)) {
							found = true
						}
					}
				}
			}
			return found == term.excluded
		}) {
			return true
		}
	}
	return false
}

func (m *mockup) taskSearchLabels() []string {
	labels := make(map[string]bool)
	for _, object := range m.objects {
		if m.matchesTaskSource(object.ConnectionID) {
			for _, label := range m.searchValues(object, "label") {
				labels[label] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(labels))
}

func (m *mockup) searchHelp(c *ui.Context) {
	components.Muted(c, tr("空格并且 · | 或 · - 排除 · 双引号包住短语"))
	m.searchFieldButtons(c.Key("common"), commonSearchFields)
	labels := m.taskSearchLabels()
	if len(labels) > 0 {
		ui.Row(c.Key("labels")).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
			components.Muted(c, tr("标签"))
			for _, label := range labels {
				if ui.Button(c.Key(label), "#"+label).Clicked() {
					m.appendSearch(c, "label:="+strconv.Quote(label))
				}
			}
		})
	}
	for _, conn := range m.connectionsData {
		if !m.matchesTaskSource(conn.ID) {
			continue
		}
		if fields := legacySourceSearchFields(conn); len(fields) > 0 {
			components.Heading(c.Key(conn.ID), tr(conn.Name))
			m.searchFieldButtons(c.Key(conn.ID+"-fields"), fields)
		}
	}
}

func (m *mockup) searchFieldButtons(c *ui.Context, fields []string) {
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		for _, field := range fields {
			if ui.Button(c.Key(field), field+":").Clicked() {
				m.appendSearch(c, field+":")
			}
		}
	})
}

func (m *mockup) appendSearch(c *ui.Context, term string) {
	m.search = strings.TrimSpace(m.search + " " + term)
	if m.compactTaskList() {
		m.searchExpanded = false
	}
	m.keyboard.focusSearch = true
	c.Invalidate()
}

// Source filters add to the same query as the text field, so they can be saved
// and combined with labels without maintaining a second filter model.
func (m *mockup) sourceQuickFilters(c *ui.Context) {
	for _, conn := range m.connectionsData {
		fields := legacySourceSearchFields(conn)
		if m.sourceFilter == "全部来源" || !m.matchesTaskSource(conn.ID) || len(fields) == 0 {
			continue
		}
		ui.Row(c.Key("quick-filters-" + conn.ID)).FillWidth().Wrap().Gap(8).Children(func() {
			for _, field := range fields[:min(2, len(fields))] {
				values := make(map[string]bool)
				for _, object := range m.objects {
					if object.ConnectionID == conn.ID {
						for _, value := range m.searchValues(object, field) {
							values[value] = true
						}
					}
				}
				if len(values) == 0 {
					continue
				}
				title := tr(searchFieldTitle(field))
				options := append([]string{title}, slices.Sorted(maps.Keys(values))...)
				selected := title
				if ui.Select(c.Key(field), &selected, options).Width(150).Changed() && selected != title {
					m.appendSearch(c, field+":="+strconv.Quote(selected))
				}
			}
		})
		return
	}
}

func searchFieldTitle(field string) string {
	if title := map[string]string{"file": "文件名", "line": "行号", "created": "创建日期", "cancelled": "取消日期", "recurrence": "重复规则", "depends_on": "依赖任务", "on_completion": "完成后操作", "priority": "优先级", "due": "截止日", "path": "路径", "section": "章节", "repo": "仓库", "assignee": "负责人", "milestone": "里程碑", "state_reason": "关闭原因", "start": "开始日期", "scheduled": "计划日期", "done": "完成日期"}[field]; title != "" {
		return title
	}
	return field
}
