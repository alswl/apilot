package workbench

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type detailFieldRow struct {
	key, name string
	value     protocol.FieldValue
}

type detailFieldDraft struct {
	revision      uint64
	slots         []detailFieldSlot
	available     []string
	authorization int64
}

// Keep the latest dormant slots at their saved positions. A retry can only
// replace the visible sequence the user was able to inspect in this editor.
func (draft *detailFieldDraft) rebase(latest detailFieldLayout) {
	available := make(map[string]bool, len(draft.available))
	for _, key := range draft.available {
		available[key] = true
	}
	var edited []detailFieldSlot
	for _, slot := range draft.slots {
		if available[slot.Key] {
			edited = append(edited, slot)
		}
	}
	draft.slots = slices.Clone(latest.Slots)
	for i, slot := range draft.slots {
		if available[slot.Key] && len(edited) != 0 {
			draft.slots[i], edited = edited[0], edited[1:]
		}
	}
	draft.slots = append(draft.slots, edited...)
	draft.revision = latest.Revision
}

var detailCommonDefaults = []string{"state", "assignees", "priority", "due_date", "labels"}

func detailFieldSlots(layout detailFieldLayout, rows []detailFieldRow) []detailFieldSlot {
	slots := slices.Clone(layout.Slots)
	if layout.Revision == 0 {
		for _, id := range detailCommonDefaults {
			slots = append(slots, detailFieldSlot{Key: "common:" + id, Visible: true})
		}
	}
	seen := make(map[string]bool, len(slots))
	for _, slot := range slots {
		seen[slot.Key] = true
	}
	for _, row := range rows {
		if !seen[row.key] {
			slots = append(slots, detailFieldSlot{Key: row.key})
		}
	}
	return slots
}

func detailFields(inventory *common.WorkbenchTaskFieldInventory) []detailFieldRow {
	var rows []detailFieldRow
	for _, id := range detailCommonDefaults {
		value, ok := inventory.Common[id]
		if !ok {
			continue
		}
		if id == "state" && string(value.Value) != "null" {
			var state string
			if json.Unmarshal(value.Value, &state) == nil && state != "" {
				value = protocol.Value(protocol.FieldText, tr(workbenchStateLabel(state)))
			}
		}
		name := map[string]string{"state": "状态", "assignees": "负责人", "priority": "优先级", "due_date": "截止日", "labels": "标签"}[id]
		rows = append(rows, detailFieldRow{key: "common:" + id, name: tr(name), value: value})
	}
	start := len(rows)
	names := make(map[string]int, len(inventory.Fields))
	for _, field := range inventory.Fields {
		names[field.Label]++
	}
	for _, field := range inventory.Fields {
		if field.ID == "" || (!field.Synchronized && inventory.Evidence != "local") {
			continue
		}
		key, _ := json.Marshal([3]string{inventory.ConnectorID, inventory.Namespace, field.ID})
		name := field.Label
		if names[field.Label] > 1 {
			name += " (" + field.ID + ")"
		}
		rows = append(rows, detailFieldRow{
			key: "source:" + string(key), name: name + " · " + tr("来源"), value: field.Value,
		})
	}
	slices.SortFunc(rows[start:], func(a, b detailFieldRow) int {
		if order := strings.Compare(a.name, b.name); order != 0 {
			return order
		}
		return strings.Compare(a.key, b.key)
	})
	return rows
}

func indexDetailFieldRows(rows []detailFieldRow) (map[string]detailFieldRow, []string) {
	index := make(map[string]detailFieldRow, len(rows))
	for _, row := range rows {
		index[row.key] = row
	}
	keys := sortedConnectorKeys(index)
	return index, keys
}

func detailVisiblePositions(slots []detailFieldSlot, rows map[string]detailFieldRow) []int {
	var positions []int
	for i, slot := range slots {
		if _, ok := rows[slot.Key]; ok {
			positions = append(positions, i)
		}
	}
	return positions
}

func (m *mockup) activeDetailFieldEditor() *taskDetailUI {
	detail := m.taskDetails[m.taskSourceDetailID]
	if detail == nil || detail.fieldDraft == nil {
		return nil
	}
	return detail
}

