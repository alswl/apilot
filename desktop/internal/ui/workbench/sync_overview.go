package workbench

import (
	"fmt"
	"slices"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

type syncView struct {
	rows                       []common.WorkbenchSyncRun
	loading, failedRead, stale bool
	asOf                       time.Time

	overview, records  ui.ScrollState
	slot, metric, page int
	failed             bool
	detail             string
}
type syncMonitor struct {
	connections ui.ScrollState
	kind        string
	manage      bool
	tabs        map[string]*syncView
}

type syncBucket struct{ runs, failed, succeeded, changed int }

func syncFailure(status string) bool {
	switch status {
	case "failed", "auth_required", "access_denied", "sync_not_started":
		return true
	}
	return false
}

func syncDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// Use local calendar days so daylight saving changes do not shift the grid.
func syncSlot(base, at time.Time) int {
	at = at.In(base.Location())
	date := syncDay(at)
	for day := 0; day < 7; day++ {
		if base.AddDate(0, 0, day).Equal(date) {
			return day*24 + at.Hour()
		}
	}
	return -1
}

func durationText(ms *int64) string {
	if ms == nil || *ms < 0 {
		return "—"
	}
	return fmt.Sprintf("%.2f s", float64(*ms)/1000)
}

func (m *mockup) refreshMonitor(kind string, v *syncView, now time.Time) {
	if v.loading || m.live == nil || kind == "" {
		return
	}
	v.loading = true
	v.stale = false
	if !syncDay(now).Equal(syncDay(v.asOf)) {
		v.slot = -1
	}
	v.asOf = now
	v.failedRead = false

	query := common.WorkbenchSyncQuery{ConnectorID: kind, From: syncDay(now).AddDate(0, 0, -6).UTC().Format(time.RFC3339Nano), To: now.UTC().Format(time.RFC3339Nano), Limit: 100}
	connectorUIRequest(m, "workbench.sync.list", query, func(value connectorItems[common.WorkbenchSyncRun], err error) {
		v.loading = false
		v.failedRead = err != nil
		if err != nil {
			v.rows = nil
			return
		}
		v.rows = value.Items
	})
}

func aggregateSync(rows []common.WorkbenchSyncRun, base time.Time, end int) ([168]syncBucket, syncBucket, int64) {
	var cells [168]syncBucket
	var sum syncBucket
	var times []int64
	for _, r := range rows {
		slot := syncSlot(base, r.StartedAt)
		if slot < 0 || slot >= end {
			continue
		}
		a := &cells[slot]
		a.runs++
		sum.runs++
		if syncFailure(r.Status) {
			a.failed++
			sum.failed++
		} else if r.Status == "success" {
			sum.succeeded++
			a.changed += r.Changed
			sum.changed += r.Changed
		}
		if r.DurationMS != nil && *r.DurationMS >= 0 {
			times = append(times, *r.DurationMS)
		}
	}
	slices.Sort(times)
	p95 := int64(-1)
	if len(times) > 0 {
		p95 = times[(95*len(times)-1)/100]
	}
	return cells, sum, p95
}
func (m *mockup) syncOverview(c *ui.Context) {
	s := &m.monitor
	if s.tabs == nil {
		s.tabs = map[string]*syncView{}
	}
	t := c.Theme()
	w, _ := c.Size()
	small := w < 900
	if s.manage {
		if components.SoftButton(c.Key("back"), "chevron.left", tr("返回同步观测"), false).AlignSelf(ui.Start).Clicked() {
			s.manage = false
			s.tabs = nil
			c.Invalidate()
		}
		m.connections(c.Key("manage"))
		return
	}
	if m.connectionReturnToTasks && components.IconButton(c.Key("return-tasks"), "chevron.left", tr("返回任务"), false).Clicked() {
		m.returnToTaskList()
	}
	seen := map[string]bool{}
	for _, conn := range m.connectionsData {
		seen[conn.SourceKind] = true
	}
	for _, parent := range m.connectorParents {
		seen[parent.Connection.ConnectorID] = true
	}
	for _, plugin := range m.livePlugins {
		if plugin.Enabled && plugin.Release != nil && m.visibleConnectorKind(plugin.Release.ConnectorID) {
			seen[plugin.Release.ConnectorID] = true
		}
	}
	delete(seen, "")
	kinds := make([]string, 0, len(seen))
	for kind := range seen {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	if !seen[s.kind] {
		s.kind = ""
		if len(kinds) > 0 {
			s.kind = kinds[0]
		}
	}
	ui.Row(c.Key("tabs")).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		if len(kinds) > 0 {
			items := make([]components.ViewItem, 0, len(kinds))
			for _, kind := range kinds {
				items = append(items, components.ViewItem{
					ID:      kind,
					Title:   connectorLabel(kind),
					Leading: func(c *ui.Context, ink ui.Color) { connectorMark(c, kind, 16, ink) },
				})
			}
			ui.Column(c.Key("sources")).Grow(1).MinWidth(0).Children(func() {
				if chosen := components.ScrollableViewStrip(c.Key("strip"), items, s.kind, false); chosen != "" && chosen != s.kind {
					s.kind = chosen
					c.Invalidate()
				}
			})
		}
		if v := s.tabs[s.kind]; v != nil && components.IconButton(c.Key("refresh"), "arrow.clockwise", tr("刷新"), v.loading || m.live == nil || s.kind == "").Clicked() {
			m.refreshMonitor(s.kind, v, time.Now())
		}
		if components.SoftButton(c.Key("manage-toggle"), "slider.horizontal.3", tr("管理连接"), false).Shrink(0).Clicked() {
			s.manage = true
			c.Invalidate()
		}
	})
	if len(kinds) == 0 {
		components.Muted(c, tr("暂无连接。通过「管理连接」添加来源。"))
	}
	if s.tabs[s.kind] == nil {
		s.tabs[s.kind] = &syncView{slot: -1}
	}
	v := s.tabs[s.kind]
	if (v.asOf.IsZero() || v.stale) && m.live != nil && s.kind != "" {
		m.refreshMonitor(s.kind, v, time.Now())
	}
	now := v.asOf
	if now.IsZero() {
		now = time.Now()
	}
	base := syncDay(now).AddDate(0, 0, -6)
	end := 6*24 + now.Hour() + 1
	rows := v.rows
	missing := len(rows) == 0
	cells, sum, p95 := aggregateSync(rows, base, end)
	rate := "—"
	if sum.succeeded+sum.failed > 0 {
		rate = fmt.Sprintf("%.1f%%", 100*float64(sum.succeeded)/float64(sum.succeeded+sum.failed))
	}
	_, height := c.Size()
	recordsReserve := float32(288)
	if w < 720 && !m.layout.sidebarHidden {
		// The heatmap heading wraps beside its metric choices in the narrow pane.
		// Give that extra line room before allocating the remaining height to records.
		recordsReserve -= 28
	}
	overviewHeight := min(float32(342), height-recordsReserve)
	ui.Column(c.Key("overview")).FillWidth().Height(overviewHeight).Shrink(0).Children(func() {
		components.ScrollPane(c.Key(s.kind), &v.overview, 6, func() {
			ui.Row(c.Key("summary")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				if s.kind != "" {
					components.Title(c.Key("name"), connectorLabel(s.kind))
				}
				if missing {
					components.StatusLabel(c.Key("missing"), components.Status{Icon: "info.circle", Text: v.emptyMessage(), Color: t.TextMuted})
					return
				}
				last := rows[0]
				ink, icon, label := syncAppearance(t, last)
				components.StatusLabel(c.Key("health"), components.Status{Icon: icon, Text: label, Color: ink})
				lastText := fmt.Sprintf("%s  ·  %s  ·  %s", last.StartedAt.Local().Format("01/02 15:04"), durationText(last.DurationMS), fmt.Sprintf(tr("变更 %d"), last.Changed))
				components.DataText(c.Key("last"), lastText).TextColor(t.TextMuted).FontSize(12).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(lastText)
			})
			runTitle := tr("同步次数")
			if small {
				runTitle = tr("同步记录")
			}
			metrics := []components.Metric{
				{Label: runTitle, Value: fmt.Sprint(sum.runs), Ink: t.Text},
				{Label: tr("成功率"), Value: rate, Ink: t.Text},
				{Label: tr("失败总数"), Value: fmt.Sprint(sum.failed), Ink: t.Danger},
				{Label: tr("P95 耗时"), Value: durationText(&p95), Ink: t.Text},
				{Label: tr("累计变更"), Value: fmt.Sprint(sum.changed), Ink: t.Text},
			}
			if sum.failed == 0 {
				metrics[2].Ink = t.Text
			}
			if missing {
				for i := range metrics {
					metrics[i].Value = "—"
					metrics[i].Ink = t.TextMuted
				}
			}
			components.Metrics(c.Key("metrics"), metrics...)
			ui.Row(c.Key("heat-head")).Gap(8).Wrap().FillWidth().AlignItems(ui.Center).Children(func() {
				components.Heading(c.Key("heading"), tr("同步热力图"))
				components.Muted(c.Key("period"), tr("近 7 天 · 最近 100 条"))
				ui.Spacer(c).Grow(1)
				opts := []string{tr("同步次数"), tr("失败次数"), tr("变更量")}
				if missing {
					ui.Row(c.Key("disabled")).Gap(12).Padding(6, 10).Radius(8).Background(components.SidebarSurface(t)).Children(func() {
						for i, label := range opts {
							components.Muted(c.Key(i), label)
						}
					})
				} else if components.SegmentedChoice(c.Key("metric"), tr("热力图指标"), opts, &v.metric) {
					c.Invalidate()
				}
			})
			ui.Column(c.Key("heat")).Gap(3).FillWidth().Children(func() {
				hours := make([]string, 24)
				for h := 0; h < len(hours); h += 3 {
					hours[h] = fmt.Sprintf("%02d", h)
				}
				dates := make([]string, 7)
				for d := range dates {
					dates[d] = base.AddDate(0, 0, d).Format("01/02")
				}
				grid := make([]components.HeatCell, len(cells))
				for slot, a := range cells {
					if missing || slot >= end {
						break
					}
					val := []int{a.runs, a.failed, a.changed}[v.metric]
					level := 0
					if val > 0 {
						level = 1 + min(3, (val-1)/[]int{3, 1, 13}[v.metric])
						if v.metric == 1 {
							level = min(4, val+1)
						}
					}
					if v.metric == 0 && a.runs >= 8 {
						level = 4
					}
					accent := []ui.Color{t.Success, t.Danger, t.Accent}[v.metric]
					bg := t.Surface.Mix(t.Text, .075)
					if a.runs > 0 {
						if level == 0 {
							bg = t.Surface.Mix(t.Text, .16)
						} else {
							bg = t.Surface.Mix(accent, []float32{.22, .44, .70, 1}[level-1])
						}
					}
					label := fmt.Sprintf(tr("%s · 同步 %d 次，失败 %d 次，变更 %d 项"), slotLabel(base, slot), a.runs, a.failed, a.changed)
					grid[slot] = components.HeatCell{Label: label, Fill: bg}
				}
				if slot := components.Heatmap(c.Key("matrix"), hours, dates, grid, v.slot); slot >= 0 {
					if v.slot == slot {
						v.slot = -1
					} else {
						v.slot = slot
					}
					v.page = 0
					v.records.Y = 0
					v.detail = ""
					c.Invalidate()
				}
				ui.Row(c.Key("legend")).FillWidth().Padding(4, 0).Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
					if missing {
						components.Muted(c, tr("暂无可用的时段数据"))
						return
					}
					ui.Box(c).Size(10, 10).Radius(3).Background(t.Surface.Mix(t.Text, .075))
					components.Muted(c, tr("无同步"))
					if v.metric != 0 {
						ui.Box(c).Width(6)
						ui.Box(c).Size(10, 10).Radius(3).Background(t.Surface.Mix(t.Text, .16))
						components.Muted(c, []string{"", tr("无失败"), tr("无变更")}[v.metric])
					}
					ui.Spacer(c).Grow(1)
					components.Muted(c, tr("少"))
					for i, a := range []float32{.22, .44, .70, 1} {
						ui.Box(c.Key(i)).Size(12, 10).Radius(2).Background(t.Surface.Mix([]ui.Color{t.Success, t.Danger, t.Accent}[v.metric], a))
					}
					components.Muted(c, tr("多"))
				})
			})
		})
	})
	v.history(c.Key("history"), rows, small, base, m.connectionName)
}
func (v *syncView) history(c *ui.Context, rows []common.WorkbenchSyncRun, small bool, base time.Time, connectionName func(string) string) {
	t := c.Theme()
	var filtered []common.WorkbenchSyncRun
	for _, r := range rows {
		if (v.slot < 0 || syncSlot(base, r.StartedAt) == v.slot) && (!v.failed || syncFailure(r.Status)) {
			filtered = append(filtered, r)
		}
	}
	const step = 6
	pages := max(1, (len(filtered)+step-1)/step)
	v.page = min(v.page, pages-1)
	ui.Row(c.Key("records")).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
		title := tr("同步记录 · —")
		if len(rows) > 0 {
			title = fmt.Sprintf(tr("同步记录 · %d"), len(filtered))
		}
		components.Heading(c.Key("title"), title)
		if v.slot >= 0 {
			if components.FilterButton(c.Key("slot"), "xmark.circle", slotLabel(base, v.slot), true).Clicked() {
				v.slot = -1
				v.page = 0
				v.records.Y = 0
				v.detail = ""
				c.Invalidate()
			}
		}
		ui.Spacer(c).Grow(1)
		if ui.Checkbox(c.Key("failed"), &v.failed, tr("仅失败")).Disabled(len(rows) == 0).Changed() {
			v.page = 0
			v.records.Y = 0
			v.detail = ""
			c.Invalidate()
		}
		if pages > 1 {
			if components.IconButton(c.Key("prev"), "chevron.left", tr("上一页"), v.page == 0).Clicked() {
				v.page--
				v.records.Y = 0
				v.detail = ""
				c.Invalidate()
			}
			components.Muted(c, fmt.Sprintf("%d / %d", v.page+1, pages))
			if components.IconButton(c.Key("next"), "chevron.right", tr("下一页"), v.page+1 >= pages).Clicked() {
				v.page++
				v.records.Y = 0
				v.detail = ""
				c.Invalidate()
			}
		}
	})
	if len(rows) == 0 {
		components.Muted(c, tr("有记录后可按时段筛选"))
		return
	}
	if len(filtered) == 0 {
		hint := tr("该时段没有同步记录。")
		if v.failed {
			hint = tr("当前范围没有失败记录。取消「仅失败」可查看全部结果。")
		}
		components.Muted(c, hint)
		return
	}
	components.ScrollPane(c.Key("records-body"), &v.records, 8, func() {
		for _, r := range filtered[v.page*step : min(len(filtered), (v.page+1)*step)] {
			k := c.Key(r.ID)
			ink, icon, label := syncAppearance(t, r)
			stamp := r.StartedAt.Local().Format("01/02 15:04")
			scope := connectionName(r.ScopeID)
			summary := stamp + " · " + label
			if scope != "" {
				summary += " · " + scope
			}
			b := components.DataRow(k, tr("同步详情 ")+summary, summary, 32, v.detail == r.ID)
			b.Children(func() {
				ui.Row(k).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					components.DataText(k.Key("time"), stamp).Width(92).TextColor(t.Text)
					components.Symbol(k.Key("mark"), icon, ink)
					components.DataText(k.Key("status"), label).Width(90).SingleLine().Tooltip(label).TextColor(ink)
					components.DataText(k.Key("scope"), scope).Tooltip(scope).Grow(1).MinWidth(0).TextColor(t.Text).SingleLine().Ellipsis("…")
					if !small {
						mode := syncTriggerLabel(r.Trigger)
						if r.Mode == "full" || r.Mode == "delta" {
							mode = map[string]string{"delta": tr("增量"), "full": tr("全量")}[r.Mode] + " · " + mode
						}
						components.DataText(k.Key("mode"), mode).Width(148).SingleLine().Ellipsis("…").Tooltip(mode).TextColor(t.Text)
						components.DataText(k.Key("fetch"), fmt.Sprintf(tr("抓取 %d"), r.Fetched)).Width(80).TextColor(t.Text)
					}
					components.DataText(k.Key("changed"), fmt.Sprintf(tr("变更 %d"), r.Changed)).Width(65).TextColor(t.Text)
					components.DataText(k.Key("duration"), durationText(r.DurationMS)).Width(58).TextColor(t.Text)
					arrow := "chevron.down"
					if v.detail == r.ID {
						arrow = "chevron.up"
					}
					components.Symbol(k.Key("expand"), arrow, t.Text)
				})
			})
			if b.Clicked() {
				if v.detail == r.ID {
					v.detail = ""
				} else {
					v.detail = r.ID
				}
				c.Invalidate()
			}
			if v.detail == r.ID {
				finish := "—"
				if r.FinishedAt != nil {
					finish = r.FinishedAt.Local().Format("15:04:05")
				}
				detail := fmt.Sprintf(tr("%s  ·  %s – %s  ·  %s  ·  抓取 %d  ·  请求 %d 次"), r.ID, r.StartedAt.Local().Format("15:04:05"), finish, syncTriggerLabel(r.Trigger), r.Fetched, r.Requests)
				if r.ErrorKind != "" {
					detail += " · " + connectorStatus(r.ErrorKind)
				}
				if r.FailedStage != "" {
					detail += "  ·  " + connectorStatus(r.FailedStage)
				}
				ui.Text(k.Key("detail"), detail).Wrap().FontSize(12).Padding(10).Background(t.Background).Radius(6)
			}
		}

	})
}

