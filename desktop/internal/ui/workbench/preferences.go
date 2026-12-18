package workbench

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var languageTags = [...]string{"", "zh-Hans", "en"}

func languageIndex(tag string) int {
	return max(0, slices.Index(languageTags[:], tag))
}

func (m *mockup) initLanguage(launchLanguage string) {
	m.languageChoice = languageTags[languageIndex(mygo.App.ChosenLocale())]
	shown := mygo.App.Locale()
	if launchLanguage != "" {
		m.languageChoice = languageTags[languageIndex(launchLanguage)]
		if launchLanguage == "system" {
			shown = closestSystemLanguage()
		}
	}
	useEnglish, _ := resolveLanguage(launchLanguage, shown)
	englishUI.Store(useEnglish)
	m.applyLocale = func(tag string) {
		var useEnglish bool
		if m.framework && !m.hosted {
			useEnglish, _ = resolveLanguage(tag, closestSystemLanguage())
		} else {
			mygo.App.SetLocale(tag)
			useEnglish, _ = resolveLanguage("", mygo.App.Locale())
		}
		englishUI.Store(useEnglish)
		m.setMenu()
		m.invalidateWindows()
	}
}

func (m *mockup) invalidateWindows() {
	if m.win != nil && !m.win.IsDestroyed() {
		m.win.SetTitle(m.windowTitle())
		m.win.Invalidate()
	}
	if m.preferences != nil && !m.preferences.IsDestroyed() {
		m.preferences.SetTitle(tr("Apilot 设置"))
		m.preferences.Invalidate()
	}
}

func closestSystemLanguage() string {
	for _, tag := range mygo.App.PreferredLanguages() {
		if tag == "en" || tag == "zh" || strings.HasPrefix(tag, "en-") || strings.HasPrefix(tag, "zh-") {
			return tag
		}
	}
	return "en"
}

func (m *mockup) openSettings() {
	if m.preferences != nil && !m.preferences.IsDestroyed() {
		m.preferences.Show()
		m.preferences.Focus()
		return
	}
	m.preferences = mygo.NewWindow(mygo.WindowOptions{
		Title: tr("Apilot 设置"), Width: 750, Height: 550, MinWidth: 520, MinHeight: 420,
		Content: ui.View(func(c *ui.Context) {
			components.ApplyTheme(c)
			m.settings(c)
		}),
	})
	m.preferences.OnClosed(func() {
		m.shortcutSearch = ""
		m.assistantPrompt = assistantPromptEditor{}
		d := &m.delegation
		m.resetProviderSettings()
		d.settingsFocus, d.settingsReturnFocus = d.settingsReturnFocus, false
		m.invalidateLiveWindow()
	})
	m.preferences.Show()
}

