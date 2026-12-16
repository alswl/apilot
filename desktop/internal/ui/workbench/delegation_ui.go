package workbench

import (
	"fmt"
	"strings"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

func (m *mockup) delegationTrigger(c *ui.Context, task sourceObject) {
	d := &m.delegation
	if !m.canDelegateTask(task) && d.tasks[task.ID] == nil {
		return
	}
	button := components.IconToggle(c, "sparkles", tr("委托任务"), d.active == task.ID)
	if d.returnFocus == task.ID {
		button.Focus()
		d.returnFocus = ""
	}
	if button.Clicked() {
		if d.active == task.ID {
			m.hideDelegation()
		} else {
			m.showDelegation(task)
		}
		c.Invalidate()
	}
}

func taskActionLabel(state string) string {
	if state == "done" {
		return tr("完成任务")
	}
	if state == "open" {
		return tr("重开任务")
	}
	return tr("未知")
}

func taskFactLabel(state string) string {
	switch state {
	case "done":
		return tr("已完成")
	case "open":
		return tr("待处理")
	default:
		return tr("未知")
	}
}

func (m *mockup) delegationPanel(c *ui.Context, task sourceObject) {
	d := &m.delegation
	s := d.tasks[task.ID]
	if d.active != task.ID || s == nil {
		return
	}
	components.Panel(c, func() {
		ui.Row(c.Key("heading")).FillWidth().AlignItems(ui.Center).Children(func() {
			components.Heading(c, tr("委托任务"))
			ui.Spacer(c).Grow(1)
			if components.IconButton(c.Key("refresh"), "arrow.clockwise", tr("刷新委托"), d.refreshing).Clicked() {
				m.refreshDelegation()
			}
			if components.IconButton(c.Key("close"), "xmark", tr("关闭委托"), false).Clicked() {
				m.hideDelegation()
				c.Invalidate()
			}
		})
		components.PropertyRow(c.Key("source-state"), tr("工作台来源状态"), m.taskStateLabel(task))
		if s.problem != "" {
			components.Muted(c.Key("problem"), delegationProblem(s.problem))
		}
		ui.Column(c.Key("proposal")).FillWidth().Gap(6).Children(func() { m.delegationProposalView(c, task, s) })
		ui.Column(c.Key("run")).FillWidth().Gap(6).Children(func() { m.delegationRunView(c, s) })
		if proposalBlocksIntent(s.result) || awaitingProposal(s) {
			return
		}
		m.delegationComposer(c.Key("compose"), task, s)

	})
}

func (m *mockup) delegationComposer(c *ui.Context, task sourceObject, s *taskDelegation) {
	d := &m.delegation
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if d.provider.State != "configured" {
			components.Muted(c.Key("setup"), tr("请先配置提供商。"))
			if components.Action(c.Key("setup-button"), tr("配置提供商")).Clicked() {
				m.openProviderSettings()
				c.Invalidate()
			}
			return
		}
		components.PropertyRow(c.Key("provider"), tr("目标提供商"), d.provider.Provider)
		components.Muted(c.Key("egress"), tr("发送仅授权本次使用受控意图和任务状态。"))
		enabled := m.canDelegateTask(task) && !s.busy && !d.inferenceActive()
		input := ui.TextInput(c.Key("intent"), &s.intent).FillWidth().Label(tr("简短意图")).
			Placeholder(tr("例如：请重开这项任务")).Disabled(!enabled)
		m.keyboard.editingText = m.keyboard.editingText || input.Focused()
		if d.focusInput {
			if enabled {
				input.Focus()
			}
			d.focusInput = false
		}
		send := func() { m.startShortIntent(task, s); c.Invalidate() }
		input.OnSubmit(send)
		ui.Row(c.Key("send-actions")).Wrap().Gap(8).Children(func() {
			if components.Action(c.Key("send"), tr("发送委托")).Disabled(!enabled || s.intent == "").Clicked() {
				send()
			}
			if s.run.Status == "running" && components.Action(c.Key("stop"), tr("停止推理")).Disabled(s.busy).Clicked() {
				m.cancelDelegationRun(s)
			}
		})
	})
}

func (m *mockup) delegationRunView(c *ui.Context, s *taskDelegation) {
	switch s.run.Status {
	case "running", "cancelling":
		components.Muted(c.Key("running"), tr("提供商推理中"))
	case "failed", "timed_out":
		components.Muted(c.Key("failed"), providerDiagnostic(s.run.Code))
	case "cancelled":
		components.Muted(c.Key("cancelled"), tr("推理已取消"))
	case "needs_input":
		components.Heading(c.Key("question"), tr("要完成还是重开这项任务？"))
		ui.Row(c.Key("options")).Wrap().Gap(8).Children(func() {
			for _, option := range []struct{ id, label, intent string }{
				{"done", tr("完成任务"), "Complete this task."},
				{"open", tr("重开任务"), "Please reopen this task."},
			} {
				if components.Action(c.Key(option.id), option.label).Disabled(s.busy).Clicked() {
					s.intent = option.intent
					m.delegation.focusInput = true
					c.Invalidate()
				}
			}
		})
	}
	if audit := s.run.Audit; audit != nil {
		components.PropertyRow(c.Key("sent-provider"), tr("本次目标提供商"), audit.Provider)
		components.PropertyRow(c.Key("read"), tr("读取字段：任务状态"), taskFactLabel(audit.ObservedState))
	}
}

