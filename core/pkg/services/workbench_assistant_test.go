package services

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/alswl/apilot/core/pkg/common"
)

func TestWorkbenchAssistantValidation(t *testing.T) {
	valid := strings.Repeat("界", 2730) + "ab"
	service := &Service{settings: common.Settings{AssistantSystemPrompt: "Fixture instructions"}}
	for _, tc := range []struct {
		name     string
		messages []common.AssistantMessage
		ok       bool
	}{
		{"byte boundary", []common.AssistantMessage{{Role: "user", Content: valid}}, true},
		{"over byte boundary", []common.AssistantMessage{{Role: "user", Content: valid + "c"}}, false},
		{"wrong role", []common.AssistantMessage{{Role: "system", Content: "fixture"}}, false},
		{"invalid utf8", []common.AssistantMessage{{Role: "user", Content: "\xff"}}, false},
		{"blank", []common.AssistantMessage{{Role: "user", Content: "　"}}, false},
		{"ends on assistant", []common.AssistantMessage{{Role: "user", Content: "one"}, {Role: "assistant", Content: "two"}}, false},
		{"roles alternate", []common.AssistantMessage{{Role: "user", Content: "one"}, {Role: "user", Content: "two"}, {Role: "user", Content: "three"}}, false},
		{"empty", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			intent, err := service.prepareWorkbenchAssistant(common.WorkbenchBYOKRunInput{Purpose: "assistant_chat", Messages: tc.messages})
			if (err == nil) != tc.ok {
				t.Fatalf("validation error: %v", err)
			}
			if tc.ok {
				tc.messages[0].Content = "changed"
				if intent.assistant.Messages[1].Content != valid || !strings.Contains(intent.assistant.Messages[0].Content, "Fixture instructions") {
					t.Fatal("request snapshot differs")
				}
			}
		})
	}
	for _, count := range []int{7, 25} {
		messages := make([]common.AssistantMessage, count)
		for i := range messages {
			messages[i] = common.AssistantMessage{Role: []string{"user", "assistant"}[i%2], Content: valid}
			if count == 25 {
				messages[i].Content = "fixture"
			}
		}
		if _, err := service.prepareWorkbenchAssistant(common.WorkbenchBYOKRunInput{Purpose: "assistant_chat", Messages: messages}); err == nil {
			t.Fatalf("accepted oversized history with %d messages", count)
		}
	}
}

func TestWorkbenchAssistantProjection(t *testing.T) {
	encoded, fields := assistantTaskProjection(strings.Repeat("界", 1600)+"\n", "open", "fixture.md:2")
	var got map[string]string
	if len(encoded) > 4096 || !utf8.ValidString(encoded) || json.Unmarshal([]byte(encoded), &got) != nil ||
		len(got) != 3 || got["state"] != "open" || got["source_location"] != "fixture.md:2" || strings.ContainsRune(got["title"], '�') {
		t.Fatal("invalid bounded projection")
	}
	for _, field := range fields {
		if _, ok := got[field]; !ok {
			t.Fatalf("audit field %q missing", field)
		}
	}
}