func (m *mockup) settings(c *ui.Context) {
	tabs := []string{tr("常规"), tr("助理"), tr("扩展"), tr("快捷键"), "AI"}
	for _, panel := range m.hostPanels.PreferencePanels {
		tabs = append(tabs, panel.Title())
	}
	if m.settingsTab < 0 || m.settingsTab >= len(tabs) {
		m.settingsTab = 0
	}
	width, _ := c.Size()
	rail := float32(166)
	if width < 660 {
		rail = 154
	}
	ui.Row(c).Fill().Background(c.Theme().Surface).Children(func() {
		ui.Column(c.Key("sidebar")).Width(rail).Shrink(0).FillHeight().Padding(12).Gap(3).Background(components.SidebarSurface(c.Theme())).Children(func() {
			for _, idx := range []int{0, 4, 5, 2, 3, 6} {
				if idx >= len(tabs) || idx == 4 && !m.hosted {
					continue
				}
				name := tabs[idx]
				if idx == 4 {
					name = tr("AI 助理")
				}
				icon := []string{"gearshape", "sparkles", "puzzlepiece.extension", "keyboard", "sparkles", "clock", "terminal"}[idx]
				selected := m.settingsTab == idx || idx == 4 && m.settingsTab == 1
				if navigationRow(c.Key(idx), name, icon, false, selected, nil).Clicked() && !selected {
					m.settingsTab = idx
					c.Invalidate()
				}
			}
			if !m.hosted {
				for _, idx := range []int{1, 4} {
					if navigationRow(c.Key(idx), tabs[idx], "sparkles", false, m.settingsTab == idx, nil).Clicked() {
						m.settingsTab = idx
					}
				}
			}
		})
		ui.Box(c).Width(1).FillHeight().Background(c.Theme().Border)
		ui.Column(c.Key("pane")).Grow(1).MinWidth(0).FillHeight().Padding(16).Gap(12).Children(func() {
			if m.hosted && (m.settingsTab == 1 || m.settingsTab == 4) {
				ui.Row(c.Key("header")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					components.Title(c, tr("AI 助理"))
					ui.Spacer(c).Grow(1)
					tab := 0
					if m.settingsTab == 1 {
						tab = 1
					}
					if components.SegmentedChoice(c.Key("section"), tr("AI 助理"), []string{tr("模型连接"), tr("系统提示")}, &tab) {
						m.settingsTab = []int{4, 1}[tab]
					}
				})
			} else {
				components.Title(c, tabs[m.settingsTab])
			}
			ui.Divider(c)
			m.preferenceContent(c.Key(m.settingsTab))
		})
	})
}
func (m *mockup) preferenceContent(c *ui.Context) {
	if m.settingsTab != aiPreferenceTab {
		m.delegation.password = ""
		m.delegation.confirmRemoval = false
	}
	if m.settingsTab >= builtinPreferenceTabs {
		index := m.settingsTab - builtinPreferenceTabs
		if index < len(m.hostPanels.PreferencePanels) {
			m.hostPanels.PreferencePanels[index].View(c.Key(index), m.preferences)
		}
		return
	}
	if m.settingsTab == 3 {
		components.Search(c.Key("key-search"), &m.shortcutSearch, tr("搜索快捷键"), tr("搜索快捷键")).FillWidth()
	}
	ui.Scroll(c.Key(m.settingsTab)).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			switch m.settingsTab {
			case 0:
				ui.Field(c.Key("language"), tr("语言"), func() {
					labels := []string{tr("跟随系统"), "简体中文", "English"}
					selected := labels[languageIndex(m.languageChoice)]
					if ui.Select(c, &selected, labels).Label(tr("界面语言")).Width(220).Changed() {
						if index := slices.Index(labels, selected); index >= 0 {
							m.languageChoice = languageTags[index]
							if m.applyLocale != nil {
								m.applyLocale(m.languageChoice)
							}
						}
					}
				})
			case 1:
				if m.liveAssistantEnabled() {
					m.assistantPromptSettings(c)
					return
				}
				m.changeTag(c, "provider-settings", tr("推理配置与助理使用的资料集中管理。"))
				if m.framework {
					components.Muted(c, tr("助理尚未接入"))
				} else {
					ui.Field(c.Key("default-provider"), tr("默认模型"), func() {
						localizedSelect(c, &m.provider, []string{"工作模型", "个人模型"}, 0)
					})
					components.Muted(c, tr("演示配置 · 无实际凭据"))
				}
				ui.Divider(c)
				for _, name := range []string{"助手库", "知识库", "写作库", "记忆"} {
					ui.Row(c.Key(name)).FillWidth().Gap(16).Children(func() {
						components.DataText(c, tr(name))
						ui.Spacer(c).Grow(1)
						components.Muted(c, tr("未配置"))
					})
				}
			case 2:
				if m.live != nil {
					m.livePluginSettings(c)
					return
				}
				for _, conn := range m.connectionsData {
					ui.Row(c.Key(conn.ID)).FillWidth().Gap(12).Children(func() {
						components.DataText(c, tr(conn.ConnectorID))
						ui.Spacer(c).Grow(1)
						if m.framework {
							components.Muted(c, tr("未接入"))
						} else {
							components.Muted(c, tr("演示连接"))
						}
					})
				}
			case 3:
				m.keyboardSettings(c)
				components.Group(c.Key("shortcuts"), tr("工作台"), func() { m.shortcutRows(c.Key("keys"), m.shortcutSearch) })
			case aiPreferenceTab:
				m.providerSettings(c)
			}
		})
	})
}

func (m *mockup) keyboardSettings(c *ui.Context) {
	if m.keyboard.path == "" {
		components.Muted(c, tr("内置键位 · 用 --keybindings 指定配置文件"))
	} else {
		components.Muted(c, m.keyboard.path)
		ui.Row(c).Gap(8).Children(func() {
			if components.Action(c.Key("open-bindings"), tr("打开配置文件")).Clicked() {
				if err := mygo.Shell.OpenPath(m.keyboard.path); err != nil {
					m.keyboard.loadError = err.Error()
				}
			}
			if components.Action(c.Key("reload-bindings"), tr("重新加载")).Clicked() {
				m.keyboard.reload()
				if m.keyboard.loadError == "" {
					m.setMenu()
				}
				if m.win != nil {
					m.win.Invalidate()
				}
			}
		})
	}
	if m.keyboard.loadError != "" {
		components.Muted(c, m.keyboard.loadError)
	}
}

