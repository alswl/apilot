package integrations

import "encoding/json"

type workbenchWireFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type workbenchWireToolCall struct {
	ID       string                    `json:"id"`
	Type     string                    `json:"type"`
	Function workbenchWireFunctionCall `json:"function"`
}

type workbenchWireMessage struct {
	Role       string                  `json:"role"`
	Content    string                  `json:"content"`
	ToolCalls  []workbenchWireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string                  `json:"tool_call_id,omitempty"`
}

type workbenchWireTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

func workbenchAssistantToolSchema(tool WorkbenchBYOKTool) workbenchWireTool {
	schema := workbenchWireTool{Type: "function"}
	schema.Function.Name = tool.Name
	schema.Function.Description = tool.Description
	schema.Function.Parameters = tool.Parameters
	return schema
}

func workbenchAssistantToolAllowed(tools []WorkbenchBYOKTool, name string) bool {
	for _, tool := range tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}
