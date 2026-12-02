package workbench

import (
	"reflect"
	"slices"
	"strings"

	"github.com/alswl/apilot/core/pkg/common"
)

func (m *mockup) queryNativeLayoutFields(result *common.WorkbenchTaskQueryResult) []common.WorkbenchQueryFieldInfo {
	_, sourceID := m.taskViewSource()
	if result == nil || m.connectionByID(sourceID) == nil {
		return nil
	}
	for _, source := range result.Sources {
		if source.ID == sourceID {
			fields := slices.Clone(source.NativeFields)
			for i := range fields {
				field := &fields[i]
				// Core validates layouts against the aggregate catalog, which can
				// lose capabilities when sources disagree about a native field type.
				aggregate := queryInfo(result.Fields, field.ID)
				field.Display = field.Display && aggregate.Display
				field.Group = field.Group && aggregate.Group
				field.Sort = field.Sort && aggregate.Sort
				field.Sum = field.Sum && aggregate.Sum
			}
			return fields
		}
	}
	return nil
}

func taskLayoutFieldAvailable(id string, native []common.WorkbenchQueryFieldInfo, supports func(common.WorkbenchQueryFieldInfo) bool) bool {
	return !strings.HasPrefix(id, "native.") || slices.ContainsFunc(native, func(field common.WorkbenchQueryFieldInfo) bool {
		return field.ID == id && supports(field)
	})
}

func canDisplayTaskField(field common.WorkbenchQueryFieldInfo) bool { return field.Display }
func canGroupTaskField(field common.WorkbenchQueryFieldInfo) bool   { return field.Group }
func canSortTaskField(field common.WorkbenchQueryFieldInfo) bool    { return field.Sort }
func canSumTaskField(field common.WorkbenchQueryFieldInfo) bool     { return field.Sum }

func (m *mockup) effectiveTaskQueryDisplay(view taskQueryView, result *common.WorkbenchTaskQueryResult) common.WorkbenchQueryDisplay {
	display := view.List
	display.Layout = "list"
	if m.taskBoard {
		display = view.Board
		display.Layout = "board"
	}
	native := m.queryNativeLayoutFields(result)
	display.Fields = slices.DeleteFunc(slices.Clone(display.Fields), func(id string) bool {
		return !taskLayoutFieldAvailable(id, native, canDisplayTaskField)
	})
	for _, field := range []*string{&display.GroupBy, &display.ColumnBy, &display.SwimlaneBy, &display.SliceBy} {
		if !taskLayoutFieldAvailable(*field, native, canGroupTaskField) {
			*field = ""
		}
	}
	if display.Layout == "board" && display.ColumnBy == "" && display.SwimlaneBy == "task.status" {
		// The implicit board column is Status when a saved native column is unavailable.
		display.SwimlaneBy = ""
	}
	if !taskLayoutFieldAvailable(display.SortBy, native, canSortTaskField) {
		display.SortBy, display.Descending = "", false
	}
	if !taskLayoutFieldAvailable(display.SumBy, native, canSumTaskField) {
		display.SumBy = ""
	}
	return display
}

func (m *mockup) taskQueryDisplayResult(view taskQueryView) *common.WorkbenchTaskQueryResult {
	q := &m.customQuery
	if q.resultInput != nil {
		input := m.queryInput(view)
		if !slices.Equal(q.resultInput.SourceIDs, input.SourceIDs) ||
			!reflect.DeepEqual(q.resultInput.Display, input.Display) || !reflect.DeepEqual(q.resultInput.SliceValue, input.SliceValue) {
			return nil
		}
	}
	return q.result
}
