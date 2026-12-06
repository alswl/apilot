package common

import (
	"maps"
	"slices"
	"strings"
)

// EffectiveLabels returns the exact labels shared by Task queries and label filters.
func (task WorkbenchTask) EffectiveLabels() []string {
	var labels []string
	seen := make(map[string]bool)
	add := func(label string) {
		label = strings.TrimSpace(label)
		if label != "" && !seen[label] {
			seen[label] = true
			labels = append(labels, label)
		}
	}
	for _, label := range task.Labels {
		if task.Kind == WorkbenchObsidianTasks {
			label = strings.TrimPrefix(label, "#")
		}
		add(label)
	}
	for _, label := range task.WorkbenchLabels {
		add(label.Name)
	}
	for _, key := range slices.Sorted(maps.Keys(task.LabelValues)) {
		add(key + ":" + task.LabelValues[key])
	}
	return labels
}
