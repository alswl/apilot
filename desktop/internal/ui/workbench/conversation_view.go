package workbench

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (m *mockup) ensureConversationList(group *storedConversationCollection) {
	if page := &group.recent; !page.loaded && !page.loading && page.problem == "" {
		m.loadConversationPage(group, page, "", false)
	}
}

func (m *mockup) storedNowSidebar(c *ui.Context) {
	group := m.conversationGroup(workbenchConversationScope)
	m.ensureConversationList(group)
	header := navigationRow(c.Key("header"), aiPageTitle, "sparkles", false, m.nowSessionsHidden && m.page == nowPage, &m.nowSessionsHidden)
	if m.nowSessionsHidden {
		header.Label(tr("展开 AI 会话"))
	} else {
		header.Label(tr("收起 AI 会话"))
	}
	m.navigationKeys(header, nowPage)
	if header.Clicked() {
		m.nowSessionsHidden = !m.nowSessionsHidden
		c.Invalidate()
	}
	if m.nowSessionsHidden {
		return
	}
	newButton := navigationRow(c.Key("new"), tr("新建会话"), "plus", true, m.page == nowPage && !m.nowLibraryOpen && group.active != nil && group.active == group.scratch && group.active.thread.draft == "", nil)
	if group.focusNew {
		newButton.Focus()
		group.focusNew = false
	}
	if newButton.Clicked() {
		m.newNowSession()
	}
	if !m.nowSessionsHidden {
		ui.Column(c.Key("recent")).FillWidth().Gap(4).Children(func() {
			m.conversationPageStatus(c.Key("status"), group, &group.recent, "")
			recent := group.recentSessions()
			for _, session := range recent[:min(len(recent), nowRecentLimit)] {
				m.storedConversationRow(c.Key(session.meta.ID), group, session, "sidebar")
			}
			if group.scratch != nil && strings.TrimSpace(group.scratch.thread.draft) != "" {
				m.storedConversationRow(c.Key("draft"), group, group.scratch, "sidebar")
			}
		})
	}
	if navigationRow(c.Key("all"), tr("所有会话"), "square.stack", true, m.page == nowPage && m.nowLibraryOpen, nil).Clicked() {
		m.openNowLibrary()
	}
}

func (m *mockup) conversationPageStatus(c *ui.Context, group *storedConversationCollection, page *conversationPage, query string) {
	if page.loading && !page.loaded {
		components.Muted(c.Key("loading"), tr("正在读取会话…"))
	}
	if page.problem != "" {
		components.Muted(c.Key("problem"), tr(page.problem))
		if components.Action(c.Key("retry"), tr("重新读取会话")).Clicked() {
			m.loadConversationPage(group, page, query, false)
		}
	}
}

func (m *mockup) storedConversationRow(c *ui.Context, group *storedConversationCollection, session *storedConversation, origin string) {
	ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
		title := session.title()
		selected := group.active == session && (origin == "task" || m.page == nowPage && !m.nowLibraryOpen)
		label := title
		if origin == "library" {
			label = fmt.Sprintf(tr("打开会话：%s"), title)
		}
		var button ui.Element
		if origin == "sidebar" {
			button = navigationRow(c.Key("select"), title, "bubble.left", true, selected, nil).Grow(1).Basis(0).MinWidth(0)
		} else {
			button = ui.ButtonBase(c.Key("select")).Label(label).Tooltip(title).MinWidth(0).Grow(1).MinHeight(30).Radius(6).Padding(4, 6).Justify(ui.Start)
			components.SelectionFeedback(c, button, selected)
			button.Children(func() {
				components.DataText(c, title).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
			})
		}
		if origin == group.focusOrigin && group.focusRow != "" && group.focusRow == session.meta.ID {
			button.Focus()
			group.focusRow = ""
		}
		if button.Clicked() {
			m.selectStoredConversation(group, session)
			if origin != "task" {
				m.navigate(nowPage)
			} else {
				group.showTaskList = false
			}
		}
		if session.meta.ID != "" {
			m.storedDeleteButton(c.Key("delete"), group, session, origin)
		}
	})
}

