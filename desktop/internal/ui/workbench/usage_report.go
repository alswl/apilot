package workbench

import (
	"fmt"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

var usageViews = [...]string{"models", "sessions", "sync"}
var usagePeriods = [...]int{7, 1, 30, 90}

const (
	syncResultMetric = iota
	syncDurationMetric
	syncRoundsMetric
)

type usageReport struct {
	period, metric                        int
	byScope, showFilters                  bool
	kind, connection, scope, mode, status string
	filters                               common.WorkbenchSyncQuery
	key                                   common.WorkbenchUsageQuery
	request                               uint64
	data                                  common.WorkbenchUsage
	busy                                  bool
	problem                               error
}

func usageLabels(labels []string) []string {
	localized := make([]string, len(labels))
	for i, label := range labels {
		localized[i] = tr(label)
	}
	return localized
}

func (p *usageReport) query(tab int, now time.Time) common.WorkbenchUsageQuery {
	to := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
	q := common.WorkbenchUsageQuery{View: usageViews[tab]}
	if tab == 2 {
		q.WorkbenchSyncQuery = p.filters
		q.GroupBy = "connection"
		if p.byScope {
			q.GroupBy = "scope"
		}
	}
	q.From, q.To = to.AddDate(0, 0, -usagePeriods[p.period]).Format(time.RFC3339), to.Format(time.RFC3339)
	q.Limit = 100
	return q
}

func (m *mockup) loadUsage(q common.WorkbenchUsageQuery) {
	p := &m.usageReport
	if p.key == q {
		return
	}
	p.key, p.busy, p.problem = q, true, nil
	p.request++
	request, remote := p.request, m.live
	connectorUIRequest(m, "workbench.usage", q, func(report common.WorkbenchUsage, err error) {
		if request != p.request || m.live != remote {
			return
		}
		p.data, p.problem, p.busy = report, err, false
	})
}

func (m *mockup) liveUsage(c *ui.Context) {
	p := &m.usageReport
	now := time.Now()
	width, _ := c.Size()
	compact := width < 760
	ui.Row(c.Key("header")).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
		if components.SegmentedChoice(c.Key("tabs"), tr("用量范围"), usageLabels([]string{"模型", "会话", "同步"}), &m.usageTab) {
			p.metric = 0
		}
		if components.SegmentedChoice(c.Key("period"), tr("时间范围"), usageLabels([]string{"最近七天", "今天", "最近 30 天", "最近 90 天"}), &p.period) {
			c.Invalidate()
		}
	})
	q := p.query(m.usageTab, now)
	ui.Row(c.Key("range")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		components.Muted(c.Key("dates"), fmt.Sprintf(tr("%s 至 %s（不含） · UTC"), q.From[:10], q.To[:10]))
		if components.Action(c.Key("refresh"), tr("刷新")).Disabled(p.busy).Clicked() {
			p.key = common.WorkbenchUsageQuery{}
		}
		if compact && m.usageTab == 2 {
			active := p.filters != (common.WorkbenchSyncQuery{})
			label := "筛选"
			if active {
				label = "已筛选"
			}
			if components.FilterButton(c.Key("show-filters"), "line.3.horizontal.decrease", tr(label), p.showFilters || active).Clicked() {
				p.showFilters = !p.showFilters
				c.Invalidate()
			}
		}
	})
	if m.usageTab == 2 && (!compact || p.showFilters) {
		m.usageSyncFilters(c, p)
	}
	q = p.query(m.usageTab, now)
	m.loadUsage(q)
	if p.busy {
		components.StatusLabel(c.Key("loading"), components.Status{Text: tr("正在读取用量…"), Loading: true, Color: c.Theme().TextMuted})
		return
	}
	if p.problem != nil {
		components.Muted(c.Key("error"), tr("无法读取用量"))
		if components.Action(c.Key("retry"), tr("重试")).Clicked() {
			p.key = common.WorkbenchUsageQuery{}
			m.loadUsage(q)
		}
		return
	}
	components.ScrollPane(c.Key(m.usageTab), &m.usageOffsets[m.usageTab], 10, func() { m.liveUsageBody(c.Key("content")) })
}