func (m *mockup) delegationProposalView(c *ui.Context, task sourceObject, s *taskDelegation) {
	p := s.result.Proposal
	if p.ID == "" {
		return
	}
	components.Heading(c.Key("heading"), tr("操作提案"))
	impact := tr("低影响")
	if p.Impact != "low" {
		impact = tr("需确认")
		if p.Decision == "host_confirmed" {
			impact = tr("已确认")
		}
	}
	components.Muted(c.Key("scope"), fmt.Sprintf(tr("%s · 同一委托累计 %d 次写入"), impact, p.CumulativeWrites))
	for _, item := range p.Items {
		ui.Column(c.Key(item.RequestID)).FillWidth().Gap(6).Children(func() {
			cc := c
			target := tr("其他对象")
			if item.Action.ObjectID == task.ID {
				target = m.sourceText(task.Title)
			}
			components.PropertyRow(cc.Key("action"), taskActionLabel(item.Action.State), target)
			components.Muted(cc.Key("transition"), taskFactLabel(item.Before)+" → "+taskFactLabel(item.Action.State))
			if item.Reversible && p.Status == "review" {
				components.Muted(cc.Key("reversible"), tr("支持提出恢复"))
			}
			for _, result := range s.result.Outcomes {
				if result.RequestID == item.RequestID && result.Status != "not_started" {
					m.delegationOutcome(cc, s, item, result)
				}
			}
		})
	}
	switch p.Status {
	case "cancelled":
		components.Muted(c.Key("cancelled"), tr("提案已取消，未执行此提案的写入。"))
	case "review":
		if strings.HasPrefix(p.Reason, "Source changed since the verified write") {
			components.Muted(c.Key("recovery-drift"), tr("来源自上次回读后已变化，请核对当前与拟恢复状态。"))
		}
		stale := p.ReviewStale || s.problem == "stale" || s.problem == "conflict" || (p.ExpiresAt.IsZero() || !time.Now().Before(p.ExpiresAt))
		if stale {
			components.Muted(c.Key("stale"), tr("审查范围或有效期已变化，请重新审查。"))
		}
		ui.Row(c.Key("decision")).Wrap().Gap(8).Children(func() {
			if components.Confirm(c.Key("confirm"), tr("确认写入")).Disabled(s.busy || stale || !m.canDelegateTask(task)).Clicked() {
				m.actOnDelegation(s, "workbench.agent.decide", map[string]any{"digest": p.Digest, "approve": true})
			}
			if components.Action(c.Key("cancel"), tr("取消提案")).Disabled(s.busy).Clicked() {
				m.actOnDelegation(s, "workbench.agent.decide", map[string]any{"digest": p.Digest, "approve": false})
			}
			if stale && components.Action(c.Key("revise"), tr("重新审查")).Disabled(s.busy).Clicked() {
				actions := make([]common.WorkbenchAgentStateAction, 0, len(p.Items))
				for _, item := range p.Items {
					actions = append(actions, item.Action)
				}
				m.actOnDelegation(s, "workbench.agent.revise", map[string]any{"digest": p.Digest, "actions": actions})
			}
		})
	}
}

func (m *mockup) delegationOutcome(c *ui.Context, s *taskDelegation, item common.WorkbenchAgentControlItem, outcome common.WorkbenchAgentControlOutcome) {
	label := tr("结果待核")
	switch outcome.Status {
	case "succeeded":
		label = tr("已写入并从来源回读")
	case "failed":
		label = tr("写入失败")
	}
	components.Muted(c.Key("status"), label)
	if outcome.Status == "pending_verification" && components.Action(c.Key("reconcile"), tr("从来源核对")).Disabled(s.busy).Clicked() {
		m.actOnDelegation(s, "workbench.agent.reconcile", nil)
	}
	if outcome.Status == "succeeded" && item.Reversible && components.Action(c.Key("recover"), tr("提出恢复")).Disabled(s.busy).Clicked() {
		m.actOnDelegation(s, "workbench.agent.recover", map[string]string{"request_id": item.RequestID, "recovery_id": item.RequestID + "-recover"})
	}
}

func delegationProblem(code string) string {
	switch code {
	case "access":
		return tr("此操作无权执行。")
	case "stale", "conflict":
		return tr("来源或操作范围已变化。")
	case "input":
		return tr("请检查输入和配置。")
	default:
		return tr("暂时无法读取宿主状态，请刷新后重试。")
	}
}
