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
	m.devDelegation.config = common.WorkbenchBYOKStatus{
		State: "configured", Provider: "Fixture", Endpoint: "https://provider.example/v1", Model: "fixture-model",
	}
	m.openProviderSettings()
	tester := ui.NewTester(m.settings, 620, 480)
	if m.settingsTab != aiPreferenceTab || m.delegation.model != "fixture-model" || m.delegation.password != "" {
		t.Fatal("the AI tab must load the saved profile without reading the credential into the form")
	}
	click(t, tester, "测试连接")
	if !tester.HasText("推理验证通过") {
		t.Fatal("probe status is missing")
	}
	m.delegation.model = "revised-model"
	m.delegation.password = "unsaved-synthetic-marker"
	click(t, tester, "常规", "AI")
	if m.delegation.model != "revised-model" || m.delegation.password != "" {
		t.Fatal("switching tabs must keep the model draft and discard the credential draft")
	}
	click(t, tester, "保存配置")
	if m.devDelegation.config.Model != "revised-model" {
		t.Fatal("an empty credential field must allow saving an edit to the existing provider")
	}
	m.delegation.model = "unsaved-model"
	m.resetProviderSettings()
	tester = ui.NewTester(m.settings, 620, 480)
	if m.delegation.model != "revised-model" || m.delegation.password != "" {
		t.Fatal("reopening the settings must reload the saved model")
	}
	m.delegation.model = "fixture-rejected"
	click(t, tester, "保存配置", "测试连接")
	if !tester.HasText("凭据无效或不可用") || tester.HasText("synthetic-private-diagnostic") {
		t.Fatal("the failed test must show only the safe diagnostic")
	}
	click(t, tester, "删除配置")
	if m.delegation.provider.State != "configured" {
		t.Fatal("delete should require a separate confirmation")
	}
	click(t, tester, "确认删除")
	if m.delegation.provider.State != "unconfigured" {
		t.Fatal("provider settings must show the unconfigured result")
	}
}
