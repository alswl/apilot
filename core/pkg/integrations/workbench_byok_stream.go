package integrations

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

type workbenchBYOKCompletion struct {
	body []byte
	text string
}

type workbenchBYOKStream struct {
	text    strings.Builder
	stopped bool
	done    bool
}

// parseWorkbenchBYOKStream checks the full bounded stream before Pi sees it.
// A clean EOF alone is not proof that an OpenAI completion finished.
func parseWorkbenchBYOKStream(body []byte) (workbenchBYOKCompletion, error) {
	return parseWorkbenchBYOKStreamWithStop(body, false)
}

func parseWorkbenchBYOKStreamWithStop(body []byte, allowStopOnly bool) (workbenchBYOKCompletion, error) {
	var empty workbenchBYOKCompletion
	if len(body) > workbenchBYOKMaxResponse || !utf8.Valid(body) {
		return empty, BYOKInvalidResponse
	}
	lines := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(string(body), "\ufeff"))
	var stream workbenchBYOKStream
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
	text := strings.TrimSpace(stream.text.String())
	if (allowStopOnly && pendingFrame) || len(data) != 0 || event == "error" || (!stream.done && !(allowStopOnly && stream.stopped)) || text == "" {
		return empty, BYOKInvalidResponse
	}
	return workbenchBYOKCompletion{body: body, text: text}, nil
}

func (s *workbenchBYOKStream) consume(data string) bool {
	if s.done {
		return false
	}
	if data == "[DONE]" {
		s.done = s.stopped
		return s.done
	}
	var chunk struct {
		Type    string           `json:"type"`
		Error   *json.RawMessage `json:"error"`
		Choices *[]struct {
			Index int `json:"index"`
			Delta *struct {
				Role         string            `json:"role"`
				Content      string            `json:"content"`
				ToolCalls    []json.RawMessage `json:"tool_calls"`
				FunctionCall *json.RawMessage  `json:"function_call"`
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
	if s.stopped || len(choices) != 1 || choice.Index != 0 || choice.Delta == nil {
		return false
	}
	delta := choice.Delta
	if (delta.Role != "" && delta.Role != "assistant") || len(delta.ToolCalls) != 0 || delta.FunctionCall != nil {
		return false
	}
	s.text.WriteString(delta.Content)
	if choice.FinishReason == nil {
		return true
	}
	s.stopped = *choice.FinishReason == "stop"
	return s.stopped
}