func (m *mockup) storedDeleteButton(c *ui.Context, group *storedConversationCollection, session *storedConversation, origin string) {
	label := tr("删除会话：%s")
	if origin == "library" {
		label = tr("从会话库删除：%s")
	}
	label = fmt.Sprintf(label, session.title())
	button := components.IconButton(c, "trash", label, false)
	if group.focusDelete == origin+session.meta.ID {
		button.Focus()
		group.focusDelete = ""
	}
	if button.Clicked() {
		m.conversations.deletion = &conversationDeletion{group: group, session: session, origin: origin, open: true}
	}
}

func (m *mockup) storedConversationLibrary(c *ui.Context) {
	group := m.conversationGroup(workbenchConversationScope)
	search := components.Search(c.Key("query"), &group.query, tr("搜索会话"), tr("搜索会话")).FillWidth()
	if group.focusSearch {
		search.Focus()
		group.focusSearch = false
	}
	m.keyboard.editingText = m.keyboard.editingText || search.Focused()
	page := &group.search
	if search.Changed() || !page.loaded && !page.loading && page.problem == "" {
		group.searchScroll = ui.ScrollState{}
		m.loadConversationPage(group, page, group.query, false)
	}
	m.conversationPageStatus(c.Key("status"), group, page, group.query)
	if page.loading {
		if page.loaded {
			components.Muted(c.Key("searching"), tr("正在读取会话…"))
		}
		return
	}
	if page.problem != "" {
		return
	}
	ui.Scroll(c.Key("results")).Grow(1).FillWidth().TrackScroll(&group.searchScroll).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			if len(page.items) == 0 {
				label := "暂无保留的会话"
				if strings.TrimSpace(group.query) != "" {
					label = "没有匹配的会话"
				}
				components.Muted(c.Key("empty"), tr(label))
			}
			for _, session := range page.items {
				m.storedConversationRow(c.Key(session.meta.ID), group, session, "library")
			}
			if page.more && components.Action(c.Key("more"), tr("加载更多会话")).Clicked() {
				m.loadConversationPage(group, page, group.query, true)
			}
		})
	})
}

func (m *mockup) storedMessageHistory(c *ui.Context, group *storedConversationCollection, session *storedConversation) {
	if !session.loaded && !session.loading && session.problem == "" {
		m.loadStoredConversation(group, session, false)
	}
	if session.loading {
		components.Muted(c.Key("loading"), tr("正在读取会话…"))
	}
	if session.problem != "" {
		components.Muted(c.Key("problem"), tr(session.problem))
		if components.Action(c.Key("retry"), tr("重新读取会话")).Clicked() {
			m.loadStoredConversation(group, session, false)
		}
	}
	if !session.loaded || session.problem != "" {
		return
	}
	if session.before != 0 && components.Action(c.Key("older"), tr("加载更早的消息")).Disabled(session.loadingOlder).Clicked() {
		m.loadStoredConversation(group, session, true)
	}
	for _, turn := range session.turns {
		components.ChatTurn(c.Key(turn.Sequence), turn.Question, turn.Reply, nil)
	}
	if active := m.conversations.run; active != nil && active.session == session {
		components.UserMessage(c.Key("pending"), active.prompt)
	} else if session.loaded && len(session.turns) == 0 {
		components.Muted(c.Key("empty"), tr("发送消息以开始对话。"))
	}
}

