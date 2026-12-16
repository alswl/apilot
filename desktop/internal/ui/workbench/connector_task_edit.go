package workbench

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

type connectorTaskEditor struct {
	task                                       sourceObject
	actionMode                                 bool
	loading, saving                            bool
	fields                                     []protocol.FieldDefinition
	actions                                    []protocol.StateAction
	values, original, actionValues             map[string]string
	action, problem                            string
	repositoryLabels, originalRepositoryLabels []string
	detail                                     *taskDetailUI
	inventory                                  *connectorTaskDetailState
	baseline                                   *common.WorkbenchTaskFieldInventory
	scopeAccess                                taskSourceAccess
}

func (m *mockup) supportsConnectorEditor(task sourceObject) bool {
	if m.live == nil || task.SourceVerificationPending || m.taskVerificationPending(task.ID) {
		return false
	}
	conn := m.taskConnection(task)
	if conn == nil || conn.Paused || conn.PluginDisabled {
		return false
	}
	return task.Kind == common.WorkbenchLocal || (m.isManagedConnector(task.Kind) && conn.WriteEnabled && conn.Status != "授权不可用")
}

func (m *mockup) openConnectorTaskEditor(task sourceObject, action bool) {
	if m.taskSourceUnconfirmed() || !m.supportsConnectorEditor(task) || m.sourceWritePending(task.ID) || m.serverTaskOperations[task.ID].SyncState == common.WorkbenchOperationNeedsReview {
		return
	}
	p := &connectorTaskEditor{task: task, actionMode: action, loading: true, values: map[string]string{}, original: map[string]string{}, actionValues: map[string]string{}}
	if m.isManagedConnector(task.Kind) {
		p.detail = m.taskDetailUI(task.ID)
		p.scopeAccess = taskScopeAccess(m.connectorParents, task.ConnectionID)
	}
	m.connectorTaskEditor = p
	connectorUIRequest(m, "workbench.task.edit-metadata", map[string]string{"id": task.ID}, func(meta protocol.EditMetadataResult, err error) {
		if m.connectorTaskEditor != p || !m.connectorEditorCurrent(p) {
			return
		}
		p.loading = false
		if err != nil {
			problem := common.ProtocolError(err)
			p.problem = problem.Message
			if p.detail != nil && (problem.Code == "FORBIDDEN" || problem.Code == "UNAUTHORIZED" || problem.Code == "NOT_FOUND") {
				p.detail.sourceDenied = true
				p.detail.invalidateFieldEvidence()
				p.detail.connectorDetail = nil
				m.connectorTaskEditor = nil
			}
			return
		}
		p.fields, p.actions = meta.Fields, meta.Actions
		if len(p.actions) > 0 {
			p.action = p.actions[0].ID
		}
		if action {
			return
		}
		if p.detail != nil && len(p.fields) != 0 {
			p.loading = true
			p.inventory = m.taskFieldInventoryState(&task, p.detail)
			m.loadConnectorTaskSegment(task.ID, p.inventory, "")
			return
		}
		for _, field := range p.fields {
			value := taskEditorValue(task, field.ID)
			p.values[field.ID], p.original[field.ID] = value, value
		}
	})
}

func (m *mockup) connectorEditorCurrent(p *connectorTaskEditor) bool {
	if p.detail == nil {
		return true
	}
	if m.taskSourceUnconfirmed() || !m.supportsConnectorEditor(p.task) || p.detail.sourceDenied || p.detail.sourceTransportRetry != nil ||
		m.taskDetails[p.task.ID] != p.detail ||
		p.scopeAccess != taskScopeAccess(m.connectorParents, p.task.ConnectionID) ||
		p.inventory != nil && p.detail.fieldInventory != p.inventory {
		return false
	}
	return slices.ContainsFunc(m.objects, func(task sourceObject) bool {
		return !task.SourceVerificationPending && task.ID == p.task.ID && task.ConnectionID == p.task.ConnectionID &&
			task.TargetVersion == p.task.TargetVersion && task.ConnectionVersion == p.task.ConnectionVersion
	})
}

