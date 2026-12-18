package workbench

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

//go:embed fixtures/usage.json
var usageJSON []byte

type usageFixture struct {
	Models []struct {
		Name                    string
		Requests, Input, Output int
		EstimatedUSD            float64 `json:"estimated_usd"`
	}
	Sessions []struct {
		Name             string
		Requests, Tokens int
	}
	Syncs []struct {
		ConnectionID       string `json:"connection_id"`
		Attempts, Failures int
	}
}

var demoUsage = func() usageFixture {
	var data usageFixture
	if err := json.Unmarshal(usageJSON, &data); err != nil {
		panic(err)
	}
	return data
}()

type usageMetric struct {
	title, value, icon string
}

func (m *mockup) usage(c *ui.Context) {
	if m.connectorDesktop() {
		m.liveUsage(c)
		return
	}
	ui.Row(c.Key("bar")).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
		components.SegmentedChoice(c.Key("tabs"), tr("用量范围"), []string{tr("模型"), tr("会话"), tr("同步")}, &m.usageTab)
		ui.Spacer(c).Grow(1)
		if !m.framework {
			components.Muted(c.Key("period"), tr("最近 7 天 · 演示数据"))
		}
	})
	if m.framework {
		if m.live != nil && m.usageTab == 2 {
			components.ScrollPane(c.Key("sync"), &m.usageOffsets[2], 12, func() { m.liveSyncUsage(c.Key("live-sync")) })
			return
		}
		if m.hosted && m.usageTab < 2 {
			title := tr("模型用量暂不可用")
			if m.usageTab == 1 {
				title = tr("会话用量暂不可用")
			}
			var metrics []components.Metric
			for _, key := range []string{"请求", "Token", "估算费用"} {
				metrics = append(metrics, components.Metric{Label: tr(key), Value: "—", Ink: c.Theme().TextMuted})
			}
			components.Metrics(c.Key("unavailable"), metrics...)
			components.StatusLabel(c.Key("data"), components.Status{Text: title, Icon: "info.circle", Color: c.Theme().TextMuted})
		}
		components.Muted(c.Key("period"), tr("暂无用量数据"))
		components.Muted(c.Key("guidance"), tr("有模型请求或同步记录后，会在这里显示用量。"))
		return
	}
	components.ScrollPane(c.Key(m.usageTab), &m.usageOffsets[m.usageTab], 12, func() {
		m.usageDetails(c)
	})
}
func (m *mockup) usageDetails(c *ui.Context) {
	switch m.usageTab {
	case 0:
		m.modelUsage(c.Key("models"))
	case 1:
		m.sessionUsage(c.Key("sessions"))
	case 2:
		m.syncUsage(c.Key("syncs"))
	}
}

type syncUsageSummary struct {
	name                            string
	attempts, failures, full, notes int
	successDuration                 time.Duration
	successDurationCount            int
}

// Sync attempts are bounded per connection by the persisted history, not a
// time window. Exclude writes and imports, which are different operations.
func summarizeSyncUsage(snapshots []common.WorkbenchSnapshot) []syncUsageSummary {
	var summaries []syncUsageSummary
	for _, snapshot := range snapshots {
		if snapshot.Kind == common.WorkbenchLocal || (snapshot.Kind == common.WorkbenchGitHubRepository && snapshot.AccessState != "available") {
			continue
		}
		summary := syncUsageSummary{name: snapshot.Name}
		for _, attempt := range snapshot.Attempts {
			if attempt.Trigger == "write" || attempt.Trigger == "import" || (attempt.State != "success" && attempt.State != "failed") {
				continue
			}
			summary.attempts++
			if attempt.State == "failed" {
				summary.failures++
			}
			if attempt.Scope == common.WorkbenchReadFull {
				summary.full++
			} else if attempt.Scope == common.WorkbenchReadNotes {
				summary.notes++
			}
			if attempt.State == "success" && attempt.Finished != nil && !attempt.Started.IsZero() && !attempt.Finished.Before(attempt.Started) {
				summary.successDuration += attempt.Finished.Sub(attempt.Started)
				summary.successDurationCount++
			}
		}
		if summary.attempts > 0 {
			summaries = append(summaries, summary)
		}
	}
	return summaries
}

