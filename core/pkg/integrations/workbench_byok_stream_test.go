package integrations

import (
	"strings"
	"testing"
)

func TestWorkbenchBYOKCompletionStream(t *testing.T) {
	const content = `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"Connection "},"finish_reason":null}]}` + "\n\n"
	const stop = `data: {"choices":[{"index":0,"delta":{"content":"ready."},"finish_reason":"stop"}],"usage":{"completion_tokens":3}}` + "\n\n"
	const done = "data: [DONE]\n\n"
	const usage = `data: {"choices":[],"usage":{"completion_tokens":3}}` + "\n\n"
	for _, tc := range []struct {
		name string
		data string
		want string
	}{
		{"text and usage at stop", content + stop + done, "Connection ready."},
		{"separate usage, BOM, CRLF and comment", "\ufeff" + strings.ReplaceAll(": heartbeat\n\n"+content+stop+usage+done, "\n", "\r\n"), "Connection ready."},
		{"multiline SSE event", strings.Replace(content, `"finish_reason":null`, "\ndata: \"finish_reason\":null", 1) + stop + done, "Connection ready."},
		{"empty", "", ""},
		{"empty stream with done", done, ""},
		{"empty content", strings.Replace(stop, "ready.", "  ", 1) + done, ""},
		{"reasoning only", strings.Replace(stop, `"content":"ready."`, `"reasoning_content":"inference"`, 1) + done, ""},
		{"provider error after text", content + "data: {\"error\":{\"message\":\"synthetic error\"},\"choices\":[]}\n\n" + stop + done, ""},
		{"SSE error event", content + "event: error\n" + stop + done, ""},
		{"truncated before done", content + stop, ""},
		{"truncated done frame", content + stop + "data: [DONE]\n", ""},
		{"done without stop", content + done, ""},
		{"token limit reached", content + strings.Replace(stop, `"stop"`, `"length"`, 1) + done, ""},
		{"invalid JSON", content + "data: {\n\n" + stop + done, ""},
		{"unexpected tool call", strings.Replace(content, `"content":"Connection "`, `"tool_calls":[{"id":"fixture-tool"}],"content":"Connection "`, 1) + stop + done, ""},
		{"extra content after done", content + stop + done + content, ""},
		{"oversized", strings.Repeat(" ", workbenchBYOKMaxResponse+1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			completion, err := parseWorkbenchBYOKStream([]byte(tc.data))
			if tc.want == "" {
				if err != BYOKInvalidResponse {
					t.Fatalf("invalid response should be rejected: %v", err)
				}
				return
			}
			if err != nil || completion.text != tc.want || string(completion.body) != tc.data {
				t.Fatalf("valid stream was not delivered verbatim: %v", err)
			}
		})
	}
}

func TestWorkbenchAssistantStream(t *testing.T) {
	const delta = `data: {"choices":[{"delta":{"content":"你好"},"finish_reason":"stop"}]}` + "\n\n"
	const usage = `data: {"choices":[],"usage":{"completion_tokens":2}}` + "\n\n"
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"stop only", delta, true},
		{"stop and usage", delta + usage, true},
		{"stop and done", delta + "data: [DONE]\n\n", true},
		{"stop frame truncated", strings.TrimSuffix(delta, "\n"), false},
		{"usage frame truncated", delta + strings.TrimSuffix(usage, "\n"), false},
		{"missing stop", strings.Replace(delta, `"stop"`, "null", 1), false},
		{"tools", strings.Replace(delta, `"content":`, `"function_call":{"name":"fixture"},"content":`, 1), false},
		{"provider error", delta + "event: error\n\n", false},
		{"invalid utf8", strings.Replace(delta, "你好", "\xff", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseWorkbenchBYOKResponse([]byte(tc.body), true, false)
			if tc.ok {
				if err != nil || got.text != "你好" {
					t.Fatalf("reply %q, error %v", got.text, err)
				}
			} else if err != BYOKInvalidResponse || got.text != "" {
				t.Fatalf("unexpected completion: %q %v", got.text, err)
			}
		})
	}
}
