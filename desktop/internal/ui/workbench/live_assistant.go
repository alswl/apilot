package workbench

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

type liveAssistantThread struct {
	draft, problem string
	turns          []assistantTurn
	historyTrimmed bool
	lookupTasks    bool
}

type assistantEntry struct {
	thread   *liveAssistantThread
	taskID   string
	dialog   bool
	obsidian bool
}

func taskAssistantEntry(object *sourceObject, thread *assistantThread, dialog bool) assistantEntry {
	entry := assistantEntry{thread: &thread.live, taskID: object.ID, dialog: dialog, obsidian: object.Kind == common.WorkbenchObsidianTasks}
	if dialog {
		entry.thread = &thread.dialogLive
	}
	return entry
}

func (entry assistantEntry) objectID() string {
	if entry.obsidian {
		return entry.taskID
	}
	return ""
}

func (entry assistantEntry) canLookUpTasks() bool {
	return entry.taskID == ""
}

type liveAssistantRun struct {
	entry         assistantEntry
	stop          chan struct{}
	feedbackUntil time.Time
}

func (m *mockup) liveAssistantEnabled() bool {
	return m.hosted && m.delegationCaller() != nil
}

func (entry assistantEntry) request(prompt string) (common.WorkbenchBYOKRunInput, bool, bool) {
	const messageLimit, historyLimit, turnLimit = 8 << 10, 48 << 10, 11
	t := entry.thread
	input := common.WorkbenchBYOKRunInput{
		Purpose: "assistant_chat", ObjectID: entry.objectID(), AllowEgress: true, AllowTaskLookup: entry.canLookUpTasks() && t.lookupTasks,
	}
	if !utf8.ValidString(prompt) || len(prompt) > messageLimit || strings.TrimSpace(prompt) == "" {
		return input, false, false
	}
	total, first := len(prompt), len(t.turns)
	for first > 0 && len(t.turns)-first < turnLimit {
		turn := t.turns[first-1]
		size := len(turn.question) + len(turn.reply)
		if len(turn.reply) > messageLimit || !utf8.ValidString(turn.reply) || total+size > historyLimit {
			break
		}
		total += size
		first--
	}
	for _, turn := range t.turns[first:] {
		input.Messages = append(input.Messages, common.AssistantMessage{Role: "user", Content: turn.question}, common.AssistantMessage{Role: "assistant", Content: turn.reply})
	}
	input.Messages = append(input.Messages, common.AssistantMessage{Role: "user", Content: prompt})
	return input, first != 0, true
}

func runLiveAssistant(c delegationCaller, input common.WorkbenchBYOKRunInput, approved common.WorkbenchBYOKStatus, stop <-chan struct{}) (common.WorkbenchBYOKRun, error) {
	var empty common.WorkbenchBYOKRun
	if approved.State != "configured" || approved.ConfigVersion == "" {
		return empty, common.Err("STALE_REVISION", "Provider version unavailable")
	}
	input.ConfigVersion = approved.ConfigVersion
	select {
	case <-stop:
		return empty, nil
	default:
	}
	run, err := delegationCall[common.WorkbenchBYOKRun](c, "workbench.byok.start", input)
	if err != nil {
		return empty, err
	}
	id := run.ID
	if id == "" {
		return empty, errors.New("assistant run ID missing")
	}
	for inferenceInProgress(run) {
		select {
		case <-stop:
			_, _ = delegationCall[common.WorkbenchBYOKRun](c, "workbench.byok.cancel", map[string]string{"id": id})
			return empty, nil
		case <-time.After(250 * time.Millisecond):
		}
		run, err = delegationCall[common.WorkbenchBYOKRun](c, "workbench.byok.run", map[string]string{"id": id})
		if err != nil {
			_, _ = delegationCall[common.WorkbenchBYOKRun](c, "workbench.byok.cancel", map[string]string{"id": id})
			return empty, err
		}
		if run.ID != id {
			_, _ = delegationCall[common.WorkbenchBYOKRun](c, "workbench.byok.cancel", map[string]string{"id": id})
			return empty, errors.New("assistant run ID changed")
		}
	}
	return run, nil
}