func (m *mockup) usageSyncFilters(c *ui.Context, state *usageReport) {
	connections := map[string]string{"全部连接": ""}
	scopes := map[string]string{"全部范围": ""}
	sources := map[string]string{"全部来源": ""}
	for _, p := range m.connectorParents {
		if !m.visibleConnectorKind(p.Connection.ConnectorID) {
			continue
		}
		display := p.Connection.EndpointRef
		for _, scope := range p.Scopes {
			if conn := m.connectionByID(scope.ScopeID); conn != nil && conn.Identity != "" {
				display = conn.Identity
				break
			}
		}
		if _, present := connections[display]; present {
			display += " · " + shortConnectorID(p.Connection.ID)
		}
		connections[display] = p.Connection.ID
		sources[connectorLabel(p.Connection.ConnectorID)] = p.Connection.ConnectorID
		for _, scope := range p.Scopes {
			label := scope.Label
			if _, present := scopes[label]; present {
				label += " · " + display
			}
			scopes[label] = scope.ScopeID
		}
	}

	ui.Row(c.Key("filters")).FillWidth().Wrap().Gap(8).Children(func() {
		if usageChoice(c.Key("connector"), &state.kind, sources, "全部来源", 120) {
			state.filters.ConnectorID = sources[state.kind]
		}
		if usageChoice(c.Key("connection"), &state.connection, connections, "全部连接", 165) {
			state.filters.ConnectionID = connections[state.connection]
		}
		if usageChoice(c.Key("scope"), &state.scope, scopes, "全部范围", 145) {
			state.filters.ScopeID = scopes[state.scope]
		}
		modes := map[string]string{"全部模式": "", "全量同步": "full", "增量同步": "delta"}
		if usageChoice(c.Key("mode"), &state.mode, modes, "全部模式", 115) {
			state.filters.Mode = modes[state.mode]
		}
		statuses := map[string]string{"全部结果": "", "成功": "success", "失败": "failed", "进行中": "running"}
		if usageChoice(c.Key("status"), &state.status, statuses, "全部结果", 115) {
			state.filters.Status = statuses[state.status]
			if state.filters.Status == "running" && state.metric == syncResultMetric {
				state.metric = syncRoundsMetric
			}
		}
	})
}

