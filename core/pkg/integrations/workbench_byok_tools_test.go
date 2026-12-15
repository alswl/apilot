package integrations

import "testing"

func TestWorkbenchAssistantStreamToolCalls(t *testing.T) {
	const body = `data: {"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"task_search","arguments":"{\"limit\":"}}]}}]}` + "\n\n" +
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"3}"}}]}}]}` + "\n\n" +
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n"
	completion, err := parseWorkbenchBYOKResponse([]byte(body), true, true)
	if err != nil || len(completion.toolCalls) != 1 {
		t.Fatalf("unexpected tool completion: %+v %v", completion, err)
	}
	call := completion.toolCalls[0]
	if call.ID != "call_1" || call.Function.Name != "task_search" || call.Function.Arguments != `{"limit":3}` {
		t.Fatalf("unexpected call: %+v", call)
	}
}

func TestWorkbenchAssistantStreamRejectsMalformedTools(t *testing.T) {
	for name, body := range map[string]string{
		"missing index":       `data: {"choices":[{"delta":{"tool_calls":[{"id":"fixture","function":{"name":"task_sources","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}` + "\n\n",
		"out of bounds index": `data: {"choices":[{"delta":{"tool_calls":[{"index":4,"id":"fixture","function":{"name":"task_sources","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}` + "\n\n",
		"duplicate ID":        `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"fixture","function":{"name":"task_sources","arguments":"{}"}},{"index":1,"id":"fixture","function":{"name":"task_sources","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}` + "\n\n",
		"missing stop":        `data: {"choices":[{"index":0,"delta":{"content":"hi"}}]}` + "\n\n",
		"tools no calls":      `data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n",
		"length":              `data: {"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"length"}]}` + "\n\n",
		"truncated":           `data: {"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"stop"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseWorkbenchBYOKResponse([]byte(body), true, true); err != BYOKInvalidResponse {
				t.Fatalf("expected invalid response, got %v", err)
			}
		})
	}
}
