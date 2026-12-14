package workbench

import (
	"errors"
	"fmt"
	"math"
	"net/url"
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
}

type assistantEntry struct {
	thread *liveAssistantThread
	taskID string
	dialog bool
}

type liveAssistantRun struct {
	entry assistantEntry
	stop  chan struct{}
}

func (m *mockup) liveAssistantEnabled() bool {
	return m.hosted && m.delegationCaller() != nil
}

func (t *liveAssistantThread) request(prompt, taskID string) (common.WorkbenchBYOKRunInput, bool, bool) {
	const messageLimit, historyLimit, turnLimit = 8 << 10, 48 << 10, 11
	input := common.WorkbenchBYOKRunInput{Purpose: "assistant_chat", ObjectID: taskID, AllowEgress: true}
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
	config, err := delegationCall[common.WorkbenchBYOKStatus](c, "workbench.byok.status", nil)
	if err != nil {
		return empty, err
	}
	if config.State != "configured" || config.Provider != approved.Provider || config.Endpoint != approved.Endpoint ||
		config.Model != approved.Model || config.TokenLimitField != approved.TokenLimitField {
		return empty, common.Err("STALE_REVISION", "Provider changed")
	}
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

func (m *mockup) startLiveAssistant(entry assistantEntry, prompt string, scroll *ui.ScrollState) {
	if m.liveAssistantRun != nil || m.delegation.provider.State != "configured" || m.delegation.inferenceActive() {
		return
	}
	thread := entry.thread
	input, trimmed, valid := thread.request(prompt, entry.taskID)
	if !valid {
		thread.problem = "消息必须是有效文本，且不能超过 8 KiB。"
		return
	}
	thread.problem, thread.historyTrimmed = "", trimmed
	scroll.ScrollTo(0, math.MaxFloat32, ui.Animation{})
	active := &liveAssistantRun{entry: entry, stop: make(chan struct{})}
	m.liveAssistantRun = active
	approved := m.delegation.provider
	delegationRequest(m, func(c delegationCaller) (common.WorkbenchBYOKRun, error) {
		return runLiveAssistant(c, input, approved, active.stop)
	}, func(run common.WorkbenchBYOKRun, err error) {
		m.finishLiveAssistant(active, prompt, scroll, run, err)
		m.refreshDelegation()
	})
	m.refreshDelegation()
}

func (m *mockup) finishLiveAssistant(active *liveAssistantRun, prompt string, scroll *ui.ScrollState, run common.WorkbenchBYOKRun, err error) {
	if active != m.liveAssistantRun {
		return
	}
	thread := active.entry.thread

	m.liveAssistantRun = nil
	select {
	case <-active.stop:
		return
	default:
	}
	switch {
	case err != nil && common.ProtocolError(err).Code == "STALE_REVISION":
		thread.problem = "提供商配置已变化，请确认后重试。"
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

func (m *mockup) liveAssistantComposer(c *ui.Context, entry assistantEntry, scroll *ui.ScrollState, focus bool, obsidian bool) {
	m.visibleLiveAssistant = entry
	thread := entry.thread
	group := ui.Column(c).FillWidth().Gap(6)
	group.Children(func() {
		config := m.delegation.provider
		components.Muted(c.Key("permission"), tr("助理仅提供文本回复。"))
		if config.State == "configured" {
			label := "发送即允许将对话发送给 %s。"
			if obsidian {
				label = "发送即允许将对话和任务标题、状态及位置发送给 %s。"
			}
			destination, _ := url.Parse(config.Endpoint)
			host := config.Provider
			if destination != nil && destination.Host != "" {
				host = destination.Host
			}
			components.Muted(c.Key("egress"), fmt.Sprintf(tr(label), host+" · "+config.Model))
		}
		provider := ui.Button(c.Key("provider"), tr("提供商设置"))
		d := &m.delegation
		if d.settingsFocus && !d.settingsOpen && d.settingsAssistantEntry == entry {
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
			if active.entry == entry {
				select {
				case <-active.stop:
					components.Muted(c.Key("cancelling"), tr("正在取消助理请求…"))
				default:
					components.Muted(c.Key("waiting"), tr("正在等待助理回复…"))
					if ui.Button(c.Key("cancel"), tr("取消请求")).Clicked() {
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
		if m.delegation.inferenceActive() {
			components.Muted(c.Key("provider-busy"), tr("提供商正在处理另一条请求。"))
			return
		}
		if prompt := components.Composer(c.Key("composer"), &thread.draft, components.ComposerLabels{
			Input: tr("问助理"), Placeholder: tr("发消息给 Apilot…"), Send: tr("发送"), Focus: focus,
		}); prompt != "" {
			m.startLiveAssistant(entry, prompt, scroll)
		}
	})
	m.keyboard.editingText = m.keyboard.editingText || group.FocusWithin()
}