func readEditorLabels(value protocol.FieldValue) ([]string, bool) {
	var labels []string
	if value.Type != protocol.FieldLabels || json.Unmarshal(value.Value, &labels) != nil || labels == nil {
		return nil, false
	}
	return labels, true
}

func (p *connectorTaskEditor) confirmInventory(inventory *common.WorkbenchTaskFieldInventory) bool {
	if p.baseline != nil {
		if !sameTaskFieldAuthorization(p.baseline, inventory) {
			return false
		}
		for _, field := range p.fields {
			if !protocol.FieldEqual(p.baseline.Common[field.ID], inventory.Common[field.ID]) {
				return false
			}
		}
		return true
	}
	p.baseline, p.loading = inventory, false
	candidates := p.fields
	p.fields = nil
	for _, field := range candidates {
		value, ok := inventory.Common[field.ID]
		if !field.Writable || !ok || value.Type != field.Type {
			continue
		}
		var text string
		switch field.Type {
		case protocol.FieldLabels:
			labels, known := readEditorLabels(value)
			if !known {
				continue
			}
			if p.usesRepositoryLabels(field) {
				p.repositoryLabels, p.originalRepositoryLabels = slices.Clone(labels), slices.Clone(labels)
			} else {
				text = strings.Join(labels, ", ")
			}
		case protocol.FieldAccounts:
			var accounts []protocol.Option
			if json.Unmarshal(value.Value, &accounts) != nil || accounts == nil {
				continue
			}
			field.Options = append(slices.Clone(accounts), field.Options...)
			for _, account := range accounts {
				if text != "" {
					text += ", "
				}
				text += optionCaption(account)
			}
		case protocol.FieldNumber, protocol.FieldDate, protocol.FieldText, protocol.FieldRichText:
			if string(value.Value) != "null" {
				text = detailValue(value)
			}
		default:
			continue
		}
		p.fields = append(p.fields, field)
		p.values[field.ID], p.original[field.ID] = text, text
	}
	return true
}

func taskEditorValue(task sourceObject, id string) string {
	switch id {
	case "title":
		return task.Title
	case "description":
		return task.Summary
	case "assignees":
		return strings.Join(task.Assignees, ", ")
	case "priority":
		return taskPriorityValue(task)
	case "due_date":
		return taskDueValue(task)
	case "labels":
		return strings.Join(task.Labels, ", ")
	}
	return ""
}

func connectorEditorValue(field protocol.FieldDefinition, value string) (protocol.FieldValue, bool) {
	trimmed := strings.TrimSpace(value)
	switch field.Type {
	case protocol.FieldText:
		if trimmed == "" {
			return protocol.FieldValue{}, false
		}
		return protocol.Value(field.Type, trimmed), true
	case protocol.FieldRichText:
		return protocol.Value(field.Type, value), true
	case protocol.FieldDate:
		if trimmed == "" {
			return protocol.Value(field.Type, nil), true
		}
		if _, err := time.Parse(time.DateOnly, trimmed); err != nil {
			return protocol.FieldValue{}, false
		}
		return protocol.Value(field.Type, trimmed), true
	case protocol.FieldNumber:
		if trimmed == "" {
			return protocol.Value(field.Type, nil), true
		}
		value, err := strconv.Atoi(trimmed)
		return protocol.Value(field.Type, value), err == nil
	case protocol.FieldLabels:
		return protocol.Value(field.Type, splitValues(trimmed)), true
	case protocol.FieldAccounts:
		values := []protocol.Option{}
		for _, name := range splitValues(trimmed) {
			var chosen protocol.Option
			for _, option := range field.Options {
				if strings.EqualFold(option.Label, name) || strings.EqualFold(option.ID, name) {
					chosen = option
					break
				}
			}
			if chosen.ID == "" {
				chosen = protocol.Option{ID: name, Label: name}
			}
			values = append(values, chosen)
		}
		return protocol.Value(field.Type, values), true
	default:
		return protocol.FieldValue{}, false
	}
}