func (detail *taskDetailUI) closeFieldEditor() {
	detail.fieldDraft = nil
	detail.fieldFocus = "open"
}

func (m *mockup) taskFieldInventoryState(task *sourceObject, detail *taskDetailUI) *connectorTaskDetailState {
	state := detail.fieldInventory
	if state != nil && (state.version != task.TargetVersion || state.scopeID != task.ConnectionID ||
		state.connectionVersion != task.ConnectionVersion || state.mappingRevision != m.connectorMappingRevision(task.ConnectionID)) {
		detail.invalidateFieldEvidence()
		state = nil
	}
	if state == nil {
		state = m.newSourceSegment(task, "field_inventory")
		detail.fieldInventory = state
	}
	if !state.loaded && !state.loading {
		m.loadConnectorTaskSegment(task.ID, state, "")
	}
	return state
}

func currentFieldInventory(detail *taskDetailUI) *common.WorkbenchTaskFieldInventory {
	if state := detail.fieldInventory; state != nil && !state.loading && !state.page.Cached && state.problem == "" && !detail.sourceDenied {
		return state.page.Inventory
	}
	return nil
}

func (detail *taskDetailUI) invalidateFieldEvidence() {
	if detail.fieldTimer != nil {
		detail.fieldTimer.Stop()
		detail.fieldTimer = nil
	}
	detail.closeFieldEditor()
	detail.fieldInventory, detail.connectorHeader, detail.sourceSegments = nil, nil, nil
	detail.sourceTransportRetry = nil
}

func (m *mockup) scheduleFieldRefresh(taskID string, detail *taskDetailUI, state *connectorTaskDetailState) {
	if m.win == nil || !m.fieldInventoryInUse(taskID, state) {
		return
	}
	if detail.fieldTimer != nil {
		detail.fieldTimer.Stop()
	}
	window := m.win
	detail.fieldTimer = time.AfterFunc(15*time.Second, func() {
		mygo.RunOnMain(func() {
			if m.win == window && !window.IsDestroyed() && m.fieldInventoryInUse(taskID, state) && detail.fieldInventory == state {
				detail.fieldTimer = nil
				m.loadConnectorTaskSegment(taskID, state, "")
				window.Invalidate()
			}
		})
	})
}

func (m *mockup) fieldInventoryInUse(taskID string, state *connectorTaskDetailState) bool {
	return m.taskSourceDetailID == taskID || m.connectorTaskEditor != nil && m.connectorTaskEditor.inventory == state
}

func (m *mockup) taskFields(c *ui.Context, task *sourceObject) {
	detail := m.taskDetailUI(task.ID)
	state := m.taskFieldInventoryState(task, detail)
	inventory := currentFieldInventory(detail)
	key := detailFieldLayoutKey(task.Kind)
	layout := m.detailFieldLayouts.value.Layouts[key]
	var rows []detailFieldRow
	if inventory != nil {
		rows = detailFields(inventory)
	} else if detail.fieldDraft != nil && state.loading && !state.page.Cached && state.problem == "" && state.page.Inventory != nil {
		// Keep editor controls keyed to their last confirmed rows during renewal.
		rows = detailFields(state.page.Inventory)
	}
	index, keys := indexDetailFieldRows(rows)
	if draft := detail.fieldDraft; draft != nil && inventory != nil &&
		(!slices.Equal(keys, draft.available) || inventory.AuthorizationGeneration != draft.authorization) {
		detail.closeFieldEditor()
		detail.fieldProblem = tr("可用字段已变化，请重新编辑")
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c.Key("toolbar")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			components.Heading(c.Key("heading"), tr("详情字段"))
			ui.Spacer(c).Grow(1)
			if detail.fieldDraft != nil {
				return
			}
			edit := components.Action(c.Key("open"), tr("编辑字段…")).Disabled(inventory == nil || len(rows) == 0)
			if detail.fieldFocus == "open" && inventory != nil && len(rows) > 0 {
				edit.Focus(ui.FocusOptions{PreventScroll: true})
				detail.fieldFocus = ""
			}
			if edit.Clicked() {
				detail.fieldDraft = &detailFieldDraft{
					revision: layout.Revision, slots: detailFieldSlots(layout, rows),
					available: keys, authorization: inventory.AuthorizationGeneration,
				}
				detail.fieldFocus, detail.fieldProblem = "cancel", ""
				c.Invalidate()
			}
		})
		if detail.fieldProblem != "" {
			components.Muted(c.Key("problem"), detail.fieldProblem)
		} else if m.detailFieldLayouts.problem != "" {
			components.Muted(c.Key("layout-problem"), tr("无法读取字段布局"))
		}
		if inventory == nil {
			if state.problem != "" {
				components.Muted(c.Key("unavailable"), tr("无法确认来源访问"))
				if components.Action(c.Key("retry"), tr("重试")).Clicked() {
					m.loadConnectorTaskSegment(task.ID, state, "")
				}
			} else {
				components.Muted(c.Key("loading"), tr("正在读取字段"))
			}
		}
		if draft := detail.fieldDraft; draft != nil {
			m.taskFieldEditor(c.Key("editor"), detail, draft, key, index, inventory != nil)
			return
		}
		if inventory == nil {
			return
		}
		shown := false
		for _, slot := range detailFieldSlots(layout, rows) {
			if row, available := index[slot.Key]; available && slot.Visible {
				components.PropertyRow(c.Key(row.key), row.name, sourceFieldText(row.value))
				shown = true
			}
		}
		if !shown && len(rows) > 0 {
			components.Muted(c.Key("hidden"), tr("所有可用字段均已隐藏"))
		} else if len(rows) == 0 {
			components.Muted(c.Key("empty"), tr("暂无可用字段"))
		}
	})
}

