package workbench

import (
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

func TestDevWorkbenchDelegationFlow(t *testing.T) {
	m := newDevDelegationScenario()
	obj := &m.objects[0]
	f := m.devDelegation
	s := m.delegation.tasks[obj.ID]
	m.changeProvider("workbench.byok.save", common.WorkbenchBYOKConfigInput{Provider: "Fixture", Endpoint: "https://provider.example/v1", Model: "fixture-model"})
	tester := ui.NewTester(func(c *ui.Context) { m.delegationPanel(c, *obj) }, 500, 640)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	s.intent = "Update this task."
	tester.Frame()
	click("发送委托")
	if !tester.HasText("要完成还是重开这项任务？") || f.writes != 0 {
		t.Fatalf("ambiguous intent must leave the source unchanged, run = %s", s.run.Status)
	}
	click("完成任务")
	if s.intent != "Complete this task." || f.writes != 0 {
		t.Fatal("clarification option must only fill the user's draft")
	}
	click("发送委托")
	if !tester.HasText("已写入并从来源回读") || f.writes != 1 || obj.State != "done" {
		t.Fatalf("low-impact result missing: writes=%d state=%s", f.writes, obj.State)
	}
	s.intent = "请重开这项任务。"
	tester.Frame()
	click("发送委托")
	if !tester.HasText("需确认 · 同一委托累计 2 次写入") || f.writes != 1 || obj.State != "done" {
		t.Fatal("second action must show cumulative scope and previous readback")
	}
	click("取消提案")
	if !tester.HasText("提案已取消，未执行此提案的写入。") || f.writes != 1 || obj.State != "done" {
		t.Fatal("cancelling the proposal must preserve source state")
	}
	click("发送委托")
	click("确认写入")
	if !tester.HasText("已写入并从来源回读") || f.writes != 2 || obj.State != "open" {
		t.Fatal("confirmation must show the host result and source readback")
	}
	click("提出恢复")
	if !tester.HasText("需确认 · 同一委托累计 3 次写入") || f.writes != 2 || obj.State != "open" {
		t.Fatal("recovery is a newly reviewed operation")
	}
	click("确认写入")
	if !tester.HasText("已写入并从来源回读") || f.writes != 3 || obj.State != "done" {
		t.Fatal("recovery must show readback after host confirmation")
	}
}

func TestDevWorkbenchDelegationProvider(t *testing.T) {
	m := newDevDelegationScenario()
	m.openProviderSettings()
	m.delegation.providerID = "Fixture"
	m.delegation.endpoint = "https://provider.example/v1"
	m.delegation.model = "fixture-model"
	tester := ui.NewTester(m.providerDialog, 680, 580)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	click("保存配置")
	if m.delegation.provider.State != "configured" {
		t.Fatal("saved config did not reach the redacted provider state")
	}
	click("测试连接")
	if !tester.HasText("推理验证通过") {
		t.Fatal("probe status is missing")
	}
	click("删除配置")
	if m.delegation.provider.State != "configured" {
		t.Fatal("delete should require a separate confirmation")
	}
	click("确认删除")
	if m.delegation.provider.State != "unconfigured" {
		t.Fatal("provider settings must show the unconfigured result")
	}
	tester.TypeKey(0, ui.KeyEscape, "")
	tester.Frame()
	if m.delegation.settingsOpen {
		t.Fatal("Escape must dismiss the provider editor")
	}
}