func (m *mockup) submitConnectorEditor(p *connectorTaskEditor) {
	if !m.connectorEditorCurrent(p) || p.loading || p.saving || p.inventory != nil && currentFieldInventory(p.detail) == nil {
		return
	}
	request, ok := p.editRequest()
	if !ok {
		if !p.actionMode && len(request.Fields) == 0 && p.problem == "" {
			m.connectorTaskEditor = nil
		}
		return
	}
	task := p.task
	if previous := m.liveTaskRequests[task.ID]; previous.RequestID != "" {
		request.RequestID = previous.RequestID
		if !reflect.DeepEqual(request, previous) {
			p.problem = tr("来源尚未确认，重试可核对本次提交")
			return
		}
	}
	p.saving = true
	if m.liveTaskRequests == nil {
		m.liveTaskRequests = map[string]common.WorkbenchTaskWrite{}
	}
	if m.liveTaskProblems == nil {
		m.liveTaskProblems = map[string]string{}
	}
	m.liveTaskRequests[task.ID] = request
	m.pendingTaskEdits[task.ID] = true
	delete(m.liveTaskProblems, task.ID)
	m.runLiveTaskWrite(request, func(receipt common.WorkbenchTaskReceipt, err error) {
		p.saving = false
		m.finishLiveTaskToggle(task.ID, receipt, err)
		if m.connectorTaskEditor != p {
			return
		}
		if err != nil {
			p.problem = common.ProtocolError(err).Message
			return
		}
		m.connectorTaskEditor = nil
	})
}

func (p *connectorTaskEditor) editRequest() (common.WorkbenchTaskWrite, bool) {
	task := p.task
	request := common.WorkbenchTaskWrite{RequestID: common.ID(), ConnectionID: task.ConnectionID, ConnectionVersion: task.ConnectionVersion, TargetVersion: task.TargetVersion, SourceObjectID: task.ID}
	if p.actionMode {
		request.ActionFields = map[string]protocol.FieldValue{}
		for _, action := range p.actions {
			if action.ID != p.action {
				continue
			}
			request.Action = action.ID
			for _, field := range action.Required {
				value, ok := connectorEditorValue(field, p.actionValues[field.ID])
				if !ok || strings.TrimSpace(p.actionValues[field.ID]) == "" {
					p.problem = tr("填写操作所需字段") + " · " + connectorRequiredFieldLabel(field)
					return request, false
				}
				request.ActionFields[field.ID] = value
			}
		}
		if request.Action == "" {
			return request, false
		}
	} else {
		request.Fields = map[string]protocol.FieldValue{}
		for _, field := range p.fields {
			if p.usesRepositoryLabels(field) {
				if p.originalRepositoryLabels != nil && !slices.Equal(p.repositoryLabels, p.originalRepositoryLabels) {
					request.Fields[field.ID] = protocol.Value(field.Type, append([]string{}, p.repositoryLabels...))
				}
				continue
			}
			if p.values[field.ID] == p.original[field.ID] {
				continue
			}
			value, ok := connectorEditorValue(field, p.values[field.ID])
			if !ok {
				p.problem = tr("字段值无效") + " · " + fieldCaption(field.ID)
				return request, false
			}
			request.Fields[field.ID] = value
		}
		if len(request.Fields) == 0 {
			return request, false
		}
	}
	return request, true
}

