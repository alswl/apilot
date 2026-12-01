package workbench

import (
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

type connectorTaskDetailState struct {
	version            string
	connectionVersion  int64
	scopeID            string
	mappingRevision    int64
	segment            string
	loading, loaded    bool
	problem, retryPage string
	page               common.WorkbenchTaskDetail
	cursors            map[string]bool
}

func (m *mockup) loadConnectorTaskSegment(taskID string, state *connectorTaskDetailState, page string) {
	if state.loading || m.taskSourceUnconfirmed() {
		return
	}
	state.loading = true
	input := map[string]string{"id": taskID, "segment": state.segment}
	if state.scopeID != "" {
		input["scope_id"] = state.scopeID
	}
	if page != "" {
		input["page"] = page
	}
	connectorUIRequest(m, "workbench.task.detail", input, func(value common.WorkbenchTaskDetail, err error) {
		m.finishConnectorTaskSegment(taskID, state, page, value, err)
	})
}

func (m *mockup) finishConnectorTaskSegment(taskID string, state *connectorTaskDetailState, cursor string, value common.WorkbenchTaskDetail, err error) {
	detail := m.taskDetails[taskID]
	if m.taskSourceUnconfirmed() || detail == nil || detail.connectorDetail != state && detail.connectorHeader != state && detail.sourceSegments[state.segment] != state {
		return
	}
	state.loading, state.loaded = false, true
	state.problem, state.retryPage = "", ""
	if detail.sourceRetry && detail.connectorDetail == state {
		detail.sourceRetry = false
		if err == nil {
			detail.sourceDenied = false
		}
	}
	if err != nil {
		problem := common.ProtocolError(err)
		state.problem = problem.Message
		switch problem.Code {
		case "FORBIDDEN", "UNAUTHORIZED", "NOT_FOUND":
			detail.sourceDenied = true
			detail.sourceTransportRetry = nil
			detail.connectorDetail, detail.connectorHeader, detail.sourceSegments = nil, nil, nil
		case "IPC_TIMEOUT", "IPC_UNAVAILABLE":
			if cursor != "" {
				detail.sourceTransportRetry = state
				if state.keepContinuation(cursor) {
					return
				}
			}
		case "SOURCE_UNAVAILABLE", "RATE_LIMITED":
			if state.keepContinuation(cursor) {
				return
			}
		}
		state.page, state.cursors = common.WorkbenchTaskDetail{}, nil
		return
	}
	if cursor == "" {
		state.cursors = make(map[string]bool)
	} else {
		if state.cursors == nil {
			state.cursors = make(map[string]bool)
		}
		state.cursors[cursor] = true
		if state.page.Version != value.Version || state.cursors[value.NextPage] {
			state.page, state.cursors = common.WorkbenchTaskDetail{}, nil
			state.problem = tr("来源详情已变化，请重试")
			return
		}
		value = mergeTaskDetailPages(state.page, value)
	}
	state.page = value
	if detail.sourceTransportRetry == state {
		detail.sourceTransportRetry = nil
	}
}

func (state *connectorTaskDetailState) keepContinuation(cursor string) bool {
	if cursor == "" || state.page.Version == "" || state.page.NextPage != cursor {
		return false
	}
	state.retryPage = cursor
	return true
}

func mergeTaskDetailPages(first, next common.WorkbenchTaskDetail) common.WorkbenchTaskDetail {
	fields := maps.Clone(first.Fields)
	if fields == nil && len(next.Fields) != 0 {
		fields = make(map[string]protocol.FieldValue)
	}
	maps.Copy(fields, next.Fields)
	next.Fields = fields
	items := slices.Clone(first.Items)
	for _, item := range next.Items {
		if index := slices.IndexFunc(items, func(previous protocol.DetailItem) bool { return previous.ID == item.ID }); index >= 0 {
			items[index] = item
		} else {
			items = append(items, item)
		}
	}
	next.Items = items
	if first.Cached && (!next.Cached || first.CapturedAt.Before(next.CapturedAt)) {
		next.Cached, next.CapturedAt = true, first.CapturedAt
	}
	return next
}

func detailValue(field protocol.FieldValue) string {
	if len(field.Value) == 0 || string(field.Value) == "null" {
		return "—"
	}
	var text string
	if json.Unmarshal(field.Value, &text) == nil {
		return text
	}
	if field.Type == protocol.FieldOption || field.Type == protocol.FieldAccount {
		var option protocol.Option
		if json.Unmarshal(field.Value, &option) == nil && option.ID != "" {
			return optionCaption(option)
		}
	}
	if field.Type == protocol.FieldAccounts || field.Type == protocol.FieldOptions {
		var options []protocol.Option
		if json.Unmarshal(field.Value, &options) == nil {
			values := make([]string, 0, len(options))
			for _, option := range options {
				values = append(values, optionCaption(option))
			}
			return strings.Join(values, ", ")
		}
	}
	return string(field.Value)
}

func optionCaption(option protocol.Option) string {
	if option.Label != "" {
		return option.Label
	}
	return option.ID
}

func (m *mockup) connectorTaskHeader(c *ui.Context, task *sourceObject, showScope bool) {
	if m.live == nil || m.taskSourceUnconfirmed() || !m.isManagedConnector(task.Kind) || m.taskDetailUI(task.ID).sourceDenied {
		return
	}
	state := m.taskHeaderState(task)
	if !state.loading && !state.loaded {
		m.loadConnectorTaskSegment(task.ID, state, "")
	}
	if state.loading {
		components.StatusLabel(c.Key("loading"), components.Status{Text: tr("正在读取关键来源字段"), Loading: true, Color: c.Theme().TextMuted})
	}
	if len(state.page.TopFields) > 0 {
		fields := make([]components.Property, 0, len(state.page.TopFields)+1)
		if showScope {
			label := m.connectionName(task.ConnectionID)
			if scope := m.connectorTaskScope(task.ConnectionID); scope != nil {
				label = scope.Label
				if kind := scopeTypeLabel(scope.ScopeType); kind != "" {
					label += " · " + kind
				}
			}
			fields = append(fields, components.Property{ID: "connection-scope", Title: tr("同步范围"), Value: label})
		}
		for _, field := range state.page.TopFields {
			fields = append(fields, components.Property{ID: "top/" + field.ID, Title: field.Title, Value: sourceFieldText(field.Value)})
		}
		components.PropertyGrid(c.Key("top-fields"), fields, 2)
	}
	if state.page.Cached {
		components.Muted(c.Key("cached"), tr("已缓存")+" · "+state.page.CapturedAt.Local().Format(time.DateTime))
	}
	if state.problem != "" {
		components.Muted(c.Key("error"), tr("无法读取关键来源字段")+" · "+state.problem)
		if ui.Button(c.Key("retry"), tr("重试")).Clicked() {
			m.loadConnectorTaskSegment(task.ID, state, "")
		}
	}
}

func (m *mockup) taskHeaderState(task *sourceObject) *connectorTaskDetailState {
	detail := m.taskDetailUI(task.ID)
	state := detail.connectorHeader
	revision := m.connectorMappingRevision(task.ConnectionID)
	if state == nil || state.version != task.TargetVersion || state.scopeID != task.ConnectionID ||
		state.connectionVersion != task.ConnectionVersion || state.mappingRevision != revision {
		state = &connectorTaskDetailState{version: task.TargetVersion, scopeID: task.ConnectionID,
			connectionVersion: task.ConnectionVersion, mappingRevision: revision, segment: "top_fields"}
		detail.connectorHeader = state
	}
	return state
}

func (m *mockup) connectorTaskScope(scopeID string) *common.WorkbenchConnectorScopeOverview {
	for _, parent := range m.connectorParents {
		for i := range parent.Scopes {
			if parent.Scopes[i].ScopeID == scopeID {
				return &parent.Scopes[i]
			}
		}
	}
	return nil
}

func (m *mockup) connectorMappingRevision(scopeID string) int64 {
	if scope := m.connectorTaskScope(scopeID); scope != nil {
		return scope.MappingRevision
	}
	return 0
}

func (m *mockup) managedTaskDetail(c *ui.Context, task *sourceObject, detail *taskDetailUI) {
	state := m.taskDescriptionState(task, detail)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		m.sourceSegmentFeedback(c, task.ID, state)
		if state.loaded && state.problem == "" {
			sourceURLButton(c.Key("open"), tr("打开原任务"), task.Locator)
		}
		for _, item := range state.page.Items {
			if item.Text != nil {
				components.Body(c.Key(item.ID), sourceFieldText(protocol.FieldValue{Value: item.Text.Content}))
			}
		}
		m.sourceSegmentMore(c, task.ID, state)
	})
}

