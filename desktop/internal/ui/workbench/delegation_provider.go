package workbench

import (
	"fmt"
	"strings"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

func providerDiagnostic(code string) string {
	switch code {
	case "runtime_unavailable":
		return tr("Pi 运行时不可用。请验证或重新安装签名的 Apilot App。")
	case "credential_invalid", "credential_unavailable":
		return tr("凭据无效或不可用，请更新后重试。")
	case "timed_out":
		return tr("提供商请求超时。")
	case "invalid_response":
		return tr("提供商未返回可验证的推理结果。")
	default:
		return tr("推理未完成，请检查配置和连接。")
	}
}

func (m *mockup) openProviderSettings() {
	m.settingsTab = aiPreferenceTab
	d := &m.delegation
	d.settingsAssistantEntry = assistantEntry{}
	if m.win != nil {
		d.settingsReturnFocus = true
		m.openSettings()
		m.preferences.Invalidate()
	}
}

func (m *mockup) resetProviderSettings() {
	d := &m.delegation
	d.settingsLoaded, d.settingsLoading, d.confirmRemoval = false, false, false
	d.password, d.providerError = "", ""
}

func (m *mockup) providerStatus(c *ui.Context) {
	if m.delegationCaller() == nil {
		return
	}
	d := &m.delegation
	label := tr("提供商设置")
	if hasProviderConfig(d.provider) {
		state := tr("等待发送")
		if d.provider.State == "credential_invalid" {
			state = tr("推理失败")
		}
		if d.inferenceActive() {
			state = tr("推理中")
		} else if r := d.provider.LatestRun; r != nil {
			switch r.Status {
			case "failed", "timed_out":
				state = tr("推理失败")
			case "succeeded":
				state = tr("推理完成")
			case "needs_input":
				state = tr("待澄清")
			case "cancelled":
				state = tr("推理已取消")
			}
		}
		label = state + " · " + d.provider.Provider
		if r := d.provider.LatestRun; r != nil && r.Status == "running" && r.Code == "sending" {
			label = fmt.Sprintf(tr("正在发送给 %s"), d.provider.Provider)
		}
	}
	button := ui.ButtonBase(c).Label(label).Tooltip(label).Padding(4, 6).MinWidth(30).MaxWidth(156)
	button.Children(func() { ui.Text(c, label).FontSize(12).SingleLine().Ellipsis("…").MinWidth(0) })
	if d.settingsFocus && d.settingsAssistantEntry.thread == nil {
		button.Focus()
		d.settingsFocus = false
	}
	if button.Clicked() {
		m.openProviderSettings()
		c.Invalidate()
	}
}

func (m *mockup) providerSettings(c *ui.Context) {
	d := &m.delegation
	if m.delegationCaller() == nil {
		components.Muted(c, tr("助理尚未接入"))
		return
	}
	if !d.settingsLoaded {
		if d.providerError == "" && !d.settingsLoading && !d.settingsBusy {
			d.settingsLoading = true
			m.refreshDelegation()
		}
		if !d.settingsLoaded {
			if d.providerError != "" {
				components.Muted(c.Key("error"), delegationProblem(d.providerError))
				if ui.Button(c.Key("reload"), tr("重新读取配置")).Clicked() {
					d.providerError = ""
					c.Invalidate()
				}
			} else {
				components.Muted(c.Key("loading"), tr("正在更新设置…"))
			}
			return
		}
	}
	components.Muted(c.Key("protocol"), "OpenAI Chat Completions · HTTPS")
	ui.Row(c.Key("provider-model")).FillWidth().Gap(12).Children(func() {
		providerField(c.Key("name"), tr("提供商名称"), &d.providerID, false, true)
		providerField(c.Key("model"), tr("模型 ID"), &d.model, false, true)
	})
	providerField(c.Key("url"), tr("HTTPS 基地址"), &d.endpoint, false, false)
	providerField(c.Key("token-limit"), tr("令牌上限参数（可选）"), &d.tokenField, false, false)
	providerField(c.Key("secret"), tr("API 密钥"), &d.password, true, false)
	if hasProviderConfig(d.provider) {
		components.Muted(c.Key("keep"), tr("密钥留空会保留当前凭据，仅限同一提供商地址。"))
	}
	if d.providerError != "" {
		components.Muted(c.Key("error"), delegationProblem(d.providerError))
	}
	if d.settingsBusy || d.inferenceActive() {
		components.Muted(c.Key("busy"), tr("正在更新设置…"))
	}
	if r := d.provider.LatestRun; r != nil && !d.inferenceActive() {
		switch r.Status {
		case "failed", "timed_out":
			components.Muted(c.Key("diagnostic"), providerDiagnostic(r.Code))
		case "succeeded":
			components.Muted(c.Key("diagnostic"), tr("推理验证通过"))
		case "cancelled":
			components.Muted(c.Key("diagnostic"), tr("推理已取消"))
		}
	}
	disabled := d.settingsBusy || d.inferenceActive()
	ui.Row(c.Key("actions")).Wrap().Gap(8).Children(func() {
		if ui.Button(c.Key("save"), tr("保存配置")).Disabled(disabled || strings.TrimSpace(d.endpoint) == "" || strings.TrimSpace(d.model) == "").Clicked() {
			input := common.WorkbenchBYOKConfigInput{Provider: d.providerID, Endpoint: d.endpoint, Model: d.model, TokenLimitField: d.tokenField, Credential: d.password}
			d.password = ""
			m.changeProvider("workbench.byok.save", input)
		}
		if d.provider.State == "configured" && ui.Button(c.Key("probe"), tr("测试连接")).Disabled(disabled).Clicked() {
			m.testProvider()
		}
		if hasProviderConfig(d.provider) && ui.Button(c.Key("remove"), tr("删除配置")).Disabled(disabled).Clicked() {
			d.confirmRemoval = true
			c.Invalidate()
		}
		if r := d.provider.LatestRun; r != nil && r.Status == "running" && ui.Button(c.Key("stop"), tr("停止推理")).Disabled(d.settingsBusy).Clicked() {
			m.cancelProviderRun(r.ID)
		}
	})
	if d.confirmRemoval {
		components.Muted(c.Key("confirm-text"), tr("删除配置和保存的密钥？"))
		ui.Row(c.Key("confirm-buttons")).Wrap().Gap(8).Children(func() {
			if ui.Button(c.Key("confirm"), tr("确认删除")).Disabled(disabled).Clicked() {
				d.password = ""
				m.changeProvider("workbench.byok.clear", nil)
			}
			if ui.Button(c.Key("keep"), tr("保留配置")).Clicked() {
				d.confirmRemoval = false
				c.Invalidate()
			}
		})
	}
}

func providerField(c *ui.Context, label string, value *string, password, paired bool) {
	field := ui.Column(c).Gap(3)
	if paired {
		field.Grow(1).Basis(0).MinWidth(0)
	} else {
		field.FillWidth()
	}
	field.Children(func() {
		components.Muted(c.Key("label"), label)
		input := ui.TextInput(c.Key("field"), value).Label(label).FillWidth()
		if password {
			input.Password()
		}
	})
}

func (m *mockup) finishProviderChange(err error) {
	d := &m.delegation
	d.settingsBusy, d.providerError = false, delegationError(err)
	d.revision++
	m.invalidateLiveWindow()
	if m.settingsTab == aiPreferenceTab && m.preferences != nil && !m.preferences.IsDestroyed() {
		m.preferences.Invalidate()
	}
}

func (m *mockup) changeProvider(method string, input any) {
	d := &m.delegation
	d.settingsBusy = true
	d.revision++
	delegationRequest(m, func(c delegationCaller) (common.WorkbenchBYOKStatus, error) {
		return delegationCall[common.WorkbenchBYOKStatus](c, method, input)
	}, func(status common.WorkbenchBYOKStatus, err error) {
		if err == nil {
			d.provider, d.confirmRemoval = status, false
			d.providerID, d.endpoint, d.model, d.tokenField = status.Provider, status.Endpoint, status.Model, status.TokenLimitField
		}
		m.finishProviderChange(err)
	})
}

func (m *mockup) testProvider() {
	m.changeProviderRun("workbench.byok.start", common.WorkbenchBYOKRunInput{Purpose: "connection_check", AllowEgress: true})
}

func (m *mockup) cancelProviderRun(id string) {
	m.changeProviderRun("workbench.byok.cancel", map[string]string{"id": id})
}

func (m *mockup) changeProviderRun(method string, input any) {
	d := &m.delegation
	d.settingsBusy = true
	d.revision++
	delegationRequest(m, func(c delegationCaller) (common.WorkbenchBYOKRun, error) {
		return delegationCall[common.WorkbenchBYOKRun](c, method, input)
	}, func(run common.WorkbenchBYOKRun, err error) {
		if err == nil {
			d.provider.LatestRun = &run
		}
		m.finishProviderChange(err)
		if err == nil {
			m.refreshDelegation()
		}
	})
}

func hasProviderConfig(status common.WorkbenchBYOKStatus) bool {
	return status.State == "configured" || status.State == "configuration_invalid" || status.State == "credential_invalid"
}