func (m *mockup) connectorTaskEditorDialog(c *ui.Context) {
	p := m.connectorTaskEditor
	if p == nil {
		return
	}
	if !m.connectorEditorCurrent(p) {
		m.connectorTaskEditor = nil
		return
	}
	confirming := p.inventory != nil && p.inventory.loading
	open := true
	_, height := c.Size()
	ui.Modal(c, &open, func() {
		components.DialogBody(c, 480).Children(func() {
			title := "编辑任务"
			if p.actionMode {
				title = "状态操作"
			}
			components.Title(c.Key("heading"), tr(title))
			components.Muted(c.Key("subject"), p.task.Title)
			if p.loading {
				components.Muted(c.Key("loading"), tr("正在读取来源详情"))
			}
			ui.Scroll(c.Key("form")).FillWidth().MaxHeight(max(145, min(height-245, 430))).Children(func() {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					if p.actionMode {
						if len(p.actions) == 0 && !p.loading {
							components.Muted(c.Key("empty"), tr("暂无可用状态操作"))
						}
						if len(p.actions) > 0 {
							m.connectorActionFields(c.Key("actions"), p)
						}
						return
					}
					if p.loading {
						return
					}
					if len(p.fields) == 0 {
						components.Muted(c.Key("empty"), tr("暂无可编辑字段"))
					}
					for _, field := range p.fields {
						if p.usesRepositoryLabels(field) {
							p.editRepositoryLabels(c.Key(field.ID), field.Options)
							continue
						}
						value := p.values[field.ID]
						if field.ID == "description" {
							ui.Field(c.Key(field.ID), fieldCaption(field.ID), func() { ui.TextArea(c.Key("body"), &value).Label(fieldCaption(field.ID)).FillWidth().Height(90) })
						} else {
							entry := components.TextField(c.Key(field.ID), fieldCaption(field.ID), &value)
							if field.ID == "due_date" {
								entry.Placeholder("YYYY-MM-DD")
							}
							if field.ID == "assignees" || field.ID == "labels" {
								entry.Placeholder(tr("用逗号分隔"))
							}
						}
						p.values[field.ID] = value
					}
				})
			})
			if p.problem != "" {
				components.Muted(c.Key("problem"), p.problem)
			}
			ui.Row(c.Key("footer")).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if components.Action(c.Key("cancel"), tr("取消")).Disabled(p.saving).Clicked() {
					open = false
				}
				if components.Confirm(c.Key("save"), tr("提交")).Disabled(confirming || p.loading || p.saving || p.actionMode && len(p.actions) == 0 || !p.actionMode && len(p.fields) == 0).Clicked() {
					m.submitConnectorEditor(p)
				}
			})
		})
	})
	if !open && !p.saving {
		m.connectorTaskEditor = nil
	}
}

func (p *connectorTaskEditor) usesRepositoryLabels(field protocol.FieldDefinition) bool {
	return p.task.Kind == managedGitHub && field.Type == protocol.FieldLabels
}

func (p *connectorTaskEditor) editRepositoryLabels(c *ui.Context, options []protocol.Option) {
	components.Muted(c.Key("label"), fieldCaption("labels"))
	remove := -1
	for i, label := range p.repositoryLabels {
		ui.Row(c.Key("selected-" + label)).FillWidth().Gap(8).Children(func() {
			components.Body(c.Key("name"), label)
			if components.Action(c.Key("remove"), tr("移除标签")).Clicked() {
				remove = i
			}
		})
	}
	if remove >= 0 {
		p.repositoryLabels = slices.Delete(p.repositoryLabels, remove, remove+1)
	}
	if slices.ContainsFunc(options, func(option protocol.Option) bool {
		return !slices.Contains(p.repositoryLabels, option.ID)
	}) {
		ui.MenuButton(c.Key("options"), tr("添加仓库标签"), func(menu *ui.Menu) {
			for _, option := range options {
				if !slices.Contains(p.repositoryLabels, option.ID) && menu.Item(option.Label).ID(option.ID).Chosen() {
					p.repositoryLabels = append(p.repositoryLabels, option.ID)
				}
			}
		}).FillWidth()
	}
}

func (m *mockup) connectorActionFields(c *ui.Context, p *connectorTaskEditor) {
	options := map[string]string{}
	selected := ""
	for _, action := range p.actions {
		label := connectorActionLabel(action)
		options[label] = action.ID
		if action.ID == p.action {
			selected = label
		}
	}
	ui.Select(c.Key("select"), &selected, sortedConnectorKeys(options)).FillWidth()
	if options[selected] != p.action {
		p.action = options[selected]
		p.actionValues = map[string]string{}
	}
	for _, action := range p.actions {
		if action.ID != p.action {
			continue
		}
		for _, field := range action.Required {
			value := p.actionValues[field.ID]
			components.TextField(c.Key(field.ID), connectorRequiredFieldLabel(field), &value)
			p.actionValues[field.ID] = value
		}
	}
}