func (m *mockup) taskDescriptionState(task *sourceObject, detail *taskDetailUI) *connectorTaskDetailState {
	state := detail.connectorDetail
	mappingRevision := m.connectorMappingRevision(task.ConnectionID)
	if state == nil || state.version != task.TargetVersion || state.mappingRevision != mappingRevision ||
		state.connectionVersion != task.ConnectionVersion || state.scopeID != "" && state.scopeID != task.ConnectionID {
		state = m.newSourceSegment(task, "description")
		detail.connectorDetail = state
	}
	return state
}

func (m *mockup) newSourceSegment(task *sourceObject, segment string) *connectorTaskDetailState {
	return &connectorTaskDetailState{
		version: task.TargetVersion, scopeID: task.ConnectionID, segment: segment,
		connectionVersion: task.ConnectionVersion, mappingRevision: m.connectorMappingRevision(task.ConnectionID),
	}
}

func (m *mockup) sourceSegmentFeedback(c *ui.Context, taskID string, state *connectorTaskDetailState) {
	if !state.loaded && !state.loading {
		m.loadConnectorTaskSegment(taskID, state, "")
	}
	if state.loading {
		components.Muted(c.Key("loading"), tr("正在读取来源详情"))
	}
	if state.problem != "" {
		components.Muted(c.Key("error"), tr("来源详情不可用")+" · "+state.problem)
		if ui.Button(c.Key("retry"), tr("重试")).Disabled(state.loading).Clicked() {
			m.loadConnectorTaskSegment(taskID, state, state.retryPage)
		}
	}
	if state.retryPage != "" {
		components.Muted(c.Key("earlier"), tr("暂时显示之前读取的页面"))
	}
	if state.page.Cached {
		components.Muted(c.Key("cached"), tr("已缓存")+" · "+state.page.CapturedAt.Local().Format(time.DateTime))
	}
	if state.loaded && !state.loading && state.problem == "" && len(state.page.Items) == 0 && len(state.page.Fields) == 0 {
		components.Muted(c.Key("empty"), tr("暂无来源详情"))
	}
}

