package services

import (
	"context"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

const assistantToolsPrompt = `# 工具
- task_search 按标题关键词、状态查询任务，每次返回最多 20 条标题和状态。
- 如需按来源查询，先调用 task_sources 获取临时来源编号，再把编号传给 task_search。
- 工具仅可读取。没有匹配结果时说明查询条件，不推断工作台里没有其他任务。`

func (s *Service) prepareWorkbenchAssistant(input common.WorkbenchBYOKRunInput) (workbenchBYOKIntent, error) {
	var empty workbenchBYOKIntent
	if input.DelegationID != "" || input.Intent != "" || input.DesiredState != "" || (input.ObjectID != "" && input.AllowTaskLookup) {
		return empty, common.Err("INVALID_ARGUMENT", "Assistant chat accepts a message history and either an optional task or task lookup approval")
	}
	if len(input.Messages) == 0 || len(input.Messages) > 24 || len(input.Messages)%2 == 0 {
		return empty, common.Err("INVALID_ARGUMENT", "Assistant history must start and end with a user message and contain at most 24 messages")
	}
	messages := make([]integrations.WorkbenchBYOKMessage, 1, len(input.Messages)+1)

	total := 0
	for i, message := range input.Messages {
		role := "user"
		if i%2 != 0 {
			role = "assistant"
		}
		total += len(message.Content)
		if message.Role != role || !utf8.ValidString(message.Content) || strings.TrimSpace(message.Content) == "" || len(message.Content) > 8<<10 || total > 48<<10 {
			return empty, common.Err("INVALID_ARGUMENT", "Assistant history has an invalid role or text length")
		}
		messages = append(messages, integrations.WorkbenchBYOKMessage{Role: role, Content: message.Content})
	}
	settings := s.Settings()
	messages[0] = integrations.WorkbenchBYOKMessage{
		Role:    "system",
		Content: composeAssistantPrompt(settings.AssistantSystemPrompt, input.Messages[len(input.Messages)-1].Content, input.AllowTaskLookup),
	}
	intent := workbenchBYOKIntent{input: common.WorkbenchBYOKRunInput{Purpose: input.Purpose}}
	intent.assistant.Messages = messages
	if input.AllowTaskLookup {
		intent.assistant.Tools = workbenchAssistantToolSchemas
		intent.assistant.ToolHandler = s.workbenchAssistantToolHandler()
	}
	if input.ObjectID == "" {
		return intent, nil
	}
	contextJSON, fields, version, err := s.workbenchAssistantContext(input.ObjectID)
	if err != nil {
		return empty, err
	}
	if contextJSON != "" {
		messages[0].Content += "\nTask context (JSON data):\n" + contextJSON
		intent.assistantFields = fields
		intent.assistant.Check = func(ctx context.Context) bool {
			current, _, currentVersion, err := s.workbenchAssistantContext(input.ObjectID)
			return ctx.Err() == nil && err == nil && current == contextJSON && version == currentVersion
		}
	} else {
		messages[0].Content += "\n本轮没有可披露的选中任务快照。根据已提供材料回答，缺少关键任务事实时请用户补充。"
	}
	return intent, nil
}

func (s *Service) workbenchAssistantContext(id string) (string, []string, int64, error) {
	task, err := s.WorkbenchTask(id)
	if err != nil {
		return "", nil, 0, err
	}
	if task.Kind != common.WorkbenchObsidianTasks {
		return "", nil, 0, nil
	}
	connection, err := s.workbenchObsidianConnection(task.ConnectionID)
	if err != nil {
		return "", nil, 0, err
	}
	note := task.NativeFields["path"]
	if task.SourceVerificationPending || task.ConnectionVersion != connection.Version || connection.ParentConnectionID != "" ||
		!assistantObsidianNoteInScope(note, connection.Scope) || !validWorkbenchState(task.State) {
		return "", nil, 0, common.Err("FORBIDDEN", "Task context is outside the approved disclosure scope")
	}
	line, err := strconv.Atoi(task.NativeFields["line"])
	if err != nil || line < 1 {
		return "", nil, 0, common.Err("FORBIDDEN", "Task source location could not be verified")
	}
	projection, fields := assistantTaskProjection(task.Title, task.State, path.Base(note)+":"+strconv.Itoa(line))
	return projection, fields, connection.Version, nil
}

func assistantObsidianNoteInScope(note, scope string) bool {
	scope = path.Clean(scope)
	return note != "" && !path.IsAbs(note) && path.Clean(note) == note && note != ".." && !strings.HasPrefix(note, "../") &&
		!strings.ContainsAny(note, "\\:") && (scope == "." || strings.HasPrefix(note, scope+"/"))
}

func cleanAssistantText(s string, limit int) string {
	if len(s) > limit {
		for limit > 0 && !utf8.RuneStart(s[limit]) {
			limit--
		}
		s = s[:limit]
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s))
}

func assistantTaskProjection(title, state, location string) (string, []string) {
	values := map[string]string{"title": cleanAssistantText(title, 4<<10), "state": state, "source_location": cleanAssistantText(location, 4<<10)}
	fields := slices.Sorted(maps.Keys(values))
	data, _ := json.Marshal(values)
	for len(data) > 4<<10 {
		key := "title"
		if len(values["source_location"]) > len(values[key]) {
			key = "source_location"
		}
		value := values[key]
		_, size := utf8.DecodeLastRuneInString(value)
		values[key] = value[:len(value)-size]
		data, _ = json.Marshal(values)
	}
	return string(data), fields
}