func (m *mockup) livePluginSettings(c *ui.Context) {
	if m.connectorDesktop() {
		ui.Row(c.Key("extension-actions")).FillWidth().Justify(ui.End).Children(func() {
			if components.Action(c.Key("import"), tr("导入连接器")).Disabled(m.connectorImportBusy).Clicked() {
				m.importConnector()
			}
		})
		if m.connectorImportBusy {
			components.StatusLabel(c.Key("import-busy"), components.Status{Text: tr("正在导入连接器…"), Loading: true, Color: c.Theme().TextMuted})
		} else if m.connectorImportStatus != "" {
			components.Muted(c.Key("import-result"), m.connectorImportStatus)
		}
	}
	for _, plugin := range m.livePlugins {
		if !m.visibleConnectorKind(plugin.ID) {
			continue
		}
		title := plugin.ID
		for _, connector := range services.WorkbenchConnectors() {
			if connector.Kind == plugin.Connector {
				title = connector.Name
				break
			}
		}
		if m.connectorDesktop() {
			title = connectorLabel(plugin.ID)
		}
		if plugin.Release != nil {
			title += " · " + plugin.Release.ReleaseVersion
		}
		ui.Row(c.Key(plugin.ID)).AlignItems(ui.Center).Gap(8).Children(func() {
			m.installedConnectorLogo(c.Key("mark"), plugin.ID, 16)
			enabled := plugin.Enabled
			if ui.Checkbox(c.Key("enabled"), &enabled, title).Disabled(m.connectorImportBusy).Changed() {
				updated, err := connectorCall[services.WorkbenchPlugin](m.live, "workbench.plugin.set", map[string]any{"id": plugin.ID, "enabled": enabled})
				if err != nil {
					m.livePluginProblem = common.ProtocolError(err).Message
				} else {
					m.livePluginProblem = ""
					m.applyPluginResult(updated)
				}
			}
		})
	}
	if m.livePluginProblem != "" {
		components.Muted(c.Key("plugin-problem"), m.livePluginProblem)
	}
}

func (m *mockup) importConnector() {
	window, remote := m.preferences, m.live
	if window == nil || window.IsDestroyed() || remote == nil {
		return
	}
	m.connectorImportBusy, m.connectorImportStatus = true, ""
	title := tr("导入连接器")
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: title, ButtonLabel: title,
			Filters: []mygo.FileFilter{{Name: title, Extensions: []string{"apilotconnector"}}}})
		var plugin services.WorkbenchPlugin
		if err == nil && len(paths) == 1 {
			plugin, err = connectorCall[services.WorkbenchPlugin](remote, "workbench.plugin.import", map[string]string{"path": paths[0]})
		}
		mygo.RunOnMain(func() {
			m.finishConnectorImport(plugin, err)
			m.invalidateWindows()
		})
	}()
}

func (m *mockup) finishConnectorImport(plugin services.WorkbenchPlugin, err error) {
	m.connectorImportBusy = false
	if err != nil {
		m.connectorImportStatus = tr("无法导入连接器") + " · " + common.ProtocolError(err).Message
	} else if plugin.ID != "" {
		m.connectorImportStatus = tr("连接器已安装") + " · " + connectorLabel(plugin.ID)
		m.applyPluginResult(plugin)
	}
}

func (m *mockup) applyPluginResult(plugin services.WorkbenchPlugin) {
	plugins := slices.Clone(m.livePlugins)
	if index := slices.IndexFunc(plugins, func(current services.WorkbenchPlugin) bool { return current.ID == plugin.ID }); index >= 0 {
		plugins[index] = plugin
	} else {
		plugins = append(plugins, plugin)
	}
	m.updateLivePlugins(plugins)
	m.liveGeneration++
	m.refreshLive()
	m.invalidateLiveWindow()
}

type assistantPromptEditor struct {
	draft, saved, problem string
	revision              int64
	loaded, busy          bool
	effective             string
	restored              bool
}