func slotLabel(base time.Time, slot int) string {
	return fmt.Sprintf("%s %02d:00", base.AddDate(0, 0, slot/24).Format("01/02"), slot%24)
}
func (v *syncView) emptyMessage() string {
	if v.loading {
		return tr("正在读取同步记录…")
	}
	if v.failedRead {
		return tr("无法读取同步记录，请刷新重试")
	}
	return tr("近 7 天暂无同步记录")
}
func syncTriggerLabel(trigger string) string {
	switch trigger {
	case "manual":
		return tr("手动")
	case "initial":
		return tr("首次同步")
	case "periodic":
		return tr("定时")
	case "startup":
		return tr("启动时")
	case "resume":
		return tr("恢复时")
	case "saved", "configuration":
		return tr("配置变更")
	case "source_changed":
		return tr("来源变化")
	case "mapping":
		return tr("映射变更")
	case "relogin":
		return tr("重新登录")
	case "invalid_checkpoint":
		return tr("重新获取数据")
	default:
		return tr("未知")
	}
}

func syncAppearance(t *ui.Theme, r common.WorkbenchSyncRun) (ui.Color, string, string) {
	switch r.Status {
	case "success":
		return t.Success, "checkmark.circle.fill", tr("成功")
	case "auth_required", "access_denied":
		return t.Danger, "exclamationmark.circle.fill", connectorStatus(r.Status)
	case "failed", "sync_not_started":
		return t.Danger, "exclamationmark.circle.fill", tr("失败")
	case "running":
		return t.TextMuted, "clock", tr("同步中")
	case "queued", "cancelled", "interrupted", "superseded":
		return t.TextMuted, "minus.circle", connectorStatus(r.Status)
	default:
		return t.TextMuted, "minus.circle", tr("未知")
	}
}