func (m *mockup) storedNowConversation(c *ui.Context) {
	group := m.conversationGroup(workbenchConversationScope)
	m.ensureConversationList(group)
	session := group.active
	if session == nil {
		m.conversationPageStatus(c, group, &group.recent, "")
		return
	}
	if m.layout.focusAssistant {
		group.focusComposer, m.layout.focusAssistant = true, false
	}
	if session == group.scratch && session.meta.ID == "" && len(session.turns) == 0 && m.conversations.run == nil && session.problem == "" {
		ui.Scroll(c.Key("start")).FillWidth().MinHeight(0).Grow(1).Children(func() {
			ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
				_, h := c.Size()
				ui.Box(c).Height(max(4, (h-410)/3))
				ui.Column(c.Key("draft")).MaxWidth(640).FillWidth().Gap(14).Children(func() {
					ui.Row(c).FillWidth().Justify(ui.Center).Children(func() { components.DocumentTitle(c, tr("想先处理什么？")) })
					m.storedConversationComposer(c.Key("composer"), group, session)
					if strings.TrimSpace(session.thread.draft) == "" {
						ui.Row(c.Key("hints")).FillWidth().Gap(8).Justify(ui.Center).Wrap().Children(func() {
							for idx, hint := range [][3]string{{"calendar", tr("安排今天"), tr("帮我按优先级安排今天的任务，列出最先做的三件事。")}, {"clock", tr("查看逾期"), tr("哪些任务已经逾期？按截止时间列出来。")}, {"doc.text", tr("总结本周"), tr("总结本周的工作进展，列出已完成的任务和还没解决的问题。")}} {
								unavailable := m.delegation.provider.State != "configured" || m.delegation.provider.ConfigVersion == ""
								if components.SoftButton(c.Key(idx), hint[0], hint[1], false).Disabled(unavailable).Clicked() {
									session.thread.draft = hint[2]
									group.focusComposer = true
									c.Invalidate()
								}
							}
						})
					}
				})
			})
		})
		return
	}
	ui.Scroll(c.Key(session.meta.ID)).Grow(1).MinHeight(0).FillWidth().TrackScroll(&session.scroll).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c.Key("messages")).FillWidth().MaxWidth(688).Padding(12, 0).Gap(16).Children(func() {
				m.nowReviewRequests(c.Key("review-requests"), mygo.Shell.OpenExternal)
				if session.meta.ID == "" && len(group.recent.items) == 0 {
					components.ChatReply(c.Key("brief"), "Apilot", "", func() {
						components.Body(c, tr("暂无简报"))
						m.connectionGuidance(c.Key("guidance"), tr("来源同步后，AI 会汇集值得关注的变化。"))
					})
				}
				m.storedMessageHistory(c.Key("messages"), group, session)
			})
		})
	})
	ui.Row(c.Key("composer-row")).FillWidth().Justify(ui.Center).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(688).Children(func() {
			m.storedConversationComposer(c.Key(session.meta.ID), group, session)
		})
	})
}

func (m *mockup) storedTaskConversations(c *ui.Context, task *sourceObject) {
	group := m.conversationGroup(taskConversationScope(task))
	m.ensureConversationList(group)
	ui.Row(c.Key("controls")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		if components.Action(c.Key("list"), tr("所有会话")).Clicked() {
			group.showTaskList = !group.showTaskList
		}
		newButton := components.Action(c.Key("new"), tr("新建会话"))
		if group.focusNew {
			newButton.Focus()
			group.focusNew = false
		}
		if newButton.Clicked() {
			m.stopStoredConversation()
			group.newDraft()
			group.showTaskList = false
		}
	})
	if group.showTaskList {
		m.conversationPageStatus(c.Key("status"), group, &group.recent, "")
		for _, session := range group.recentSessions() {
			m.storedConversationRow(c.Key(session.meta.ID), group, session, "task")
		}
		if group.scratch != nil && strings.TrimSpace(group.scratch.thread.draft) != "" {
			m.storedConversationRow(c.Key("draft"), group, group.scratch, "task")
		}
		if group.recent.more && components.Action(c.Key("more"), tr("加载更多会话")).Clicked() {
			m.loadConversationPage(group, &group.recent, "", true)
		}
		return
	}
	if session := group.active; session != nil {
		ui.Row(c.Key("title")).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			components.Title(c.Key("name"), session.title()).SingleLine().Ellipsis("…").Tooltip(session.title()).Grow(1).MinWidth(0)
			if session.meta.ID != "" {
				m.storedDeleteButton(c.Key("delete"), group, session, "task-title")
			}
		})
		m.storedMessageHistory(c.Key(session.meta.ID), group, session)
	} else {
		m.conversationPageStatus(c, group, &group.recent, "")
	}
}

