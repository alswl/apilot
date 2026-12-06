package services

import (
	"maps"
	"slices"
	"strings"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
)

// The built-in adapters already enforce their source visibility at WorkbenchTask.
// Their authorized snapshot is their detail source, with no managed field catalog.
func builtinTaskFieldInventory(task common.WorkbenchTask) *common.WorkbenchTaskFieldInventory {
	evidence := "source_snapshot"
	if task.Kind == common.WorkbenchLocal {
		evidence = "local"
	}
	inventory := &common.WorkbenchTaskFieldInventory{
		Evidence: evidence, ConnectorID: task.Kind, Namespace: "builtin:" + task.Kind, SchemaVersion: 1,
		SnapshotVersion: task.TargetVersion, Fields: []common.WorkbenchTaskInventoryField{},
		Common: map[string]protocol.FieldValue{}, LocalLabels: task.WorkbenchLabels,
	}
	for _, key := range slices.Sorted(maps.Keys(task.NativeFields)) {
		inventory.Fields = append(inventory.Fields, common.WorkbenchTaskInventoryField{
			ID: key, Label: strings.ReplaceAll(key, "_", " "), Value: protocol.Value(protocol.FieldText, task.NativeFields[key]),
			Synchronized: task.Kind != common.WorkbenchLocal,
		})
	}
	if task.Title != "" {
		inventory.Common["title"] = protocol.Value(protocol.FieldText, task.Title)
	}
	if task.State != "" {
		inventory.Common["state"] = protocol.Value(protocol.FieldText, task.State)
	}
	if task.Summary != "" {
		inventory.Common["description"] = protocol.Value(protocol.FieldRichText, task.Summary)
	}
	if task.Priority != nil {
		inventory.Common["priority"] = protocol.Value(protocol.FieldNumber, *task.Priority)
	}
	if task.DueDate != "" {
		inventory.Common["due_date"] = protocol.Value(protocol.FieldDate, task.DueDate)
	}
	if task.Labels != nil {
		inventory.Common["labels"] = protocol.Value(protocol.FieldLabels, task.Labels)
	}
	if task.Assignees != nil {
		accounts := make([]protocol.Option, 0, len(task.Assignees))
		for _, login := range task.Assignees {
			accounts = append(accounts, protocol.Option{ID: login, Label: login})
		}
		inventory.Common["assignees"] = protocol.Value(protocol.FieldAccounts, accounts)
	}
	inventory.Originals, inventory.OriginalsComplete = inventory.Fields, true
	return inventory
}