func (m *mockup) liveUsageBody(c *ui.Context) {
	p := &m.usageReport
	d := p.data
	t := d.Totals
	syncLabels := []string{"同步结果", "耗时 ms", "轮次"}
	theme := c.Theme()
	metrics := func(labels []string, values []string) {
		items := make([]components.Metric, 0, len(labels))
		for i, label := range labels {
			items = append(items, components.Metric{Label: tr(label), Value: values[i], Ink: theme.Text})
		}
		components.Metrics(c.Key("totals"), items...)
	}
	switch {
	case t.Sync != nil:
		s := t.Sync
		metrics([]string{"同步轮次", "成功 / 失败", "已知请求", "耗时小计"}, []string{
			fmt.Sprint(s.Runs), fmt.Sprintf("%d / %d", s.Success, s.Failed), usageValue(t.Requests, ""), usageValue(s.DurationMS.Total, " ms"),
		})
		if s.PartialRuns > 0 || (s.Runs > 0 && s.DurationMS.Known < s.Runs) {
			components.StatusLabel(c.Key("coverage"), components.Status{Text: fmt.Sprintf(tr("部分计量 · %d 轮；耗时有 %d / %d 轮样本"), s.PartialRuns, s.DurationMS.Known, s.Runs), Icon: "info.circle", Color: theme.Warning})
		} else if s.Runs == 0 {
			components.Muted(c.Key("coverage"), tr("当前筛选无保留同步记录"))
		} else {
			components.Muted(c.Key("coverage"), fmt.Sprintf(tr("仅统计保留记录 · 耗时有 %d / %d 轮样本"), s.DurationMS.Known, s.Runs))
		}
		ui.Row(c.Key("sync-actions")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			group := 0
			if p.byScope {
				group = 1
			}
			if components.SegmentedChoice(c.Key("groups"), tr("同步分组"), usageLabels([]string{"按连接", "按范围"}), &group) {
				p.byScope = group == 1
				m.loadUsage(p.query(m.usageTab, time.Now()))
			}
			components.SegmentedChoice(c.Key("units"), tr("图表指标"), usageLabels(syncLabels), &p.metric)
			ui.Spacer(c).Grow(1)
			if components.Action(c.Key("log"), tr("同步日志")).Clicked() {
				query := p.key.WorkbenchSyncQuery
				query.Offset = 0
				m.openConnectorRuns(query, "")
			}
		})
	case t.InputTokens != nil && t.OutputTokens != nil:
		metrics([]string{"确认请求", "输入 Token", "输出 Token"}, []string{
			usageValue(t.Requests, ""), usageValue(t.InputTokens.Total, ""), usageValue(t.OutputTokens.Total, ""),
		})
		switch d.Coverage {
		case "none":
			components.StatusLabel(c.Key("coverage"), components.Status{Text: tr("此区间未采集 · — 表示缺少覆盖"), Icon: "info.circle", Color: theme.Warning})
		case "partial":
			components.StatusLabel(c.Key("coverage"), components.Status{Text: tr("部分覆盖 · 采集开始前的日期无数据"), Icon: "info.circle", Color: theme.Warning})
		}
		if d.Coverage != "none" && t.Requests != nil && *t.Requests == 0 && d.TotalGroups == 0 {
			components.Muted(c.Key("samples"), tr("已覆盖 · 当前区间无记录"))
		} else if d.Coverage != "none" {
			n := int64(0)
			if t.DispatchUnknown != nil {
				n = *t.DispatchUnknown
			}
			components.Muted(c.Key("samples"), fmt.Sprintf(tr("Token 为已知小计 · 输入 %d / %s、输出 %d / %s 轮 · 发送未知 %d 轮"),
				t.InputTokens.Known, usageValue(t.Requests, ""), t.OutputTokens.Known, usageValue(t.Requests, ""), n))
		}
	}
	labels := []string{"请求", "输入 Token", "输出 Token"}
	if m.usageTab == 2 {
		labels = syncLabels
	} else {
		components.SegmentedChoice(c.Key("units"), tr("图表指标"), usageLabels(labels), &p.metric)
	}

	name := []string{"按模型", "按会话", "按连接"}[m.usageTab]
	if m.usageTab == 2 && p.byScope {
		name = "按范围"
	}
	bars := make([]components.ChartBar, 0, len(d.Groups))
	for _, group := range d.Groups {
		value := usageMetricValue(group.Totals, p.metric)
		caption := usageValue(value, "")
		if group.Totals.Sync != nil && p.metric == syncRoundsMetric {
			caption = fmt.Sprintf(tr("%d 轮"), group.Totals.Sync.Runs)
		}
		if m.usageTab == 2 && p.metric == syncResultMetric && group.Totals.Sync != nil {
			caption = fmt.Sprintf(tr("%d 成 / %d 败"), group.Totals.Sync.Success, group.Totals.Sync.Failed)
		}
		label := m.usageGroupName(group)
		bar := components.ChartBar{Label: label, Caption: caption}
		if value != nil {
			bar.Value = float64(*value)
		}
		if m.usageTab == 2 && p.metric == syncResultMetric && group.Totals.Sync != nil {
			bar.Value = float64(group.Totals.Sync.Success)
			bar.Ink = theme.Success
			bar.Secondary = float64(group.Totals.Sync.Failed)
			bar.SecondaryInk = theme.Danger
		}
		bars = append(bars, bar)
	}
	if len(bars) > 0 {
		if m.usageTab == 2 && p.metric == syncResultMetric {
			components.Muted(c.Key("bar-key"), tr("柱形从左到右表示成功和失败。"))
		}
		components.BarChart(c.Key("bars"), tr(name)+" · "+tr(labels[p.metric]), bars)
		if d.TotalGroups > len(bars) {
			components.Muted(c.Key("group-count"), fmt.Sprintf(tr("显示 %d / %d 个分组"), len(bars), d.TotalGroups))
		}
	} else {
		components.Muted(c.Key("no-groups"), tr("没有可显示的分类记录"))
	}
	days := make([]string, 0, len(d.Days))
	mainLine := components.DailySeries{Label: tr(labels[p.metric]), Ink: theme.Accent}
	failed := components.DailySeries{Label: tr("失败"), Ink: theme.Danger}
	for _, day := range d.Days {
		days = append(days, day.Day)
		value := usageMetricValue(day.Metrics, p.metric)
		if day.Metrics.Sync != nil && p.metric == syncResultMetric {
			mainLine.Label, mainLine.Ink = tr("成功"), theme.Success
			value = &day.Metrics.Sync.Success
			failed.Values = append(failed.Values, &day.Metrics.Sync.Failed)
		}
		mainLine.Values = append(mainLine.Values, value)
	}
	lines := []components.DailySeries{mainLine}
	if len(failed.Values) > 0 {
		lines = append(lines, failed)
	}
	components.DailyLineChart(c.Key("trend"), tr("按日趋势 · UTC"), days, lines)
	components.Muted(c.Key("gap-key"), tr("折线缺口表示无可用样本，零值落在基线。"))
	if m.usageTab == 2 && len(bars) > 0 {
		ui.Row(c.Key("group-logs")).FillWidth().Wrap().Gap(8).Children(func() {
			for i, group := range d.Groups {
				if !components.Action(c.Key(i), fmt.Sprintf(tr("同步日志 · %s"), bars[i].Label)).Clicked() {
					continue
				}
				query := p.key.WorkbenchSyncQuery
				query.ConnectorID, query.ConnectionID, query.Offset = group.ConnectorID, group.ConnectionID, 0
				if group.ScopeID != "" {
					query.ScopeID = group.ScopeID
				}
				m.openConnectorRuns(query, "")
			}
		})
	}
}