func (m *mockup) stopLiveAssistant() {
	if run := m.liveAssistantRun; run != nil {
		select {
		case <-run.stop:
		default:
			close(run.stop)
		}
	}
}

func (m *mockup) startLiveAssistant(entry assistantEntry, prompt string, scroll *ui.ScrollState, approved common.WorkbenchBYOKStatus) {
	if m.liveAssistantRun != nil || approved.State != "configured" || approved.ConfigVersion == "" || m.delegation.inferenceActive() {
		return
	}
	caller := m.delegationCaller()
	if caller == nil {
		return
	}
	thread := entry.thread
	input, trimmed, valid := entry.request(prompt)
	if !valid {
		thread.problem = "消息必须是有效文本，且不能超过 8 KiB。"
		return
	}
	thread.problem, thread.historyTrimmed = "", trimmed
	scroll.ScrollTo(0, math.MaxFloat32, ui.Animation{})
	active := &liveAssistantRun{entry: entry, stop: make(chan struct{})}
	m.liveAssistantRun = active
	finish := func(run common.WorkbenchBYOKRun, err error) {
		m.finishLiveAssistant(active, prompt, scroll, run, err)
		m.refreshDelegation()
	}
	if window := m.win; window != nil && m.devDelegation == nil {
		go func() {
			run, err := runLiveAssistant(caller, input, approved, active.stop)
			// Commit on the initiating window's UI thread and request its
			// content frame in the same Window.Update.
			window.Update(func() { finish(run, err) })
		}()
	} else {
		delegationRequest(m, func(c delegationCaller) (common.WorkbenchBYOKRun, error) {
			return runLiveAssistant(c, input, approved, active.stop)
		}, finish)
	}
	m.refreshDelegation()
}

func (m *mockup) finishLiveAssistant(active *liveAssistantRun, prompt string, scroll *ui.ScrollState, run common.WorkbenchBYOKRun, err error) {
	if active != m.liveAssistantRun {
		return
	}
	thread := active.entry.thread

	m.liveAssistantRun = nil
	thread.lookupTasks = false
	select {
	case <-active.stop:
		return
	default:
	}
	switch {
	case err != nil && common.ProtocolError(err).Code == "STALE_REVISION":
		thread.problem = "提供商配置已变化，请确认后重试。"
		// Disable Send until a fresh snapshot has been rendered. Discard any
		// refresh that started before Core rejected the approval.
		m.delegation.provider.ConfigVersion = ""
		m.delegation.revision++
	case err != nil:
		thread.problem = "无法发送消息，请检查连接后重试。"
	case run.Status == "succeeded" && strings.TrimSpace(run.Reply) != "":
		thread.turns = append(thread.turns, assistantTurn{question: prompt, reply: run.Reply})
		thread.draft = ""
		scroll.ScrollTo(0, math.MaxFloat32, ui.Animation{})
	case run.Status == "cancelled":
		thread.problem = "推理已取消"
	case run.Status == "timed_out":
		thread.problem = "提供商请求超时。"
	default:
		thread.problem = "助理未能回复，请检查提供商设置后重试。"
	}
}

func (m *mockup) liveAssistantMessages(c *ui.Context, thread *liveAssistantThread) {
	for i, turn := range thread.turns {
		components.ChatTurn(c.Key(i), turn.question, turn.reply, nil)
	}
	if active := m.liveAssistantRun; active != nil && active.entry.thread == thread {
		select {
		case <-active.stop:
		default:
			components.UserMessage(c.Key("pending-message"), thread.draft)
		}
	}
}