func (m *mockup) assistantPromptSettings(c *ui.Context) {
	editor := &m.assistantPrompt
	if components.Action(c.Key("provider"), tr("提供商设置")).Clicked() {
		m.settingsTab = aiPreferenceTab
		c.Invalidate()
	}
	if !editor.loaded && !editor.busy && editor.problem == "" {
		m.loadAssistantPrompt()
	}
	if editor.loaded {
		label := tr("助理系统提示")
		ui.Field(c.Key("prompt"), label, func() {
			ui.TextArea(c.Key("input"), &editor.draft).Label(label).FillWidth().Height(108).Disabled(editor.busy)
		})
		components.Muted(c.Key("default"), tr("留空将使用默认提示。更改在下一次发送时生效。"))
		ui.Row(c.Key("actions")).Wrap().Gap(8).Children(func() {
			if components.Confirm(c.Key("save"), tr("保存提示")).Disabled(editor.busy || editor.effective == "" || editor.draft == editor.saved).Clicked() {
				m.saveAssistantPrompt(editor.draft)
			}
			if components.Action(c.Key("clear"), tr("恢复默认")).Disabled(editor.busy || editor.effective == "" || editor.saved == "").Clicked() {
				m.saveAssistantPrompt("")
			}
		})
	}
	if editor.busy {
		components.Muted(c.Key("busy"), tr("正在更新设置…"))
	}
	if editor.problem != "" {
		components.Muted(c.Key("problem"), tr(editor.problem))
		if components.Action(c.Key("reload"), tr("重新读取提示")).Disabled(editor.busy).Clicked() {
			m.loadAssistantPrompt()
		}
	}
	if editor.loaded && editor.effective != "" {
		ui.Divider(c)
		components.Heading(c.Key("effective-title"), tr("有效系统提示"))
		status := "使用默认提示"
		if editor.saved != "" {
			status = "已保存自定义提示"
		} else if editor.restored {
			status = "已恢复默认提示"
		}
		components.Muted(c.Key("effective-status"), tr(status))
		components.Muted(c.Key("effective-note"), tr("此处显示已保存设置的基础提示。发送时，助理可按请求加入获准的上下文和内置技能资料。"))
		components.Body(c.Key("effective-value"), editor.effective).FillWidth().Wrap().Selectable()
	}
}

func (m *mockup) loadAssistantPrompt() {
	m.updateAssistantPrompt(func(c delegationCaller) (common.Settings, error) {
		return delegationCall[common.Settings](c, "settings.get", nil)
	})
}

func (m *mockup) saveAssistantPrompt(value string) {
	if len(value) > common.AssistantPromptMaxBytes || !utf8.ValidString(value) {
		m.assistantPrompt.problem = "提示必须是有效文本，且不能超过 4 KiB。"
		return
	}
	revision := m.assistantPrompt.revision
	m.updateAssistantPrompt(func(c delegationCaller) (common.Settings, error) {
		return saveAssistantPrompt(c, revision, value)
	})
}

func saveAssistantPrompt(c delegationCaller, revision int64, value string) (common.Settings, error) {
	return delegationCall[common.Settings](c, "settings.update", map[string]any{
		"expected_revision": revision,
		"patch":             map[string]string{"assistant_system_prompt": value},
	})
}

type assistantPromptSnapshot struct {
	settings common.Settings
	prompt   common.WorkbenchAssistantPrompt
}

func readAssistantPrompt(c delegationCaller, work func(delegationCaller) (common.Settings, error)) (assistantPromptSnapshot, error) {
	settings, err := work(c)
	if err != nil {
		return assistantPromptSnapshot{}, err
	}
	prompt, err := delegationCall[common.WorkbenchAssistantPrompt](c, "workbench.assistant.prompt", nil)
	return assistantPromptSnapshot{settings, prompt}, err
}

func (m *mockup) updateAssistantPrompt(work func(delegationCaller) (common.Settings, error)) {
	editor := &m.assistantPrompt
	window := m.preferences
	editor.busy, editor.problem = true, ""
	delegationRequest(m, func(c delegationCaller) (assistantPromptSnapshot, error) {
		return readAssistantPrompt(c, work)
	}, func(snapshot assistantPromptSnapshot, err error) {
		if window != nil && (window != m.preferences || window.IsDestroyed()) {
			return
		}
		editor.busy = false
		settings, prompt := snapshot.settings, snapshot.prompt
		if err == nil && settings.Revision == prompt.SettingsRevision && prompt.EffectivePrompt != "" {
			editor.restored = settings.AssistantSystemPrompt == "" && (editor.saved != "" || editor.restored)
			editor.loaded = true
			editor.draft, editor.saved, editor.revision = settings.AssistantSystemPrompt, settings.AssistantSystemPrompt, settings.Revision
			editor.effective = prompt.EffectivePrompt
		} else {
			editor.effective = ""
			if err == nil || common.ProtocolError(err).Code == "STALE_REVISION" {
				editor.problem = "设置已变化，请重新读取提示。"
			} else {
				editor.problem = "无法确认有效系统提示，请重新读取。"
			}
		}
		if window != nil {
			window.Invalidate()
		}
	})
}