func usageMetricValue(v common.WorkbenchUsageMetrics, metric int) *int64 {
	if v.Sync != nil {
		if metric == syncDurationMetric {
			return v.Sync.DurationMS.Total
		}
		return &v.Sync.Runs
	}
	switch metric {
	case 1:
		if v.InputTokens != nil {
			return v.InputTokens.Total
		}
		return nil
	case 2:
		if v.OutputTokens != nil {
			return v.OutputTokens.Total
		}
		return nil
	default:
		return v.Requests
	}
}

func usageValue(value *int64, unit string) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprint(*value) + unit
}

func (m *mockup) usageGroupName(g common.WorkbenchUsageGroup) string {
	switch g.Kind {
	case "model":
		return g.Provider + " · " + g.Model
	case "deleted":
		return tr("已删除会话（匿名）")
	case "unassigned":
		return tr("未归属会话")
	case "conversation":
		for _, collection := range m.conversations.groups {
			if conversation := collection.sessions[g.ConversationID]; conversation != nil {
				return conversation.title()
			}
		}
		return g.ConversationID
	case "scope":
		return m.connectionName(g.ScopeID)
	default:
		for _, parent := range m.connectorParents {
			if parent.Connection.ID == g.ConnectionID && parent.Connection.EndpointRef != "" {
				return parent.Connection.EndpointRef
			}
		}
		return g.ConnectionID
	}
}
