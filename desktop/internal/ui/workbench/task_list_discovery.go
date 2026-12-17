package workbench

import (
	"context"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type taskListDiscovery struct {
	otherLabels                            []string
	matchAll                               bool
	text, state, label, sourceID, assignee string
	countRequest                           *taskListCountRequest
	countCancel                            context.CancelFunc
	counts                                 *common.WorkbenchTaskQueryResult
	input                                  common.WorkbenchTaskQuery
	page, resultPage, autoLimit            int
	selectEdge                             int
	openEdgeDetail, returnHidden           bool
	result                                 *common.WorkbenchTaskQueryResult
	err                                    error
	restarted                              bool
	cancel                                 context.CancelFunc
}

func (m *mockup) hasTaskListDiscovery() bool {
	return m.hosted && m.live != nil && m.adaptiveLayout() && m.customQuery.path != ""
}

func (m *mockup) usesTaskListDiscovery() bool {
	return m.hasTaskListDiscovery() && m.tasksPanel == tasksListPanel
}

func (q *taskListDiscovery) filtered() bool {
	return q.hasFacets() || (q.state != "" && q.state != "open")
}

func (q *taskListDiscovery) hasFacets() bool {
	return strings.TrimSpace(q.text) != "" || q.label != "" || q.sourceID != "" || q.assignee != ""
}

func (q *taskListDiscovery) clearFilters() {
	q.otherLabels = nil
	q.matchAll = false
	q.text, q.state, q.label, q.sourceID, q.assignee = "", "", "", "", ""
}

func (q *taskListDiscovery) stop() {
	if q.cancel != nil {
		q.cancel()
		q.cancel = nil
	}
}

func (q *taskListDiscovery) cancelEdgeDetail() {
	q.openEdgeDetail, q.returnHidden = false, false
}

func (q *taskListDiscovery) leave() {
	q.stop()
	if q.countCancel != nil {
		q.countCancel()
		q.countCancel = nil
	}
	q.allowCountRetry()
	q.cancelEdgeDetail()
}

func (q *taskListDiscovery) allowCountRetry() {
	// Rearm an unknown result only at a navigation or reset boundary.
	if q.countCancel == nil && q.counts == nil {
		q.countRequest = nil
	}
}

func (q *taskListDiscovery) reset() {
	q.leave()
	q.result, q.err = nil, nil
	q.page, q.selectEdge, q.restarted = 0, 0, false
}

var taskListSortFields = map[string]string{
	"title": "task.title", "status": "task.status", "priority": "task.priority", "source": "task.source_id",
	"due": "task.due", "updated": "task.updated", "assignee": "task.assignees",
	"file": "native.file", "path": "native.path", "section": "native.section",
}

func (m *mockup) nativeTaskListSort() ui.SortOrder {
	sort := m.effectiveLegacyTaskSort()
	if taskListSortFields[sort.Column] == "" {
		return ui.SortOrder{Column: "title"}
	}
	return sort
}

func (m *mockup) taskListInput() common.WorkbenchTaskQuery {
	q := &m.taskList
	sort := m.nativeTaskListSort()
	input := common.WorkbenchTaskQuery{
		ListQuery: q.text, Timezone: m.customQuery.config.Timezone,
		Display: common.WorkbenchQueryDisplay{Layout: "list", SortBy: taskListSortFields[sort.Column], Descending: sort.Descending},
		Limit:   m.taskPageSizeOverride,
	}
	if input.Timezone == "" {
		input.Timezone = "UTC"
	}
	if input.Limit <= 0 {
		input.Limit = q.autoLimit
		if input.Limit == 0 {
			input.Limit = defaultTaskPageSize
		}
	}
	input.Limit = min(input.Limit, 100)
	switch q.state {
	case "open":
		input.States = []string{"open", "in_progress", "unknown"}
	case "done":
		input.States = []string{"done", "cancelled"}
	case "":
	default:
		input.States = []string{q.state}
	}
	var conditions []string
	if q.label != "" {
		expr := strconv.Quote(q.label) + " in task.labels"
		if len(q.otherLabels) > 0 {
			op := " || "
			if q.matchAll {
				op = " && "
			}
			parts := []string{expr}
			for _, label := range q.otherLabels {
				parts = append(parts, strconv.Quote(label)+" in task.labels")
			}
			expr = "(" + strings.Join(parts, op) + ")"
		}
		conditions = append(conditions, expr)
	}
	if q.assignee != "" {
		conditions = append(conditions, strconv.Quote(q.assignee)+" in task.assignees")
	}
	input.Expression = strings.Join(conditions, " && ")
	if q.sourceID != "" {
		input.SourceIDs = []string{q.sourceID}
	} else {
		for _, connection := range m.connectionsData {
			input.SourceIDs = append(input.SourceIDs, connection.ID)
		}
		slices.Sort(input.SourceIDs)
	}
	return input
}

func readTaskListPage(ctx context.Context, remote taskQueryRunner, input common.WorkbenchTaskQuery, page int, snapshot *common.WorkbenchTaskQueryResult) (common.WorkbenchTaskQueryResult, int, bool, error) {
	request := input
	if snapshot == nil {
		page = 0
	}
	if snapshot != nil {
		request.Offset = page * input.Limit
		request.RequiredRevision, request.AsOfDate, request.PageToken = snapshot.Revision, snapshot.AsOfDate, snapshot.PageToken
	}
	result, err := remote.QueryWorkbenchTasks(ctx, request)
	if err != nil && common.ProtocolError(err).Code == "STALE_REVISION" {
		result, err = remote.QueryWorkbenchTasks(ctx, input)
		return result, 0, snapshot != nil, err
	}
	return result, page, false, err
}

func (m *mockup) updateTaskListInput(input common.WorkbenchTaskQuery) {
	q := &m.taskList
	if m.taskPageSizeOverride == 0 && (q.cancel != nil || q.err != nil) {
		// Measuring the viewport can change the automatic limit while a query
		// is in flight or after its diagnostic has changed the search row.
		atCurrentLimit := input
		atCurrentLimit.Limit = q.input.Limit
		if reflect.DeepEqual(q.input, atCurrentLimit) {
			return
		}
	}
	if reflect.DeepEqual(q.input, input) {
		return
	}
	initial := q.input.Limit == 0
	q.reset()
	q.input = input
	if !initial {
		m.clearTaskListSelection()
	}
}

func (m *mockup) fitTaskListPage(size int) {
	q := &m.taskList
	q.autoLimit = size
	if q.input.Limit == 0 || q.input.Limit == size || q.cancel != nil || q.err != nil {
		return
	}
	input := m.taskListInput()
	input.Limit = q.input.Limit
	if !reflect.DeepEqual(input, q.input) {
		return
	}
	if q.result == nil && q.page == 0 {
		q.input.Limit = size
		return
	}
	if m.taskListResult() == nil {
		return
	}
	anchor := q.page * q.input.Limit
	if selected := slices.IndexFunc(q.result.Items, func(item common.WorkbenchQueryItem) bool {
		return item.Task.ID == m.taskSelection
	}); selected >= 0 {
		anchor += selected
	}
	q.input.Limit, q.page, q.resultPage = size, anchor/size, -1
	m.layout.revealSelection = m.taskSelection != ""
}

func (m *mockup) ensureTaskList() {
	q := &m.taskList
	m.updateTaskListInput(m.taskListInput())
	if m.win == nil || !m.liveLoaded || m.liveStale || m.liveDisconnected || m.liveError || q.cancel != nil || q.err != nil {
		return
	}
	if q.result != nil && (q.result.Revision != m.customQuery.liveRevision || taskListDateChanged(q.input.Timezone, q.result.AsOfDate, time.Now())) {
		wasPaged := q.page > 0 || q.resultPage > 0
		q.reset()
		q.restarted = wasPaged
		if wasPaged {
			m.clearTaskListSelection()
		}
	}
	if q.result != nil && q.resultPage == q.page {
		m.ensureTaskListCounts()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	q.cancel = cancel
	remote, window := m.live, m.win
	input, page, snapshot := q.input, q.page, q.result
	go func() {
		if page == 0 {
			timer := time.NewTimer(120 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
		result, actual, restarted, err := readTaskListPage(ctx, remote, input, page, snapshot)
		mygo.RunOnMain(func() {
			if ctx.Err() != nil || window.IsDestroyed() || !m.usesTaskListDiscovery() || m.page != tasksPage {
				return
			}
			q.stop()
			q.page, q.resultPage, q.err = actual, actual, err
			q.restarted = q.restarted || restarted
			if err != nil {
				q.result = nil
			} else if m.liveStale || result.Revision != m.customQuery.liveRevision {
				q.restarted = q.restarted || q.page > 0
				q.result, q.page, q.selectEdge = nil, 0, 0
				q.cancelEdgeDetail()
				m.refreshLive()
			} else {
				q.result = &result
				m.finishTaskListSelection(restarted)
			}
			window.Invalidate()
		})
	}()
}

func taskListDateChanged(timezone, asOf string, now time.Time) bool {
	zone, err := time.LoadLocation(timezone)
	return err == nil && now.In(zone).Format(time.DateOnly) != asOf
}

func (m *mockup) clearTaskListSelection() {
	if m.inspector {
		m.closeInspector()
	}
	if m.keyboard.editingText || m.keyboard.focusSearch {
		m.restoreTaskFocus = false
	}
	m.taskSelection = ""
	m.pageScroll[tasksPage].ScrollTo(0, 0, ui.Animation{})
}

func (m *mockup) finishTaskListSelection(restarted bool) {
	q := &m.taskList
	searchOwnsFocus := m.keyboard.editingText || m.keyboard.focusSearch
	defer func() {
		q.selectEdge = 0
		q.cancelEdgeDetail()
		if searchOwnsFocus {
			m.restoreTaskFocus = false
			m.keyboard.focusSearch = true
		}
	}()
	if restarted {
		m.clearTaskListSelection()
		return
	}
	rows := m.taskListRows()
	if q.selectEdge != 0 && len(rows) > 0 {
		edge := 0
		if q.selectEdge < 0 {
			edge = len(rows) - 1
		}
		if q.openEdgeDetail && !searchOwnsFocus {
			m.openFullTask(rows[edge])
			m.layout.detailReturnHidden = q.returnHidden
		} else {
			m.selectTask(rows[edge])
		}
	} else if !m.inspector && !slices.ContainsFunc(rows, func(index int) bool { return m.objects[index].ID == m.taskSelection }) {
		m.taskSelection = ""
	}
}

func (m *mockup) taskListResult() *common.WorkbenchTaskQueryResult {
	q := &m.taskList
	if q.cancel != nil || q.err != nil || q.resultPage != q.page || m.liveError || m.liveStale || m.liveDisconnected {
		return nil
	}
	return q.result
}

func (m *mockup) taskListRows() []int {
	result := m.taskListResult()
	if result == nil {
		return nil
	}
	rows := make([]int, 0, len(result.Items))
	for _, item := range result.Items {
		if index, ok := m.customQuery.objectIndex[item.Task.ID]; ok {
			rows = append(rows, index)
		}
	}
	return rows
}

func (m *mockup) taskListPagePosition() (int, int) {
	q := &m.taskList
	if m.taskListResult() == nil || q.input.Limit == 0 {
		return 0, 1
	}
	return q.page, max(1, (q.result.QueryTotal+q.input.Limit-1)/q.input.Limit)
}

func (m *mockup) browseTaskListPage(delta, edge int) bool {
	if m.taskListResult() == nil {
		return false
	}
	page, pages := m.taskListPagePosition()
	if page+delta < 0 || page+delta >= pages {
		return false
	}
	m.taskList.allowCountRetry()
	m.taskList.page, m.taskList.selectEdge = page+delta, edge
	m.taskList.openEdgeDetail = edge != 0 && m.inspector
	m.taskList.returnHidden = m.layout.detailReturnHidden
	m.taskList.restarted = false
	// Forget the previous page's keyed row before selecting an edge on a different page.
	m.taskTable.Choose(-1)
	m.clearTaskListSelection()
	m.layout.focusDetail = false
	m.restoreTaskFocus = true
	return true
}

func taskListCountsInput(input common.WorkbenchTaskQuery) common.WorkbenchTaskQuery {
	// Keep filtering semantics (including List syntax), but group the same
	// matches across all states before paginating any rows.
	input.States = nil
	input.Limit = 1
	input.Display = common.WorkbenchQueryDisplay{Layout: "board"}
	return input
}

type taskListCountRequest struct {
	input    common.WorkbenchTaskQuery
	revision int64
	date     string
}

func (r taskListCountRequest) matches(result *common.WorkbenchTaskQueryResult) bool {
	return result != nil && r.revision == result.Revision && r.date == result.AsOfDate
}

func (m *mockup) ensureTaskListCounts() {
	q := &m.taskList
	request := taskListCountRequest{
		input: taskListCountsInput(q.input), revision: q.result.Revision, date: q.result.AsOfDate,
	}
	if q.countRequest != nil && reflect.DeepEqual(*q.countRequest, request) {
		return
	}
	if q.countCancel != nil {
		q.countCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	q.countRequest, q.countCancel, q.counts = &request, cancel, nil
	window := m.win
	startTaskListCounts(ctx, m.live, request, func(result *common.WorkbenchTaskQueryResult) {
		mygo.RunOnMain(func() {
			if ctx.Err() != nil || window.IsDestroyed() || q.countRequest != &request {
				return
			}
			q.countCancel, q.counts = nil, result
			cancel()
			window.Invalidate()
		})
	})
}

func startTaskListCounts(ctx context.Context, runner taskQueryRunner, request taskListCountRequest, finish func(*common.WorkbenchTaskQueryResult)) {
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		for attempt := 0; attempt < 2; attempt++ {
			result, err := runner.QueryWorkbenchTasks(ctx, request.input)
			if err != nil || ctx.Err() != nil {
				break
			}
			if request.matches(&result) {
				finish(&result)
				return
			}
			// A mismatched revision or date never supplies counts for this page.
			// One retry tolerates a transient response without looping on stale data.
		}
		finish(nil)
	}()
}
