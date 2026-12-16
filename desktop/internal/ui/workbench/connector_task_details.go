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
	segment, kind      string
	loading, loaded    bool
	problem, retryPage string
	page               common.WorkbenchTaskDetail
	cursors            map[string]bool
}

func (m *mockup) loadConnectorTaskSegment(taskID string, state *connectorTaskDetailState, page string) {
	if state.loading || m.taskSourceUnconfirmed() || m.taskVerificationPending(taskID) {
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
	if m.taskSourceUnconfirmed() || m.taskVerificationPending(taskID) || detail == nil || detail.connectorDetail != state && detail.connectorHeader != state && detail.fieldInventory != state && detail.sourceSegments[state.segment] != state {
		return
	}
	state.loading, state.loaded = false, true
	state.problem, state.retryPage = "", ""
	if err == nil && (value.Cached || (state.segment == "field_inventory" &&
		!validTaskFieldInventory(taskID, state, value))) {
		err = common.Err("SOURCE_UNAVAILABLE", tr("无法确认来源访问"))
	}
	if err == nil && cursor != "" && (state.page.NextPage != cursor ||
		value.TaskID != "" && value.TaskID != taskID ||
		value.ScopeID != "" && value.ScopeID != state.scopeID ||
		value.Segment != "" && value.Segment != state.segment) {
		err = common.Err("CONFLICT", tr("来源详情已变化，请重试"))
	}
	if detail.sourceRetry && detail.connectorDetail == state {
		detail.sourceRetry = false
		if err == nil {
			detail.sourceDenied = false
		}
	}
	if err != nil {
		problem := common.ProtocolError(err)
		state.problem = problem.Message
		// A failed continuation cannot supply new data. Keep the confirmed
		// prefix only while the current visit still has its source evidence.
		if problem.Code == "SOURCE_UNAVAILABLE" && !value.Cached && m.canKeepSourcePages(taskID, detail, state, cursor) {
			state.retryPage = cursor
			return
		}
		switch problem.Code {
		case "FORBIDDEN", "UNAUTHORIZED", "NOT_FOUND":
			detail.sourceDenied = true
			detail.invalidateFieldEvidence()
			detail.connectorDetail = nil
		case "IPC_TIMEOUT", "IPC_UNAVAILABLE":
			detail.invalidateFieldEvidence()
			detail.connectorDetail = nil
			detail.sourceVisitNeedsConfirmation = true
			detail.sourceTransportRetry = state
			switch state.segment {
			case "field_inventory":
				detail.fieldInventory = state
			case "top_fields":
				detail.connectorHeader = state
			case "description":
				detail.connectorDetail = state
			default:
				detail.sourceSegments = map[string]*connectorTaskDetailState{state.segment: state}
			}
		default:
			if state == detail.fieldInventory {
				detail.closeFieldEditor()
				detail.connectorDetail, detail.sourceSegments = nil, nil
				if header := detail.connectorHeader; header != nil && (header.loading || header.problem == "") {
					detail.connectorHeader = nil
				}
			} else if cursor != "" && detail.sourceSegments[state.segment] == state {
				detail.invalidateFieldEvidence()
				detail.connectorDetail = nil
				detail.sourceSegments = map[string]*connectorTaskDetailState{state.segment: state}
			}
		}
		if editor := m.connectorTaskEditor; editor != nil && editor.task.ID == taskID &&
			(editor.inventory == state || state == detail.fieldInventory || !m.connectorEditorCurrent(editor)) {
			m.connectorTaskEditor = nil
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
	if state == detail.fieldInventory {
		previous := state.page.Inventory
		if previous != nil && !sameTaskFieldAuthorization(previous, value.Inventory) {
			detail.closeFieldEditor()
			if editor := m.connectorTaskEditor; editor != nil && editor.task.ID == taskID && (editor.baseline != nil || editor.actionMode) {
				m.connectorTaskEditor = nil
			}
			detail.connectorHeader, detail.connectorDetail, detail.sourceSegments = nil, nil, nil
			detail.sourceVisitNeedsConfirmation = true
		}
		if editor := m.connectorTaskEditor; editor != nil && editor.inventory == state &&
			(!m.connectorEditorCurrent(editor) || !editor.confirmInventory(value.Inventory)) {
			m.connectorTaskEditor = nil
		}
		m.scheduleFieldRefresh(taskID, detail, state)
	}
	state.page = value
	if detail.sourceTransportRetry == state {
		detail.sourceTransportRetry = nil
	}
}

func (m *mockup) canKeepSourcePages(taskID string, detail *taskDetailUI, state *connectorTaskDetailState, cursor string) bool {
	inventory := detail.fieldInventory
	if cursor == "" || cursor != state.page.NextPage || state.cursors[cursor] ||
		detail.sourceSegments[state.segment] != state || state.page.Cached || state.page.Version == "" ||
		taskID != m.taskSourceDetailID || detail.sourceDenied || inventory == nil ||
		inventory.problem != "" || inventory.page.Cached || !validTaskFieldInventory(taskID, inventory, inventory.page) {
		return false
	}
	identity := detail.sourceIdentity
	return identity.scopeID == state.scopeID && inventory.scopeID == state.scopeID &&
		identity.version == state.version && identity.connectionVersion == state.connectionVersion &&
		identity.mappingRevision == state.mappingRevision &&
		detail.sourceAccess == taskScopeAccess(m.connectorParents, state.scopeID)
}

func sameTaskFieldAuthorization(previous, next *common.WorkbenchTaskFieldInventory) bool {
	if previous.AuthorizationGeneration != next.AuthorizationGeneration ||
		previous.Namespace != next.Namespace || previous.SchemaVersion != next.SchemaVersion ||
		previous.OriginalsComplete != next.OriginalsComplete {
		return false
	}
	for id, old := range previous.Common {
		if current, ok := next.Common[id]; !ok || current.Type != old.Type {
			return false
		}
	}
	contains := func(before, after []common.WorkbenchTaskInventoryField) bool {
		return !slices.ContainsFunc(before, func(field common.WorkbenchTaskInventoryField) bool {
			return !slices.ContainsFunc(after, func(current common.WorkbenchTaskInventoryField) bool {
				return current.ID == field.ID && current.Value.Type == field.Value.Type
			})
		})
	}
	return contains(previous.Originals, next.Originals) && contains(previous.Fields, next.Fields)
}

func validTaskFieldInventory(taskID string, state *connectorTaskDetailState, value common.WorkbenchTaskDetail) bool {
	inventory := value.Inventory
	if value.TaskID != taskID || value.ScopeID != state.scopeID || value.Segment != "field_inventory" ||
		value.Version == "" || value.NextPage != "" || inventory == nil || inventory.ConnectorID != state.kind ||
		inventory.Namespace == "" || inventory.SchemaVersion <= 0 {
		return false
	}
	switch state.kind {
	case common.WorkbenchLocal:
		return inventory.Evidence == "local"
	case common.WorkbenchObsidianTasks, common.WorkbenchGitHubRepository, common.WorkbenchGitHubIssues:
		return inventory.Evidence == "source_snapshot"
	default:
		return inventory.Evidence == "live_connector"
	}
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
	if task.SourceVerificationPending || m.live == nil || m.taskSourceUnconfirmed() || !m.isManagedConnector(task.Kind) || m.taskDetailUI(task.ID).sourceDenied {
		return
	}
	state := m.taskHeaderState(task)
	inventory := m.taskDetailUI(task.ID).fieldInventory
	if !state.loading && !state.loaded && (inventory == nil || inventory.problem == "") {
		m.loadConnectorTaskSegment(task.ID, state, "")
	}
	if state.loading {
		components.StatusLabel(c.Key("loading"), components.Status{Text: tr("正在读取关键来源字段"), Loading: true, Color: c.Theme().TextMuted})
	}
	evidence := currentFieldInventory(m.taskDetailUI(task.ID))
	if len(state.page.TopFields) > 0 && evidence != nil {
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
			for _, live := range evidence.Originals {
				if live.ID == field.ID && live.Value.Type == field.Value.Type {
					fields = append(fields, components.Property{ID: "top/" + field.ID, Title: field.Title, Value: sourceFieldText(live.Value)})
					break
				}
			}
		}
		if len(fields) > 0 {
			components.PropertyGrid(c.Key("top-fields"), fields, 2)
		}
	}
	if state.page.Cached {
		components.Muted(c.Key("cached"), tr("已缓存")+" · "+state.page.CapturedAt.Local().Format(time.DateTime))
	}
	if state.problem != "" {
		components.Muted(c.Key("error"), tr("无法读取关键来源字段")+" · "+state.problem)
		if components.Action(c.Key("retry"), tr("重试")).Clicked() {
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

type taskSourceAccess struct {
	parent, parentState, scopeRef, scopeState string
	configRevision, authGeneration            int64
}

func taskScopeAccess(parents []common.WorkbenchConnectorOverview, scopeID string) taskSourceAccess {
	for _, parent := range parents {
		for _, scope := range parent.Scopes {
			if scope.ScopeID == scopeID {
				return taskSourceAccess{
					parent: parent.Connection.ID, parentState: parent.Connection.AuthState,
					scopeRef: scope.ScopeRef, scopeState: scope.AccessState,
					configRevision: scope.ConfigRevision, authGeneration: parent.Connection.AuthGeneration,
				}
			}
		}
	}
	return taskSourceAccess{}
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
	if detail.fieldInventory != nil && detail.fieldInventory.problem != "" {
		return
	}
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
		version: task.TargetVersion, scopeID: task.ConnectionID, segment: segment, kind: task.Kind,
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
		if components.Action(c.Key("retry"), tr("重试")).Disabled(state.loading).Clicked() {
			m.loadConnectorTaskSegment(taskID, state, state.retryPage)
		}
	}
	if state.retryPage != "" {
		components.Muted(c.Key("earlier"), tr("暂时显示之前读取的页面"))
	}
	if state.page.Cached {
		components.Muted(c.Key("cached"), tr("已缓存")+" · "+state.page.CapturedAt.Local().Format(time.DateTime))
	}
	if state.segment != "field_inventory" && state.loaded && !state.loading && state.problem == "" && len(state.page.Items) == 0 && len(state.page.Fields) == 0 {
		components.Muted(c.Key("empty"), tr("暂无来源详情"))
	}
}

func (m *mockup) sourceSegmentMore(c *ui.Context, taskID string, state *connectorTaskDetailState) {
	if state.retryPage == "" && state.page.NextPage != "" && components.Action(c.Key("more"), tr("加载更多")).Disabled(state.loading).Clicked() {
		m.loadConnectorTaskSegment(taskID, state, state.page.NextPage)
	}
}

func (m *mockup) sourceInformationToggle(c *ui.Context, task *sourceObject) {
	if task.SourceVerificationPending || m.live == nil || task.Kind == common.WorkbenchLocal {
		return
	}
	detail := m.taskDetailUI(task.ID)
	label := tr("来源信息")
	if detail.sourceOpen {
		label = tr("收起来源信息")
	}
	if components.Action(c, label).Clicked() {
		detail.toggleSourceInformation(m.isManagedConnector(task.Kind))
	}
}

func (detail *taskDetailUI) toggleSourceInformation(managed bool) {
	detail.sourceOpen = !detail.sourceOpen
	if !detail.sourceOpen {
		return
	}
	if detail.sourceOpened {
		detail.sourceSection = ""
		detail.invalidateFieldEvidence()
		if managed {
			detail.connectorDetail = nil
		}
	}
	detail.sourceOpened = true
}

func (m *mockup) sourceInformation(c *ui.Context, task *sourceObject) {
	detail := m.taskDetailUI(task.ID)
	if task.SourceVerificationPending || !detail.sourceOpen || m.taskSourceUnconfirmed() {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if m.isManagedConnector(task.Kind) {
			m.managedSourceInformation(c, task, detail)
			return
		}
		m.inventorySourceFields(c, task, detail)
	})
}

func (m *mockup) inventorySourceFields(c *ui.Context, task *sourceObject, detail *taskDetailUI) {
	state := m.taskFieldInventoryState(task, detail)
	evidence := currentFieldInventory(detail)
	if evidence == nil {
		m.sourceSegmentFeedback(c, task.ID, state)
		return
	}
	if !evidence.OriginalsComplete {
		components.Muted(c.Key("incomplete"), tr("无法确认完整的来源字段"))
	} else if len(evidence.Originals) == 0 {
		components.Muted(c.Key("empty"), tr("暂无来源详情"))
	}
	for _, field := range evidence.Originals {
		if field.ID == "status" || field.ID == "state" {
			components.PropertyRow(c.Key("original-status/"+field.ID), tr("原始状态"), sourceFieldText(field.Value))
			continue
		}
		if task.Kind == common.WorkbenchObsidianTasks && field.ID == "checkbox" {
			value := detailValue(field.Value)
			if value == " " {
				value = "[ ] · " + tr("未勾选")
			} else {
				value = "[" + value + "]"
			}
			components.PropertyRow(c.Key("original-status"), tr("原始状态"), value)
			continue
		}
		sourceField(c.Key("field/"+field.ID), field.Label, field.Value)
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
		if components.Action(c.Key("mapping"), tr("字段映射")).Clicked() {
			m.openConnectorMapping(task.ConnectionID, task.ID)
		}
	})
	segment := sections[detail.sourceSection]
	if segment == "fields" {
		m.inventorySourceFields(c.Key("inventory"), task, detail)
		return
	}
	inventory := m.taskFieldInventoryState(task, detail)
	state := detail.sourceSegments[segment]
	if currentFieldInventory(detail) == nil && (state == nil || inventory.page.Inventory == nil) {
		m.sourceSegmentFeedback(c.Key("inventory"), task.ID, inventory)
		return
	}
	if state == nil {
		if detail.sourceSegments == nil {
			detail.sourceSegments = make(map[string]*connectorTaskDetailState)
		}
		state = m.newSourceSegment(task, segment)
		detail.sourceSegments[segment] = state
	}
	m.sourceSegmentFeedback(c, task.ID, state)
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
		components.PropertyRow(c.Key("value"), id, text)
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
	if components.Action(c, label).Label(name).Tooltip(raw).Clicked() {
		c.OpenURL(raw)
	}
	return true
}
