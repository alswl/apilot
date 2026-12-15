package workbench

import (
	"cmp"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

const conversationPageSize = 20

type storedConversation struct {
	viewed                   int64
	meta                     common.WorkbenchConversation
	thread                   liveAssistantThread
	scroll                   ui.ScrollState
	turns                    []common.WorkbenchConversationTurn
	before                   int64
	loaded, loading, deleted bool
	loadingOlder, namingPoll bool
	problem                  string
}

func (s *storedConversation) title() string {
	if s != nil && s.meta.Title != "" {
		return s.meta.Title
	}
	return tr("新会话")
}

func (s *storedConversation) apply(meta common.WorkbenchConversation) {
	if s.meta.Revision > meta.Revision {
		return
	}
	// A delayed list or detail response can predate the one-time title commit.
	if s.meta.Title != "" && meta.Title == "" {
		meta.Title, meta.TitlePending = s.meta.Title, false
	}
	s.meta = meta
}

type conversationPage struct {
	items                 []*storedConversation
	loaded, loading, more bool
	epoch                 uint64
	problem               string
}

type storedConversationCollection struct {
	scope                                conversationScope
	active                               *storedConversation
	scratch                              *storedConversation
	sessions                             map[string]*storedConversation
	recent, search                       conversationPage
	query                                string
	searchScroll                         ui.ScrollState
	showTaskList                         bool
	focusComposer, focusSearch, focusNew bool
	focusRow, focusOrigin, focusDelete   string
}

type storedConversationRun struct {
	group   *storedConversationCollection
	session *storedConversation
	stop    chan struct{}
	prompt  string
}

type conversationDeletion struct {
	group               *storedConversationCollection
	session             *storedConversation
	origin              string
	open, busy, focused bool
	problem             string
}

type storedConversations struct {
	api      *conversationRemote
	clientID string
	groups   map[conversationScope]*storedConversationCollection
	visible  *storedConversation
	run      *storedConversationRun
	deletion *conversationDeletion
}

func (m *mockup) conversationGroup(scope conversationScope) *storedConversationCollection {
	if m.conversations.groups == nil {
		m.conversations.groups = make(map[conversationScope]*storedConversationCollection)
	}
	group := m.conversations.groups[scope]
	if group == nil {
		group = &storedConversationCollection{scope: scope, sessions: make(map[string]*storedConversation)}
		m.conversations.groups[scope] = group
	}
	return group
}

func (m *mockup) conversationWork(work func() func()) {
	win := m.win
	if win == nil {
		work()()
		return
	}
	go func() {
		done := work()
		win.Update(func() {
			if m.win == win && !win.IsDestroyed() {
				done()
			}
		})
	}()
}

func (m *mockup) loadConversationPage(group *storedConversationCollection, page *conversationPage, query string, appendPage bool) {
	if appendPage && page.loading {
		return
	}
	page.epoch++
	epoch := page.epoch
	page.loading, page.problem = true, ""
	offset := 0
	if appendPage {
		offset = len(page.items)
	}
	api := m.conversations.api
	m.conversationWork(func() func() {
		rows, err := api.list(group.scope, query, offset)
		return func() {
			if page.epoch != epoch {
				return
			}
			page.loading = false
			if err != nil {
				page.problem = conversationError(err)
				return
			}
			if !appendPage {
				page.items = nil
			}
			for _, meta := range rows {
				item := group.sessions[meta.ID]
				if item == nil {
					item = &storedConversation{}
					group.sessions[meta.ID] = item
				}
				if item.deleted || slices.Contains(page.items, item) {
					continue
				}
				item.apply(meta)
				page.items = append(page.items, item)
			}
			page.loaded, page.more = true, len(rows) == conversationPageSize
			if page == &group.recent && group.active == nil {
				if len(page.items) > 0 {
					group.active = page.items[0]
				} else {
					group.newDraft()
				}
			}
		}
	})
}

func (g *storedConversationCollection) newDraft() {
	if g.scratch == nil || g.scratch.deleted {
		g.scratch = &storedConversation{loaded: true}
	}
	g.active, g.focusComposer = g.scratch, true
}

func (g *storedConversationCollection) recentSessions() []*storedConversation {
	items := slices.Clone(g.recent.items)
	for _, item := range g.sessions {
		if item.viewed != 0 && !item.deleted && !slices.Contains(items, item) {
			items = append(items, item)
		}
	}
	slices.SortFunc(items, func(a, b *storedConversation) int {
		if order := cmp.Compare(max(b.meta.UpdatedAt, b.viewed), max(a.meta.UpdatedAt, a.viewed)); order != 0 {
			return order
		}
		return cmp.Compare(a.meta.ID, b.meta.ID)
	})
	return items
}

func (m *mockup) closeStoredConversations() {
	m.stopStoredConversation()
	m.conversations.run, m.conversations.deletion = nil, nil
	for _, group := range m.conversations.groups {
		for _, page := range []*conversationPage{&group.recent, &group.search} {
			page.epoch++
			page.loaded, page.loading, page.problem = false, false, ""
		}
		for _, session := range group.sessions {
			session.loaded, session.loading, session.loadingOlder, session.namingPoll = false, false, false, false
			session.problem = ""
		}
	}
}

func (m *mockup) stopStoredConversation() {
	if active := m.conversations.run; active != nil {
		select {
		case <-active.stop:
		default:
			close(active.stop)
		}
	}
}

func (m *mockup) selectStoredConversation(group *storedConversationCollection, session *storedConversation) {
	if group.active != session {
		m.stopStoredConversation()
		group.active = session
		session.loaded = false
	}
	session.viewed = time.Now().UnixMilli()
	group.focusComposer = true
}

func (m *mockup) loadStoredConversation(group *storedConversationCollection, session *storedConversation, older bool) {
	if session.meta.ID == "" || session.loading || session.loadingOlder || session.deleted {
		return
	}
	session.loading, session.loadingOlder = !older, older
	if !older {
		session.problem = ""
	}
	api, id := m.conversations.api, session.meta.ID
	before := int64(0)
	if older {
		before = session.before
	}
	m.conversationWork(func() func() {
		value, err := api.detail(group.scope, id, before)
		return func() {
			session.loading, session.loadingOlder, session.namingPoll = false, false, false
			if session.deleted {
				return
			}
			if err != nil {
				session.problem = conversationError(err)
				return
			}
			if value.Conversation.Revision < session.meta.Revision {
				return
			}
			session.apply(value.Conversation)
			if older {
				session.turns = append(value.Turns, session.turns...)
			} else if len(session.turns) > 0 && len(value.Turns) > 0 {
				at := slices.IndexFunc(session.turns, func(turn common.WorkbenchConversationTurn) bool {
					return turn.Sequence >= value.Turns[0].Sequence
				})
				if at < 0 {
					at = len(session.turns)
				}
				session.turns = append(session.turns[:at], value.Turns...)
			} else {
				session.turns = value.Turns
			}
			if !session.loaded && !older && group.scope == workbenchConversationScope {
				session.scroll.ScrollTo(0, math.MaxFloat32, ui.Animation{})
			}
			session.loaded = true
			if older || len(session.turns) == len(value.Turns) {
				session.before = value.Before
			}
			if session.meta.TitlePending && m.win != nil {
				session.namingPoll = true
				m.after(450*time.Millisecond, func() {
					session.namingPoll = false
					m.loadStoredConversation(group, session, false)
				})
			}
		}
	})
}

func (m *mockup) sendStoredConversation(group *storedConversationCollection, session *storedConversation, prompt string, allowTitle bool) {
	if m.conversations.run != nil || m.liveAssistantRun != nil {
		return
	}
	if !validConversationMessage(prompt) {
		session.thread.problem = "消息必须是有效文本，且不能超过 8 KiB。"
		return
	}
	provider := m.delegation.provider
	input := common.WorkbenchConversationSend{
		RequestID: common.ID(), ClientID: m.conversations.clientID, ExpectedRevision: session.meta.Revision,
		Message: prompt, ConfigVersion: provider.ConfigVersion, AllowEgress: true,
		AllowTaskLookup: group.scope.kind == "workbench" && session.thread.lookupTasks, AllowTitleEgress: allowTitle,
	}
	active := &storedConversationRun{group: group, session: session, stop: make(chan struct{}), prompt: prompt}
	m.conversations.run = active
	session.thread.problem = ""
	if session.meta.ID != "" {
		m.runStoredConversation(active, input)
		return
	}
	api := m.conversations.api
	m.conversationWork(func() func() {
		var created common.WorkbenchConversation
		err := api.call(http.MethodPost, "", group.scope, nil, map[string]string{"context": group.scope.kind, "task_id": group.scope.taskID}, &created)
		return func() {
			if m.conversations.run != active {
				return
			}
			if err != nil {
				m.finishStoredConversation(active, common.WorkbenchConversationRequest{}, err)
				return
			}
			session.apply(created)
			session.viewed = time.Now().UnixMilli()
			group.sessions[created.ID] = session
			if group.scratch == session {
				group.scratch = nil
			}
			m.runStoredConversation(active, input)
		}
	})
}

func (m *mockup) runStoredConversation(active *storedConversationRun, input common.WorkbenchConversationSend) {
	api, scope, id := m.conversations.api, active.group.scope, active.session.meta.ID
	m.conversationWork(func() func() {
		run, err := runStoredConversation(api, scope, id, input, active.stop)
		return func() { m.finishStoredConversation(active, run, err) }
	})
}

func (m *mockup) finishStoredConversation(active *storedConversationRun, run common.WorkbenchConversationRequest, err error) {
	if m.conversations.run != active {
		return
	}
	m.conversations.run = nil
	group, session := active.group, active.session
	if session.deleted {
		return
	}
	switch {
	case err != nil:
		session.thread.problem = conversationError(err)
		if common.ProtocolError(err).Code == "STALE_REVISION" {
			m.refreshDelegation()
		}
	case run.Status == "succeeded" && strings.TrimSpace(session.thread.draft) == active.prompt:
		session.thread.draft = ""
	case run.Status == "cancelled" || run.Status == "interrupted":
		session.thread.problem = "推理已取消"
	case run.Status == "failed":
		session.thread.problem = "助理未能回复，请重试。"
	}
	session.thread.lookupTasks = false
	session.loaded = session.meta.ID == ""
	if session.meta.ID != "" {
		m.loadStoredConversation(group, session, false)
		m.loadConversationPage(group, &group.recent, "", false)
	}
	if group.active == session {
		group.focusComposer = true
	}
}

func (m *mockup) deleteStoredConversation(deletion *conversationDeletion) {
	group, session := deletion.group, deletion.session
	deletion.busy, deletion.problem = true, ""
	api, id := m.conversations.api, session.meta.ID
	m.conversationWork(func() func() {
		err := api.call(http.MethodDelete, "/"+url.PathEscape(id), group.scope, nil, nil, nil)
		return func() {
			deletion.busy = false
			if err != nil {
				deletion.problem = conversationError(err)
				return
			}
			rows := group.recentSessions()
			wasCurrent := group.active == session
			*session = storedConversation{meta: common.WorkbenchConversation{ID: id}, deleted: true}
			if run := m.conversations.run; run != nil && run.session == session {
				m.stopStoredConversation()
			}
			if deletion.origin == "library" {
				rows = group.search.items
			}
			row := slices.Index(rows, session)
			group.recent.items = slices.DeleteFunc(group.recent.items, func(item *storedConversation) bool { return item == session })
			group.search.items = slices.DeleteFunc(group.search.items, func(item *storedConversation) bool { return item == session })
			if wasCurrent {
				group.active = nil
				if remaining := group.recentSessions(); len(remaining) > 0 {
					group.active = remaining[0]
				}
				group.focusComposer = true
			}
			deletion.open = false
			m.conversations.deletion = nil
			if deletion.origin == "library" {
				if len(group.search.items) > 0 {
					group.focusRow = group.search.items[min(max(row, 0), len(group.search.items)-1)].meta.ID
					group.focusOrigin = "library"
				} else {
					group.focusSearch = true
				}
			}
			if deletion.origin == "task" || (deletion.origin == "sidebar" && (m.page != nowPage || !wasCurrent)) {
				if remaining := group.recentSessions(); len(remaining) > 0 {
					group.focusRow = remaining[min(max(row, 0), len(remaining)-1)].meta.ID
					group.focusOrigin = deletion.origin
				} else {
					group.focusNew = true
				}
			}
			m.loadConversationPage(group, &group.recent, "", false)
			if deletion.origin == "library" {
				m.loadConversationPage(group, &group.search, group.query, false)
			}
		}
	})
}
