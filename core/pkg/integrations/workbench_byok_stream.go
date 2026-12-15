package integrations

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const workbenchAssistantCallsPerRound = 4

type workbenchBYOKCompletion struct {
	body      []byte
	text      string
	toolCalls []workbenchWireToolCall
}

type workbenchToolDelta struct {
	Index *int `json:"index"`
	workbenchWireToolCall
}

type workbenchPendingToolCall struct {
	id, name  string
	arguments strings.Builder
}

type workbenchBYOKStream struct {
	text       strings.Builder
	finish     string
	done       bool
	allowTools bool
	calls      [workbenchAssistantCallsPerRound]*workbenchPendingToolCall
}

// parseWorkbenchBYOKStream checks the full bounded stream before Pi sees it.
// A clean EOF alone is not proof that an OpenAI completion finished.
func parseWorkbenchBYOKStream(body []byte) (workbenchBYOKCompletion, error) {
	return parseWorkbenchBYOKResponse(body, false, false)
}

func parseWorkbenchBYOKResponse(body []byte, allowStopOnly, allowTools bool) (workbenchBYOKCompletion, error) {
	var empty workbenchBYOKCompletion
	if len(body) > workbenchBYOKMaxResponse || !utf8.Valid(body) {
		return empty, BYOKInvalidResponse
	}
	lines := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(string(body), "\ufeff"))
	stream := workbenchBYOKStream{allowTools: allowTools}
	var data []string
	var event string
	pendingFrame := false
	for len(lines) != 0 {
		line, rest, terminated := strings.Cut(lines, "\n")
		if !terminated {
			return empty, BYOKInvalidResponse
		}
		lines = rest
		if line == "" {
			if event == "error" || (len(data) != 0 && !stream.consume(strings.Join(data, "\n"))) {
				return empty, BYOKInvalidResponse
			}
			data, event = data[:0], ""
			pendingFrame = false
			continue
		}
		if !strings.HasPrefix(line, ":") {
			pendingFrame = true
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			event = value
		case "data":
			data = append(data, value)
		}
	}
	if (allowStopOnly && pendingFrame) || len(data) != 0 || event == "error" ||
		stream.finish == "" || (!stream.done && !allowStopOnly) {
		return empty, BYOKInvalidResponse
	}
	completion := workbenchBYOKCompletion{body: body, text: strings.TrimSpace(stream.text.String())}
	for _, call := range stream.calls {
		if call == nil {
			continue
		}
		if call.id == "" || call.name == "" || strings.TrimSpace(call.arguments.String()) == "" {
			return empty, BYOKInvalidResponse
		}
		for _, previous := range completion.toolCalls {
			if previous.ID == call.id {
				return empty, BYOKInvalidResponse
			}
		}
		completion.toolCalls = append(completion.toolCalls, workbenchWireToolCall{
			ID: call.id, Type: "function",
			Function: workbenchWireFunctionCall{Name: call.name, Arguments: call.arguments.String()},
		})
	}
	if stream.finish == "stop" && len(completion.toolCalls) == 0 && completion.text != "" ||
		stream.finish == "tool_calls" && len(completion.toolCalls) != 0 {
		return completion, nil
	}
	return empty, BYOKInvalidResponse
}

func (s *workbenchBYOKStream) consume(data string) bool {
	if s.done {
		return false
	}
	if data == "[DONE]" {
		s.done = s.finish != ""
		return s.done
	}
	var chunk struct {
		Type    string           `json:"type"`
		Error   *json.RawMessage `json:"error"`
		Choices *[]struct {
			Index int `json:"index"`
			Delta *struct {
				Role         string               `json:"role"`
				Content      string               `json:"content"`
				ToolCalls    []workbenchToolDelta `json:"tool_calls"`
				FunctionCall *json.RawMessage     `json:"function_call"`
			} `json:"delta"`
			FinishReason *string `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal([]byte(data), &chunk) != nil || chunk.Type == "error" || chunk.Error != nil || chunk.Choices == nil {
		return false
	}
	choices := *chunk.Choices
	if len(choices) == 0 {
		// Some providers send a separate usage frame.
		return true
	}
	choice := choices[0]
	if s.finish != "" || len(choices) != 1 || choice.Index != 0 || choice.Delta == nil {
		return false
	}
	delta := choice.Delta
	if (delta.Role != "" && delta.Role != "assistant") || delta.FunctionCall != nil {
		return false
	}
	for _, call := range delta.ToolCalls {
		if !s.allowTools || !s.addToolDelta(call) {
			return false
		}
	}
	s.text.WriteString(delta.Content)
	if choice.FinishReason == nil {
		return true
	}
	s.finish = *choice.FinishReason
	return s.finish == "stop" || (s.allowTools && s.finish == "tool_calls")
}

func (s *workbenchBYOKStream) addToolDelta(delta workbenchToolDelta) bool {
	if delta.Index == nil || *delta.Index < 0 || *delta.Index >= len(s.calls) ||
		(delta.Type != "" && delta.Type != "function") {
		return false
	}
	call := s.calls[*delta.Index]
	if call == nil {
		call = &workbenchPendingToolCall{}
		s.calls[*delta.Index] = call
	}
	if delta.ID != "" {
		if len(delta.ID) > 128 || (call.id != "" && call.id != delta.ID) {
			return false
		}
		call.id = delta.ID
	}
	if delta.Function.Name != "" {
		if len(delta.Function.Name) > 64 || (call.name != "" && call.name != delta.Function.Name) {
			return false
		}
		call.name = delta.Function.Name
	}
	if call.arguments.Len()+len(delta.Function.Arguments) > 2<<10 {
		return false
	}
	call.arguments.WriteString(delta.Function.Arguments)
	return true
}