func (m *mockup) sourceSegmentMore(c *ui.Context, taskID string, state *connectorTaskDetailState) {
	if state.retryPage == "" && state.page.NextPage != "" && ui.Button(c.Key("more"), tr("加载更多")).Disabled(state.loading).Clicked() {
		m.loadConnectorTaskSegment(taskID, state, state.page.NextPage)
	}
}

func (m *mockup) sourceInformationToggle(c *ui.Context, task *sourceObject) {
	if m.live == nil || task.Kind == common.WorkbenchLocal {
		return
	}
	detail := m.taskDetailUI(task.ID)
	label := tr("来源信息")
	if detail.sourceOpen {
		label = tr("收起来源信息")
	}
	if ui.Button(c, label).Clicked() {
		detail.toggleSourceInformation(m.isManagedConnector(task.Kind))
	}
}

func (detail *taskDetailUI) toggleSourceInformation(managed bool) {
	detail.sourceOpen = !detail.sourceOpen
	if !detail.sourceOpen {
		return
	}
	if detail.sourceOpened && managed {
		detail.sourceSection = ""
		for _, state := range detail.sourceSegments {
			state.revalidate()
		}
		for _, state := range []*connectorTaskDetailState{detail.connectorDetail, detail.connectorHeader} {
			if state != nil {
				state.revalidate()
			}
		}
	}
	detail.sourceOpened = true
}

func (state *connectorTaskDetailState) revalidate() {
	// Keep ownership of any in-flight denial. An in-flight continuation cannot
	// merge with the cleared first page.
	state.page, state.cursors = common.WorkbenchTaskDetail{}, nil
	state.loaded, state.problem, state.retryPage = false, "", ""
}

func (m *mockup) sourceInformation(c *ui.Context, task *sourceObject) {
	detail := m.taskDetailUI(task.ID)
	if !detail.sourceOpen || m.taskSourceUnconfirmed() {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if m.isManagedConnector(task.Kind) {
			m.managedSourceInformation(c, task, detail)
			return
		}
		sourceOriginalStatus(c.Key("status"), task)
		if task.Mode == "mock" && task.Locator != "" {
			components.PropertyRow(c.Key("locator"), tr("来源位置"), task.Locator)
		}
		for _, id := range sortedConnectorKeys(task.NativeFields) {
			value := task.NativeFields[id]
			if task.Kind == common.WorkbenchObsidianTasks && id == "checkbox" && value == " " {
				value = ""
			}
			sourceField(c.Key("field/"+id), id, protocol.Value(protocol.FieldText, value))
		}
	})
}

