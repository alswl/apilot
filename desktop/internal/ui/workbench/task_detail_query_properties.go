package workbench

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

var detailQueryDecimal = regexp.MustCompile(`^[+-]?[0-9]{1,12}(\.[0-9]{1,6})?$`)

func (m *mockup) authorizedQueryProperties(c *ui.Context, task *sourceObject, inventory *common.WorkbenchTaskFieldInventory) {
	config := m.customQuery.config
	zone, err := time.LoadLocation(config.Timezone)
	if err != nil || config.Timezone == "" {
		zone = time.UTC
	}
	var properties []components.Property
	for _, field := range config.Fields {
		rule, mapped := field.Mappings[task.ConnectionID]
		text, reason := "—", "未映射"
		if mapped {
			raw, allowed := detailQueryInput(task, inventory, rule)
			if !allowed {
				continue
			}
			text, reason = detailQueryText(field.Type, raw, zone)
		}
		if reason != "" {
			text += " · " + tr(reason)
		}
		properties = append(properties, components.Property{ID: field.ID, Title: field.Name, Value: text})
	}
	components.PropertyGrid(c, properties, 2)
}

// Project query properties from this visit's inputs. The list projection may
// still describe values captured before authorization or source data changed.
func detailQueryInput(task *sourceObject, inventory *common.WorkbenchTaskFieldInventory, rule common.WorkbenchQueryMapping) ([]string, bool) {
	// Built-in details certify the same task snapshot under its source access
	// rules. Managed inventory does not authorize legacy snapshot inputs.
	sameSnapshot := (inventory.Evidence == "source_snapshot" || inventory.Evidence == "local") &&
		task.TargetVersion != "" && inventory.SnapshotVersion == task.TargetVersion
	switch rule.Kind {
	case "native":
		for _, original := range inventory.Originals {
			if original.ID == rule.Key {
				return detailQueryValues(original.Value), true
			}
		}
	case "standard":
		switch rule.Key {
		case "id":
			return []string{task.ID}, true
		case "source_id":
			return []string{task.ConnectionID}, true
		case "title":
			if value, ok := inventory.Common["title"]; ok {
				return detailQueryValues(value), true
			}
			return []string{task.Title}, true
		case "updated":
			if sameSnapshot && len(task.Activity) > 0 {
				instant := task.Activity[len(task.Activity)-1].Time
				if !instant.IsZero() {
					return []string{instant.UTC().Format("2006-01-02T15:04:05.000000000Z")}, true
				}
			}
			for _, original := range inventory.Originals {
				if original.ID != "updated_at" {
					continue
				}
				instant, err := time.Parse(time.RFC3339Nano, detailValue(original.Value))
				if err != nil {
					return nil, true
				}
				return []string{instant.UTC().Format("2006-01-02T15:04:05.000000000Z")}, true
			}
			return nil, false
		}
		key := rule.Key
		switch key {
		case "status":
			key = "state"
		case "due":
			key = "due_date"
		}
		value, allowed := inventory.Common[key]
		raw := detailQueryValues(value)
		if key == "labels" {
			if task.Kind == common.WorkbenchObsidianTasks {
				for i := range raw {
					raw[i] = strings.TrimPrefix(raw[i], "#")
				}
			}
			for _, label := range inventory.LocalLabels {
				raw = append(raw, label.Name)
			}
			if sameSnapshot {
				for _, key := range slices.Sorted(maps.Keys(task.LabelValues)) {
					raw = append(raw, key+":"+task.LabelValues[key])
				}
			}
			allowed = allowed || len(raw) != 0
		}
		return raw, allowed
	case "key_value_label", "label_prefix":
		if rule.Kind == "key_value_label" && sameSnapshot {
			return []string{task.LabelValues[rule.Key]}, true
		}
		value, allowed := inventory.Common["labels"]
		var matches []string
		prefix := rule.Key
		if rule.Kind == "key_value_label" {
			prefix += ":"
		}
		for _, label := range detailQueryValues(value) {
			if suffix, ok := strings.CutPrefix(label, prefix); ok {
				matches = append(matches, suffix)
			}
		}
		return matches, allowed
	}
	return nil, false
}

func detailQueryValues(value protocol.FieldValue) []string {
	if len(value.Value) == 0 || string(value.Value) == "null" {
		return nil
	}
	switch value.Type {
	case protocol.FieldLabels:
		var labels []string
		if json.Unmarshal(value.Value, &labels) == nil {
			return labels
		}
	case protocol.FieldAccounts, protocol.FieldOptions:
		var options []protocol.Option
		if json.Unmarshal(value.Value, &options) == nil {
			values := make([]string, 0, len(options))
			for _, option := range options {
				values = append(values, optionCaption(option))
			}
			return values
		}
	default:
		return []string{detailValue(value)}
	}
	return nil
}

func detailQueryText(kind string, raw []string, zone *time.Location) (string, string) {
	var values []string
	seen := map[string]bool{}
	for _, value := range raw {
		if value = strings.TrimSpace(value); value != "" {
			key := value
			if kind == "single_select" || kind == "multi_select" {
				key = foldQueryOption(value)
			}
			if !seen[key] {
				values = append(values, value)
				seen[key] = true
			}
		}
	}
	if len(values) == 0 {
		return "—", "缺值"
	}
	if kind == "multi_select" {
		return strings.Join(values, ", "), ""
	}
	if len(values) > 1 {
		if kind == "single_select" {
			return "—", "多个不同值"
		}
		return "—", "无效值"
	}
	value := values[0]
	switch kind {
	case "number":
		if !detailQueryDecimal.MatchString(value) {
			return "—", "无效值"
		}
	case "date":
		if date, err := time.Parse(time.DateOnly, value); err == nil && date.Year() > 0 {
			return value, ""
		}
		if date, err := time.Parse(time.RFC3339Nano, value); err == nil {
			local := date.In(zone)
			if local.Year() > 0 && local.Year() <= 9999 {
				return local.Format(time.DateOnly), ""
			}
		}
		return "—", "无效值"
	}
	return value, ""
}
