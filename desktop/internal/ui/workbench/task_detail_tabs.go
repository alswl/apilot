package workbench

import (
	"fmt"
	"math"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

const (
	taskLinksTab = iota
	taskCommentsTab
	taskActivityTab
	taskAssistantTab
)

type taskComment struct {
	text string
	at   string
}

type taskDetailUI struct {
	connectorDetail, connectorHeader                    *connectorTaskDetailState
	fieldInventory                                      *connectorTaskDetailState
	fieldTimer                                          *time.Timer
	fieldDraft                                          *detailFieldDraft
	fieldFocus, fieldProblem                            string
	sourceTransportRetry                                *connectorTaskDetailState
	sourceSegments                                      map[string]*connectorTaskDetailState
	sourceIdentity                                      connectorTaskDetailState
	sourceAccess                                        taskSourceAccess
	sourceSection                                       string
	sourceOpen, sourceOpened, sourceDenied, sourceRetry bool
	sourceVisitNeedsConfirmation                        bool
	tab                                                 int
	draft                                               string
	labelInput, labelProblem, labelOriginal             string
	labelPair, focusLabel, sourceOpenFailed             bool
	comments                                            []taskComment
	annotations                                         []common.WorkbenchAnnotation
	annotationsLoaded, annotationsLoading               bool
	annotationSaving                                    bool
	annotationGeneration                                uint64
	annotationID, annotationBody, annotationProblem     string
	localLabelDraft, localLabelProblem                  string
	localLabelSaving                                    bool
}

func (m *mockup) taskDetailUI(id string) *taskDetailUI {
	if m.taskDetails == nil {
		m.taskDetails = make(map[string]*taskDetailUI)
	}
	if m.taskDetails[id] == nil {
		m.taskDetails[id] = &taskDetailUI{}
	}
	return m.taskDetails[id]
}

func (m *mockup) collapseTaskSourceInformation(id string) {
	if detail := m.taskDetails[id]; detail != nil {
		detail.sourceOpen = false
	}
}

func (m *mockup) endTaskSourceVisit() {
	if active := m.liveAssistantRun; active != nil && active.entry.taskID != "" && !active.entry.dialog {
		m.stopLiveAssistant()
	}
	if editor := m.connectorTaskEditor; editor != nil && editor.detail != nil && editor.task.ID == m.taskSourceDetailID {
		m.connectorTaskEditor = nil
	}
	if detail := m.taskDetails[m.taskSourceDetailID]; detail != nil {
		detail.invalidateFieldEvidence()
		detail.fieldDraft, detail.fieldFocus, detail.fieldProblem = nil, "", ""
		detail.sourceOpen, detail.sourceOpened, detail.sourceDenied, detail.sourceRetry = false, false, false, false
		detail.connectorDetail, detail.connectorHeader, detail.sourceSegments = nil, nil, nil
		detail.sourceSection = ""
		detail.sourceTransportRetry = nil
		detail.sourceVisitNeedsConfirmation = true
	}
	m.taskSourceDetailID = ""
}

func (m *mockup) setLiveStale(stale bool) {
	if stale && !m.liveStale {
		if editor := m.connectorTaskEditor; editor != nil && editor.detail != nil {
			m.connectorTaskEditor = nil
		}
		for _, detail := range m.taskDetails {
			detail.invalidateFieldEvidence()
			detail.connectorDetail, detail.connectorHeader, detail.sourceSegments = nil, nil, nil
			detail.sourceRetry = false
			detail.sourceTransportRetry = nil
			detail.sourceVisitNeedsConfirmation = true
		}
	}
	m.liveStale = stale
}

func (m *mockup) taskSourceUnconfirmed() bool {
	return m.live != nil && (m.liveDisconnected || m.liveStale)
}

func (m *mockup) taskDetailUnavailable(c *ui.Context, task *sourceObject) {
	detail := m.taskDetailUI(task.ID)
	switch {
	case m.taskSourceUnconfirmed():
		components.Muted(c.Key("unavailable"), tr("来源详情不可用"))
		if components.Action(c.Key("retry"), tr("重试")).Disabled(m.liveBusy).Clicked() {
			m.refreshLive()
		}
	case detail.sourceDenied:
		components.Muted(c.Key("denied"), tr("来源详情不可用")+" · "+tr("来源访问被拒绝"))
		if components.Action(c.Key("retry"), tr("重试")).Disabled(detail.sourceRetry).Clicked() {
			m.retryTaskSourceAccess(task, detail)
		}
		if components.Action(c.Key("connections"), tr("前往连接")).Clicked() {
			m.openTaskConnections()
		}
	case detail.sourceTransportRetry != nil:
		state := detail.sourceTransportRetry
		components.Muted(c.Key("unconfirmed"), tr("无法确认来源访问"))
		if components.Action(c.Key("retry"), tr("重试")).Disabled(state.loading).Clicked() {
			m.loadConnectorTaskSegment(task.ID, state, state.retryPage)
		}
	default:
		components.Muted(c.Key("pending"), tr("正在读取来源详情"))
	}
}

func (m *mockup) retryTaskSourceAccess(task *sourceObject, detail *taskDetailUI) {
	detail.sourceRetry, detail.sourceVisitNeedsConfirmation = true, true
	detail.connectorDetail = m.newSourceSegment(task, "description")
	m.loadConnectorTaskSegment(task.ID, detail.connectorDetail, "")
}

func (m *mockup) prepareTaskSource(task *sourceObject) bool {
	if m.taskSourceDetailID != "" && m.taskSourceDetailID != task.ID {
		m.endTaskSourceVisit()
		m.collapseTaskSourceInformation(task.ID)
	}
	m.taskSourceDetailID = task.ID
	detail := m.taskDetailUI(task.ID)
	if task.SourceVerificationPending {
		return true
	}
	id := detail.sourceIdentity
	revision := m.connectorMappingRevision(task.ConnectionID)
	access := taskScopeAccess(m.connectorParents, task.ConnectionID)
	if access != detail.sourceAccess || id.version != task.TargetVersion || id.scopeID != task.ConnectionID ||
		id.connectionVersion != task.ConnectionVersion || id.mappingRevision != revision {
		if id.scopeID != "" {
			detail.invalidateFieldEvidence()
			detail.connectorDetail = nil
		}
		detail.sourceIdentity = *m.newSourceSegment(task, "")
		detail.sourceAccess = access
		detail.sourceSegments, detail.sourceSection = nil, ""
		detail.sourceDenied, detail.sourceRetry = false, false
		detail.sourceTransportRetry = nil
	}
	if detail.sourceDenied || detail.sourceTransportRetry != nil || task.Kind != common.WorkbenchLocal && m.taskSourceUnconfirmed() {
		return false
	}
	if m.live != nil {
		m.taskFieldInventoryState(task, detail)
	}
	if detail.sourceVisitNeedsConfirmation && m.live != nil && m.isManagedConnector(task.Kind) &&
		(detail.fieldInventory == nil || detail.fieldInventory.problem == "") {
		header, body := m.taskHeaderState(task), m.taskDescriptionState(task, detail)
		for _, state := range []*connectorTaskDetailState{header, body} {
			if !state.loaded {
				m.loadConnectorTaskSegment(task.ID, state, "")
			}
		}
		detail.sourceVisitNeedsConfirmation = !header.loaded || !body.loaded
		return !detail.sourceVisitNeedsConfirmation
	}
	return true
}

func (m *mockup) detailSizeButton(c *ui.Context) {
	icon, label := "arrow.up.left.and.arrow.down.right", "全宽打开任务详情"
	if m.layout.detailExpanded {
		icon, label = "arrow.down.right.and.arrow.up.left", "还原任务详情"
	}
	hint := tr(label)
	backToList := m.layout.singleTaskPane || m.usesTaskListDiscovery() && m.layout.detailExpanded
	if backToList {
		icon, hint = "chevron.left", fmt.Sprintf(tr("返回 %s"), tr("列表"))
	}
	if components.IconButton(c, icon, hint, false).Clicked() {
		if backToList {
			m.leaveTaskDetail()
		} else {
			m.layout.detailExpanded = !m.layout.detailExpanded
			m.layout.focusDetail = true
		}
		c.Invalidate()
	}
}

func (m *mockup) taskDetailTabs(c *ui.Context, object *sourceObject, detail *taskDetailUI, thread *assistantThread) {
	ui.Column(c.Key("tab-strip")).FillWidth().Children(func() {
		commentTab := "评论"
		if m.live != nil {
			commentTab = "批注"
		}
		components.SegmentedChoice(c.Key("tabs"), tr("任务内容"), []string{tr("链接"), tr(commentTab), tr("活动"), tr("助理")}, &detail.tab)
		ui.Divider(c.Key("tab-border"))
	})
	switch detail.tab {
	case taskLinksTab:
		if excerpt := object.NativeFields["excerpt"]; excerpt != "" {
			components.ContentSection(c.Key("source-excerpt"), tr("来源摘录"), func() {
				components.Muted(c, m.sourceText(object.Locator))
				components.Body(c, tr(excerpt))
			})
		}
		m.taskLinks(c.Key("links"), object)
		if len(object.Related) == 0 && object.NativeFields["excerpt"] == "" {
			components.Muted(c.Key("empty"), tr("暂无链接"))
		}
	case taskCommentsTab:
		if m.live != nil {
			if !detail.annotationsLoaded && !detail.annotationsLoading {
				m.loadTaskAnnotations(object.ID, detail)
			}
			if detail.annotationsLoading {
				components.Muted(c.Key("loading"), tr("正在读取批注…"))
			}
			if detail.annotationsLoaded && len(detail.annotations) == 0 {
				components.Muted(c.Key("empty"), tr("暂无批注"))
			}
			for _, annotation := range detail.annotations {
				ui.Column(c.Key(annotation.ID)).FillWidth().Gap(4).Children(func() {
					components.AssistantMessage(c.Key("body"), tr("我"), annotation.CreatedAt, func() { components.Body(c, annotation.Body) })
					if components.IconButton(c.Key("remove"), "trash", tr("删除批注"), detail.annotationSaving).Clicked() {
						m.deleteTaskAnnotation(object.ID, detail, annotation.ID)
					}
				})
			}
			if detail.annotationProblem != "" {
				components.Muted(c.Key("error"), detail.annotationProblem)
				if components.Action(c.Key("retry"), tr("重新读取批注")).Clicked() {
					m.loadTaskAnnotations(object.ID, detail)
				}
			}
			return
		}
		if len(detail.comments) == 0 {
			components.Muted(c.Key("empty"), tr("暂无评论"))
		}
		for i, comment := range detail.comments {
			components.AssistantMessage(c.Key(i), tr("我"), comment.at, func() { components.Body(c, comment.text) })
		}
	case taskActivityTab:
		m.taskActivity(c.Key("activity"), object)
		if len(object.Activity) == 0 {
			components.Muted(c.Key("empty"), tr("暂无活动"))
		}
	case taskAssistantTab:
		if m.liveAssistantEnabled() {
			ask := components.Action(c.Key("task-assistant-dialog"), tr("在弹窗中询问此任务"))
			if m.restoreAssistantFocus && m.assistantTaskID == object.ID {
				ask.Focus()
			}
			if ask.Clicked() {
				m.openLiveAssistantDialog(object.ID)
			}
			if m.conversations.api != nil {
				m.storedTaskConversations(c.Key("stored"), object)
			} else {
				m.liveAssistantMessages(c, &thread.live)
			}
			return
		}
		for i, turn := range thread.turns {
			components.ConversationTurn(c.Key(i), turn.question, turn.reply, nil)
		}
	}
}

func (m *mockup) taskCommentComposer(c *ui.Context, object *sourceObject, detail *taskDetailUI, scroll *ui.ScrollState) {
	group := ui.Column(c).FillWidth()
	group.Children(func() {
		if m.live != nil && detail.annotationSaving {
			components.Muted(c.Key("saving"), tr("正在保存批注…"))
			return
		}
		labels := components.ComposerLabels{Input: tr("任务评论"), Placeholder: tr("添加评论…"), Send: tr("发表评论")}
		if m.live != nil {
			labels = components.ComposerLabels{Input: tr("任务批注"), Placeholder: tr("添加批注…"), Send: tr("保存批注")}
		}
		if comment := components.Composer(c.Key("input"), &detail.draft, labels); comment != "" {
			if m.live != nil {
				m.saveTaskAnnotation(object.ID, detail, comment)
				return
			}
			detail.comments = append(detail.comments, taskComment{text: comment, at: time.Now().Format("15:04")})
			detail.draft = ""
			scroll.ScrollTo(0, math.MaxFloat32, ui.Animation{})
		}
	})
	m.keyboard.editingText = m.keyboard.editingText || group.FocusWithin()
}