func (m *mockup) connectorConflictView(c *ui.Context, task sourceObject) {
	receipt := m.connectorConflicts[task.ID]
	if receipt.Conflict == nil {
		return
	}
	_, recovering := m.connectorConflictRefreshes[task.ConnectionID]
	working := m.pendingSync[task.ConnectionID] || recovering
	if working {
		components.StatusLabel(c.Key("progress"), components.Status{Text: tr("正在同步"), Loading: true, Color: c.Theme().TextMuted})
	} else {
		components.Muted(c.Key("status"), tr("来源已变化，请重新核对任务"))
	}
	ui.Row(c.Key("actions")).FillWidth().Wrap().Gap(8).Children(func() {
		if components.Action(c.Key("keep"), tr("接受来源值")).Disabled(working).Clicked() {
			m.resolveConnectorConflict(task, false)
		}
		if components.Action(c.Key("edit"), tr("重新编辑")).Disabled(working).Clicked() {
			m.resolveConnectorConflict(task, true)
		}
	})
	if action := receipt.Conflict.Action; action != "" {
		components.Body(c.Key("proposed-action"), tr("状态操作")+" · "+connectorActionLabel(protocol.StateAction{ID: action, Label: action}))
		if previous := receipt.Conflict.PreviousState; previous != nil {
			components.Body(c.Key("previous-state"), tr("提交前状态")+" · "+detailValue(*previous))
		}
		for _, key := range []string{"state", "state_reason"} {
			if value, ok := receipt.Conflict.Current[key]; ok {
				components.Body(c.Key("current-"+key), fieldCaption(key)+" · "+tr("来源值")+" "+detailValue(value))
			}
		}
	}
	for _, key := range sortedConnectorKeys(receipt.Conflict.Proposed) {
		components.Body(c.Key(key), fieldCaption(key)+" · "+tr("来源值")+" "+detailValue(receipt.Conflict.Current[key])+" · "+tr("拟写值")+" "+detailValue(receipt.Conflict.Proposed[key]))
	}
}

func connectorActionLabel(action protocol.StateAction) string {
	switch action.ID {
	case "close":
		return tr("关闭 Issue")
	case "close_not_planned":
		return tr("关闭为不计划处理")
	case "reopen":
		return tr("重新打开任务")
	case "resolve":
		return tr("完成任务")
	case "done":
		return tr("完成任务")
	case "open":
		return tr("重新打开任务")
	default:
		return action.Label
	}
}

func connectorRequiredFieldLabel(field protocol.FieldDefinition) string {
	if field.ID == "resolution" {
		return tr("解决结果")
	}
	return field.Label
}

type connectorConflictRefresh struct {
	taskID           string
	attemptID        int64
	edit, actionMode bool
}

func (m *mockup) resolveConnectorConflict(task sourceObject, edit bool) {
	conflict := m.connectorConflicts[task.ID].Conflict
	actionMode := conflict != nil && conflict.Action != ""
	if !m.isManagedConnector(task.Kind) {
		m.openConnectorTaskEditor(task, actionMode)
		return
	}
	if _, recovering := m.connectorConflictRefreshes[task.ConnectionID]; recovering {
		return
	}
	m.trackConnectorConflictRefresh(task, 0, edit, actionMode)
	m.pendingSync[task.ConnectionID] = true
	type syncResult struct {
		AttemptID int64 `json:"attempt_id"`
	}
	connectorUIRequest(m, "workbench.sync.run", map[string]string{"id": task.ConnectionID}, func(result syncResult, err error) {
		if err != nil {
			delete(m.connectorConflictRefreshes, task.ConnectionID)
			delete(m.pendingSync, task.ConnectionID)
			m.liveTaskProblems[task.ID] = common.ProtocolError(err).Message
			return
		}
		m.trackConnectorConflictRefresh(task, result.AttemptID, edit, actionMode)
		m.refreshLive()
	})
}

func (m *mockup) trackConnectorConflictRefresh(task sourceObject, attemptID int64, edit, actionMode bool) {
	delete(m.liveTaskProblems, task.ID)
	if m.connectorConflictRefreshes == nil {
		m.connectorConflictRefreshes = make(map[string]connectorConflictRefresh)
	}
	m.connectorConflictRefreshes[task.ConnectionID] = connectorConflictRefresh{
		taskID: task.ID, attemptID: attemptID, edit: edit, actionMode: actionMode,
	}
}