func (m *mockup) liveSyncUsage(c *ui.Context) {
	if m.connectorDesktop() {
		m.managedSyncUsage(c)
		return
	}
	if m.liveError {
		components.Muted(c.Key("error"), tr("无法读取同步数据"))
		return
	}
	summaries := summarizeSyncUsage(m.liveConnections)
	if len(summaries) == 0 {
		components.Muted(c.Key("empty"), tr("暂无同步记录"))
		components.Muted(c.Key("guidance"), tr("连接来源并完成同步后，会在这里显示记录。"))
		if components.Action(c.Key("connections"), tr("查看连接器")).Clicked() {
			m.navigate(connectionsPage)
		}
		return
	}
	components.Muted(c.Key("period"), tr("每个连接最近 20 条记录中的已完成同步"))
	ui.Divider(c)
	var total syncUsageSummary
	var scopes, failures, durations []components.ChartBar
	for _, item := range summaries {
		total.attempts += item.attempts
		total.failures += item.failures
		total.successDuration += item.successDuration
		total.successDurationCount += item.successDurationCount
		scopes = append(scopes, countBar(item.name+" · "+tr("全范围"), item.full), countBar(item.name+" · "+tr("受影响笔记"), item.notes))
		failures = append(failures, countBar(item.name, item.failures))
		if item.successDurationCount > 0 {
			average := item.successDuration / time.Duration(item.successDurationCount)
			durations = append(durations, components.ChartBar{Label: item.name, Value: float64(average) / float64(time.Millisecond), Caption: average.Round(time.Millisecond).String()})
		}
	}
	duration := "—"
	if total.successDurationCount > 0 {
		duration = (total.successDuration / time.Duration(total.successDurationCount)).Round(time.Millisecond).String()
	}
	usageMetrics(c, usageMetric{"同步次数", fmt.Sprint(total.attempts), "arrow.triangle.2.circlepath"}, usageMetric{"失败次数", fmt.Sprint(total.failures), "exclamationmark.circle"}, usageMetric{"成功平均耗时", duration, "clock"})
	components.BarChart(c.Key("scopes"), tr("按连接与读取范围"), scopes)
	components.BarChart(c.Key("failures"), tr("按连接失败次数"), failures)
	if len(durations) > 0 {
		components.BarChart(c.Key("durations"), tr("按连接的成功平均耗时"), durations)
	}
	components.Muted(c.Key("scope-note"), tr("旧记录可能没有读取范围；写入确认和导入不计入同步次数。"))
}

func usageMetrics(c *ui.Context, metrics ...usageMetric) {
	items := []components.Metric{}
	for _, v := range metrics {
		items = append(items, components.Metric{Label: tr(v.title), Value: v.value, Ink: c.Theme().Text})
	}
	components.Metrics(c, items...)
}
func (m *mockup) modelUsage(c *ui.Context) {
	var requests, tokens int
	var cost float64
	var bars, requestBars, costBars []components.ChartBar
	for _, model := range demoUsage.Models {
		requests += model.Requests
		tokens += model.Input + model.Output
		cost += model.EstimatedUSD
		bars = append(bars, countBar(tr(model.Name)+" · "+tr("输入"), model.Input), countBar(tr(model.Name)+" · "+tr("输出"), model.Output))
		requestBars = append(requestBars, countBar(tr(model.Name), model.Requests))
		costBars = append(costBars, components.ChartBar{Label: tr(model.Name), Value: model.EstimatedUSD, Caption: fmt.Sprintf("$%.2f", model.EstimatedUSD)})
	}
	usageMetrics(c, usageMetric{"请求", fmt.Sprint(requests), "arrow.left.arrow.right"}, usageMetric{"Token", countCaption(tokens), "text.alignleft"}, usageMetric{"估算费用", fmt.Sprintf("$%.2f", cost), "dollarsign.circle"})
	components.BarChart(c.Key("tokens"), tr("输入与输出 Token"), bars)
	components.BarChart(c.Key("requests"), tr("按模型请求次数"), requestBars)
	components.BarChart(c.Key("cost"), tr("按模型估算费用"), costBars)
}

func (m *mockup) sessionUsage(c *ui.Context) {
	var bars, requests []components.ChartBar
	for _, session := range demoUsage.Sessions {
		bars = append(bars, countBar(tr(session.Name), session.Tokens))
		requests = append(requests, countBar(tr(session.Name), session.Requests))
	}
	usageMetrics(c, usageMetric{"会话与助理入口", fmt.Sprint(len(bars)), "bubble.left.and.bubble.right"})
	components.BarChart(c.Key("tokens"), tr("按会话或入口的 Token"), bars)
	components.BarChart(c.Key("requests"), tr("按会话或入口的请求"), requests)
}

func (m *mockup) syncUsage(c *ui.Context) {
	byID := make(map[string][2]int)
	for _, sync := range demoUsage.Syncs {
		byID[sync.ConnectionID] = [2]int{sync.Attempts, sync.Failures}
	}
	var attempts, failures int
	var runs, errors []components.ChartBar
	for _, conn := range m.connectionsData {
		counts := byID[conn.ID]
		counts[0] += m.syncAttempts[conn.ID]
		attempts += counts[0]
		failures += counts[1]
		runs = append(runs, countBar(tr(conn.Name), counts[0]))
		errors = append(errors, countBar(tr(conn.Name), counts[1]))
	}
	usageMetrics(c, usageMetric{"同步次数", fmt.Sprint(attempts), "arrow.triangle.2.circlepath"}, usageMetric{"失败次数", fmt.Sprint(failures), "exclamationmark.circle"})
	components.BarChart(c.Key("attempts"), tr("按连接同步次数"), runs)
	components.BarChart(c.Key("failures"), tr("按连接失败次数"), errors)
}

func countBar(label string, n int) components.ChartBar {
	return components.ChartBar{Label: label, Value: float64(n), Caption: fmt.Sprint(n)}
}

func countCaption(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprint(n)
}