func sourceOriginalStatus(c *ui.Context, task *sourceObject) {
	var status string
	if task.Kind == common.WorkbenchObsidianTasks {
		mark, present := task.NativeFields["checkbox"]
		if present {
			status = "[" + mark + "]"
			if mark == " " {
				status += " · " + tr("未勾选")
			}
		}
	} else {
		status = task.NativeFields["state_label"]
		if status == "" {
			status = task.NativeFields["state"]
		}
	}
	if status != "" {
		components.PropertyRow(c, tr("原始状态"), status)
	}
}

func (m *mockup) managedSourceInformation(c *ui.Context, task *sourceObject, detail *taskDetailUI) {
	if detail.sourceSection == "" {
		detail.sourceSection = "来源字段"
	}
	sections := map[string]string{"来源字段": "fields"}
	if task.Kind != managedGitHub {
		sections["来源评论"], sections["附件"], sections["链接"], sections["历史"] = "comments", "attachments", "links", "history"
	}
	ui.Row(c.Key("controls")).FillWidth().Wrap().Gap(8).Children(func() {
		if len(sections) > 1 {
			usageChoice(c.Key("section"), &detail.sourceSection, sections, "来源字段", 130)
		}
		if ui.Button(c.Key("mapping"), tr("字段映射")).Clicked() {
			m.openConnectorMapping(task.ConnectionID, task.ID)
		}
	})
	segment := sections[detail.sourceSection]
	state := detail.sourceSegments[segment]
	if state == nil {
		if detail.sourceSegments == nil {
			detail.sourceSegments = make(map[string]*connectorTaskDetailState)
		}
		state = m.newSourceSegment(task, segment)
		detail.sourceSegments[segment] = state
	}
	m.sourceSegmentFeedback(c, task.ID, state)
	fields := state.page.Fields
	if state.page.Version != "" && !state.page.Cached {
		sourceOriginalStatus(c.Key("status"), task)
	}
	if segment == "fields" && state.page.Version != "" && !state.page.Cached && state.page.NextPage == "" {
		// The synchronized snapshot can contain fields outside the connector's detail inventory.
		if nativeVersion := task.NativeFields["source_version"]; nativeVersion == state.page.Version {
			fields = make(map[string]protocol.FieldValue)
			for key, raw := range task.NativeFields {
				if id, ok := strings.CutPrefix(key, "native."); ok {
					var value protocol.FieldValue
					if json.Unmarshal([]byte(raw), &value) == nil && value.Type != "" {
						fields[id] = value
					}
				}
			}
			maps.Copy(fields, state.page.Fields)
		}
	}
	for _, id := range sortedConnectorKeys(fields) {
		sourceField(c.Key("field/"+id), id, fields[id])
	}
	for _, item := range state.page.Items {
		ui.Column(c.Key("item/" + item.ID)).FillWidth().Gap(4).Children(func() {
			if !sourceURLButton(c.Key("link"), item.Label, item.URL) {
				components.Muted(c.Key("label"), item.Label)
			}
			if item.Text != nil {
				components.Body(c.Key("text"), sourceFieldText(protocol.FieldValue{Value: item.Text.Content}))
			}
		})
	}
	m.sourceSegmentMore(c, task.ID, state)
}

func sourceFieldText(field protocol.FieldValue) string {
	raw := strings.TrimSpace(string(field.Value))
	if raw == "" || raw == "null" {
		return tr("缺失")
	}
	text := detailValue(field)
	if text == "" || raw == "[]" {
		return tr("空值")
	}
	return text
}

func sourceField(c *ui.Context, id string, field protocol.FieldValue) {
	text := sourceFieldText(field)
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		components.PropertyRow(c.Key("value"), fieldCaption(id), text)
		sourceURLButton(c.Key("link"), tr("打开链接"), text)
	})
}

func sourceURLButton(c *ui.Context, label, raw string) bool {
	target, err := url.Parse(raw)
	if err != nil || target.Scheme != "https" || target.Hostname() == "" || target.User != nil {
		return false
	}
	if label == "" {
		label = raw
	}
	name := label
	if label != raw {
		name += " · " + raw
	}
	if ui.Button(c, label).Label(name).Tooltip(raw).Clicked() {
		c.OpenURL(raw)
	}
	return true
}