func (m *mockup) taskFieldEditor(c *ui.Context, detail *taskDetailUI, draft *detailFieldDraft, key string, rows map[string]detailFieldRow, confirmed bool) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		positions := detailVisiblePositions(draft.slots, rows)
		if len(positions) != 0 {
			moveFrom, moveTo := -1, -1
			for i, position := range positions {
				slot := &draft.slots[position]
				row := rows[slot.Key]
				ui.Row(c.Key(row.key)).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
					ui.Checkbox(c.Key("visible"), &slot.Visible, row.name).Grow(1).MinWidth(0)
					up := components.IconButton(c.Key("up"), "chevron.up", tr("上移")+" "+row.name, false).Disabled(i == 0)
					down := components.IconButton(c.Key("down"), "chevron.down", tr("下移")+" "+row.name, false).Disabled(i+1 == len(positions))
					if i > 0 && up.Clicked() {
						moveFrom, moveTo = position, positions[i-1]
					} else if i+1 < len(positions) && down.Clicked() {
						moveFrom, moveTo = position, positions[i+1]
					}
				})
			}
			if moveFrom >= 0 {
				draft.slots[moveFrom], draft.slots[moveTo] = draft.slots[moveTo], draft.slots[moveFrom]
				c.Invalidate()
			}
		}
		ui.Row(c.Key("actions")).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c).Grow(1)
			cancel := components.Action(c.Key("cancel"), tr("取消"))
			if detail.fieldFocus == "cancel" {
				cancel.Focus(ui.FocusOptions{PreventScroll: true})
				detail.fieldFocus = ""
			}
			if cancel.Clicked() {
				detail.closeFieldEditor()
				c.Invalidate()
			}
			if components.Confirm(c.Key("save"), tr("保存")).Disabled(!confirmed).Clicked() && detail.fieldDraft == draft {
				err := m.detailFieldLayouts.save(key, draft.revision, draft.slots)
				switch {
				case errors.Is(err, errDetailFieldLayoutChanged):
					draft.rebase(m.detailFieldLayouts.value.Layouts[key])
					detail.fieldProblem = tr("字段布局已变化，请检查草稿后再次保存")
				case errors.Is(err, errDetailFieldLayoutSync):
					draft.revision = m.detailFieldLayouts.value.Layouts[key].Revision
					detail.fieldProblem = tr("字段布局已写入，但未能同步目录。请重试保存。")
				case err != nil:
					detail.fieldProblem = tr("无法保存字段布局")
				default:
					detail.closeFieldEditor()
					detail.fieldProblem = ""
				}
				c.Invalidate()
			}
		})
	})
}
