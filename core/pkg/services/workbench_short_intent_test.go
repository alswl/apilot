package services

import "testing"

func TestWorkbenchEverydayReopenIntent(t *testing.T) {
	for _, sentence := range []string{"Please reopen this task.", "请重新打开这个任务。"} {
		t.Run(sentence, func(t *testing.T) {
			if state := workbenchIntentState(sentence); state != "open" {
				t.Fatalf("explicit reopen was rejected: resolved state = %q", state)
			}
		})
	}
}

func TestWorkbenchShortIntentGrammar(t *testing.T) {
	for _, tt := range []struct{ sentence, state string }{
		{"The work is finished; update this task.", "done"},
		{"There is still work left; update this task.", "open"},
		{"  Could you mark this task as done?  ", "done"},
		{"Please re-open it.", "open"},
		{"请把这项任务标记为已完成。", "done"},
		{"麻烦帮我重开该任务！", "open"},
		{"请将此任务重新打开。", "open"},
		{"请完成任务。", "done"},
		{"Complete the selected task", "done"},
		{"Reopen the selected task", "open"},
		{"重开选中的任务", "open"},
		{"完成选中的任务", "done"},
		{"", ""},
		{"Update this task.", ""},
		{"Open this task again.", ""},
		{"Reopen this task?", ""},
		{"Should I reopen the task?", ""},
		{"Complete and reopen this task.", ""},
		{"Please don't reopen this task.", ""},
		{"Please reopen the other task.", ""},
		{"Please reopen this task and email the owner.", ""},
		{"Please reopen this task: /private/note.md", ""},
		{"Please reopen this task.\nCustomer notes follow.", ""},
		{"请重新打开这项任务并删除附件。", ""},
		{"不要重开这项任务。", ""},
		{"请重开这张私人账单。", ""},
	} {
		if state := workbenchIntentState(tt.sentence); state != tt.state {
			t.Errorf("intent %q: got %q, want %q", tt.sentence, state, tt.state)
		}
	}
}