func (m *mockup) liveAssistantComposer(c *ui.Context, entry assistantEntry, scroll *ui.ScrollState, focus bool) {
	m.visibleLiveAssistant = entry
	thread := entry.thread
	group := ui.Column(c).FillWidth().Gap(6)
	group.Children(func() {
		config := m.delegation.provider
		components.Muted(c.Key("permission"), tr("助理仅提供文本回复。"))
		if config.State == "configured" && config.ConfigVersion != "" {
			label := "发送即允许将对话发送给 %s。"
			if entry.objectID() != "" {
				label = "发送即允许将对话和任务标题、状态及位置发送给 %s。"
			}
			target := config.Endpoint
			if target == "" {
				target = config.Provider
			}
			components.Muted(c.Key("egress"), fmt.Sprintf(tr(label), target+" · "+config.Model))
			if entry.canLookUpTasks() {
				ui.Checkbox(c.Key("task-lookup"), &thread.lookupTasks, tr("允许本次查询工作台任务")).Disabled(m.liveAssistantRun != nil)
				if thread.lookupTasks {
					components.Muted(c.Key("lookup-egress"), tr("查询会共享任务标题和状态、来源类型和临时编号。"))
				}
			}
		}
		provider := components.Action(c.Key("provider"), tr("提供商设置"))
		d := &m.delegation
		if d.settingsFocus && d.settingsAssistantEntry == entry {
			provider.Focus()
			d.settingsAssistantEntry, d.settingsFocus = assistantEntry{}, false
		}
		if provider.Clicked() {
			m.openProviderSettings()
			d.settingsAssistantEntry = entry
		}
		if thread.historyTrimmed {
			components.Muted(c.Key("trimmed"), tr("早期轮次已从发送上下文中省略。"))
		}
		if thread.problem != "" && (m.liveAssistantRun == nil || m.liveAssistantRun.entry != entry) {
			components.Muted(c.Key("problem"), tr(thread.problem))
		}
		if active := m.liveAssistantRun; active != nil {
			// Keep the visible waiting state repaintable even if the
			// completion invalidation is missed. This only schedules view
			// frames, and stops when the run is rendered as finished.
			now := c.Now()
			if active.feedbackUntil.IsZero() {
				timeout := 45 * time.Second
				if active.entry.canLookUpTasks() && active.entry.thread.lookupTasks {
					timeout = 95 * time.Second
				}
				active.feedbackUntil = now.Add(timeout)
			}
			if remaining := active.feedbackUntil.Sub(now); remaining > 0 {
				c.After(min(250*time.Millisecond, remaining))
			}
			if active.entry == entry {
				select {
				case <-active.stop:
					components.Muted(c.Key("cancelling"), tr("正在取消助理请求…"))
				default:
					components.Muted(c.Key("waiting"), tr("正在等待助理回复…"))
					if components.Action(c.Key("cancel"), tr("取消请求")).Clicked() {
						thread.problem = "推理已取消"
						m.stopLiveAssistant()
					}
				}
			} else {
				components.Muted(c.Key("busy"), tr("正在结束上一条助理请求…"))
			}
			return
		}
		if config.State != "configured" {
			components.Muted(c.Key("unconfigured"), tr("请先配置提供商以使用助理。"))
			return
		}
		if config.ConfigVersion == "" {
			if d.refreshing {
				components.Muted(c.Key("provider-refreshing"), tr("正在刷新提供商配置…"))
			} else if components.Action(c.Key("refresh-provider"), tr("刷新提供商配置")).Clicked() {
				m.refreshDelegation()
			}
			return
		}
		if m.delegation.inferenceActive() {
			components.Muted(c.Key("provider-busy"), tr("提供商正在处理另一条请求。"))
			return
		}
		if prompt := components.Composer(c.Key("composer"), &thread.draft, components.ComposerLabels{
			Input: tr("问助理"), Placeholder: tr("发消息给 Apilot…"), Send: tr("发送"), Focus: focus,
		}); prompt != "" {
			m.startLiveAssistant(entry, prompt, scroll, config)
		}
	})
	m.keyboard.editingText = m.keyboard.editingText || group.FocusWithin()
}
