package services

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

var workbenchAssistantToolSchemas = []integrations.WorkbenchBYOKTool{
	{Name: "task_sources", Description: "List workbench source types with numbered references valid for this request.",
		Parameters: json.RawMessage(`{"type":"object","additionalProperties":false}`)},
	{Name: "task_search", Description: "Search visible workbench tasks. Returns only titles and states.",
		Parameters: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"source_ref":{"type":"integer","minimum":1,"maximum":50,"description":"Reference from task_sources; omit to search all available sources."},"state":{"type":"string","enum":["open","in_progress","done","cancelled","unknown"]},"keyword":{"type":"string","maxLength":200,"description":"Case-insensitive literal substring of the disclosed title."},"limit":{"type":"integer","minimum":1,"maximum":20}},"required":["limit"]}`)},
}

func (s *Service) workbenchAssistantToolHandler() integrations.WorkbenchBYOKToolHandler {
	var sources []common.WorkbenchQueryScope
	return func(ctx context.Context, name string, arguments json.RawMessage) (json.RawMessage, []string, error) {
		store, ok := s.store.(workbenchQueryStore)
		if !ok {
			return nil, nil, common.Err("INTERNAL", "Workbench query storage unavailable")
		}
		switch name {
		case "task_sources":
			if err := decodeAssistantToolArguments(arguments, &struct{}{}); err != nil {
				return nil, nil, err
			}
			if sources == nil {
				_, available, _, err := store.WorkbenchQuerySnapshot(ctx, true)
				if err != nil {
					return nil, nil, err
				}
				sources = append([]common.WorkbenchQueryScope{}, available[:min(50, len(available))]...)
			}
			type item struct {
				Ref  int    `json:"source_ref"`
				Kind string `json:"source_type"`
			}
			items := make([]item, 0, len(sources))
			for i, source := range sources {
				kind := source.Kind
				switch kind {
				case common.WorkbenchLocal, common.WorkbenchObsidianTasks, common.WorkbenchGitHubIssues, common.WorkbenchGitHubRepository:
				default:
					kind = "connector"
				}
				items = append(items, item{Ref: i + 1, Kind: kind})
			}
			if len(items) == 0 {
				return json.RawMessage(`[]`), nil, nil
			}
			data, err := json.Marshal(items)
			return data, []string{"tool_results[].source_ref", "tool_results[].source_type"}, err
		case "task_search":
			return workbenchAssistantTaskSearch(ctx, store, arguments, sources)
		default:
			return nil, nil, common.Err("INVALID_ARGUMENT", "Unknown assistant tool")
		}
	}
}

func decodeAssistantToolArguments(arguments json.RawMessage, out any) error {
	raw := bytes.TrimSpace(arguments)
	if len(raw) > 0 && raw[0] == '{' && json.Valid(raw) {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(out) == nil {
			return nil
		}
	}
	return common.Err("INVALID_ARGUMENT", "Invalid assistant tool arguments")
}

func workbenchAssistantTaskSearch(ctx context.Context, store workbenchQueryStore, arguments json.RawMessage, sources []common.WorkbenchQueryScope) (json.RawMessage, []string, error) {
	var input struct {
		SourceRef *int   `json:"source_ref"`
		State     string `json:"state"`
		Keyword   string `json:"keyword"`
		Limit     int    `json:"limit"`
	}
	if err := decodeAssistantToolArguments(arguments, &input); err != nil {
		return nil, nil, err
	}
	if input.Limit < 1 || input.Limit > 20 || utf8.RuneCountInString(input.Keyword) > 200 ||
		(input.State != "" && !validWorkbenchState(input.State)) {
		return nil, nil, common.Err("INVALID_ARGUMENT", "Invalid task search filters")
	}
	var selected common.WorkbenchQueryScope
	if input.SourceRef != nil {
		ref := *input.SourceRef
		if ref < 1 || ref > len(sources) {
			return nil, nil, common.Err("INVALID_ARGUMENT", "Unknown assistant source reference")
		}
		selected = sources[ref-1]
	}
	_, available, tasks, err := store.WorkbenchQuerySnapshot(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	eligible := make(map[string]common.WorkbenchQueryScope, len(available))
	for _, source := range available {
		if selected.ID == "" || (source.ID == selected.ID && source.Version == selected.Version &&
			source.AuthorizationGeneration == selected.AuthorizationGeneration && source.AccountID == selected.AccountID) {
			eligible[source.ID] = source
		}
	}
	type item struct {
		Title string `json:"title"`
		State string `json:"state"`
	}
	items := make([]json.RawMessage, 0, input.Limit)
	size := 2 // Array brackets.
	keyword := strings.ToLower(strings.TrimSpace(input.Keyword))
	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		source, ok := eligible[task.ConnectionID]
		if !ok || task.SourceVerificationPending ||
			(task.Kind == common.WorkbenchObsidianTasks && !assistantObsidianNoteInScope(task.NativeFields["path"], source.Scope)) ||
			(input.State != "" && input.State != task.State) || !validWorkbenchState(task.State) {
			continue
		}
		title := cleanAssistantText(task.Title, 200)
		if !strings.Contains(strings.ToLower(title), keyword) {
			continue
		}
		data, err := json.Marshal(item{Title: title, State: task.State})
		if err != nil {
			return nil, nil, err
		}
		size += len(data) + 1 // Allow one comma per item.
		if size > integrations.WorkbenchBYOKMaxToolResult {
			break
		}
		items = append(items, data)
		if len(items) == input.Limit {
			break
		}
	}
	if len(items) == 0 {
		return json.RawMessage(`[]`), nil, nil
	}
	data, err := json.Marshal(items)
	return data, []string{"tool_results[].title", "tool_results[].state"}, err
}