func (m *mockup) storedConversationComposer(c *ui.Context, group *storedConversationCollection, session *storedConversation) {
	if !m.assistantOpen {
		m.conversations.visible = session
	}
	box := ui.Column(c).FillWidth().Gap(6)
	box.Children(func() {
		thread, config := &session.thread, m.delegation.provider
		active := m.conversations.run
		if active != nil {
			if active.session == session {
				label := "正在等待助理回复…"
				select {
				case <-active.stop:
					label = "正在取消助理请求…"
				default:
					if components.Action(c.Key("cancel"), tr("取消请求")).Clicked() {
						m.stopStoredConversation()
					}
				}
				components.Muted(c.Key("waiting"), tr(label))
			} else {
				components.Muted(c.Key("busy"), tr("正在结束上一条助理请求…"))
			}
			return
		}
		if thread.problem != "" {
			components.Muted(c.Key("problem"), tr(thread.problem))
		}
		if !session.loaded || session.problem != "" {
			return
		}
		if components.Action(c.Key("provider"), tr("提供商设置")).AlignSelf(ui.Start).Clicked() {
			m.openProviderSettings()
		}
		if config.State != "configured" {
			components.Muted(c.Key("unconfigured"), tr("请先配置提供商以使用助理。"))
			ui.Row(c.Key("unavailable")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.TextInput(c.Key("draft"), &thread.draft).Label(tr("助理消息")).Placeholder(tr("配置提供商后可发送消息")).Disabled(true).Grow(1).MinHeight(40)
				components.IconButton(c.Key("send"), "arrow.up", tr("发送"), true)
			})
			return
		}
		if config.ConfigVersion == "" {
			if components.Action(c.Key("refresh-provider"), tr("刷新提供商配置")).Disabled(m.delegation.refreshing).Clicked() {
				m.refreshDelegation()
			}
			return
		}
		if m.liveAssistantRun != nil || m.delegation.inferenceActive() {
			components.Muted(c.Key("provider-busy"), tr("提供商正在处理另一条请求。"))
			return
		}
		target := config.Endpoint
		if target == "" {
			target = config.Provider
		}
		label := "发送即允许将对话发送给 %s。"
		if group.scope.sourceKind == "obsidian_tasks" {
			label = "发送即允许将对话和任务标题、状态及位置发送给 %s。"
		}
		components.Muted(c.Key("egress"), fmt.Sprintf(tr(label), target+" · "+config.Model))
		allowTitle := len(session.turns) == 0
		if allowTitle {
			components.Muted(c.Key("title-egress"), tr("发送也允许同一模型使用首条消息的片段为会话命名一次。"))
		}
		if group.scope.kind == "workbench" {
			ui.Checkbox(c.Key("task-lookup"), &thread.lookupTasks, tr("允许本次查询工作台任务"))
			if thread.lookupTasks {
				components.Muted(c.Key("lookup-egress"), tr("查询会共享任务标题和状态、来源类型和临时编号。"))
			}
		}
		focus := group.focusComposer && m.conversations.deletion == nil
		group.focusComposer = group.focusComposer && !focus
		if prompt := components.Composer(c.Key("input"), &thread.draft, components.ComposerLabels{
			Input: tr("助理消息"), Placeholder: tr("发消息给 Apilot…"), Send: tr("发送"), Focus: focus,
		}); prompt != "" {
			if !utf8.ValidString(prompt) {
				thread.problem = "消息必须是有效文本，且不能超过 8 KiB。"
			} else {
				m.sendStoredConversation(group, session, prompt, allowTitle)
			}
		}
	})
	m.keyboard.editingText = m.keyboard.editingText || box.FocusWithin()
}

func (m *mockup) storedConversationDeleteDialog(c *ui.Context) {
	deletion := m.conversations.deletion
	if deletion == nil {
		return
	}
	ui.Modal(c, &deletion.open, func() {
		components.DialogBody(c, 390).Children(func() {
			components.Title(c.Key("title"), tr("删除会话？"))
			components.DataText(c.Key("target"), deletion.session.title()).SingleLine().Ellipsis("…").Tooltip(deletion.session.title())
			components.Body(c.Key("notice"), tr("会话将从此工作区移除，重启后也不会恢复。"))
			if deletion.problem != "" {
				components.Muted(c.Key("problem"), tr(deletion.problem))
			}
			ui.Row(c.Key("actions")).Gap(8).Justify(ui.End).Children(func() {
				cancel := components.Action(c.Key("cancel"), tr("取消")).Disabled(deletion.busy)
				if !deletion.focused {
					cancel.Focus()
					deletion.focused = true
				}
				if cancel.Clicked() {
					deletion.open = false
				}
				if components.Destructive(c.Key("confirm"), tr("确认删除")).Disabled(deletion.busy).Clicked() {
					m.deleteStoredConversation(deletion)
				}
			})
		})
	})
	if !deletion.open && m.conversations.deletion == deletion {
		if deletion.busy {
			deletion.open = true
		} else {
			deletion.group.focusDelete = deletion.origin + deletion.session.meta.ID
			m.conversations.deletion = nil
		}
		c.Invalidate()
	}
}
