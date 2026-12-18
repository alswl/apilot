package workbench

import (
	"database/sql"
	"slices"

	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/server"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/egoist/mygo/ui"
)

func TestSyncUsageUsesCompletedRetainedAttempts(t *testing.T) {
	start := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	finish := start.Add(250 * time.Millisecond)
	snapshots := []common.WorkbenchSnapshot{
		{WorkbenchConnection: common.WorkbenchConnection{ID: "vault", Name: "Vault", Kind: common.WorkbenchObsidianTasks}, Attempts: []common.WorkbenchAttempt{
			{Trigger: "source_changed", State: "success", Scope: common.WorkbenchReadNotes, Started: start, Finished: &finish},
			{Trigger: "manual", State: "failed", Scope: common.WorkbenchReadFull},
			{Trigger: "write", State: "success", Scope: common.WorkbenchReadNotes},
			{Trigger: "manual", State: "running", Scope: common.WorkbenchReadFull},
			{Trigger: "manual", State: "superseded", Scope: common.WorkbenchReadFull},
		}},
		{WorkbenchConnection: common.WorkbenchConnection{ID: "github", Name: "GitHub", Kind: common.WorkbenchGitHubIssues}, Attempts: []common.WorkbenchAttempt{{Trigger: "startup", State: "success"}}},
		{WorkbenchConnection: common.WorkbenchConnection{ID: "local", Kind: common.WorkbenchLocal}, Attempts: []common.WorkbenchAttempt{{Trigger: "import", State: "success"}}},
	}
	got := summarizeSyncUsage(snapshots)
	if len(got) != 2 || got[0].attempts != 2 || got[0].failures != 1 || got[0].full != 1 || got[0].notes != 1 || got[0].successDuration != 250*time.Millisecond || got[0].successDurationCount != 1 {
		t.Fatalf("vault summary: %+v", got)
	}
	if got[1].attempts != 1 || got[1].full != 0 || got[1].notes != 0 || got[1].successDurationCount != 0 {
		t.Fatalf("legacy attempt should not invent scope or duration: %+v", got[1])
	}
	m := newFramework()
	m.live = services.NewRemote("")
	m.liveConnections = snapshots
	m.useAdaptiveLayout()
	m.page, m.usageTab = usagePage, 2
	preview := ui.NewTester(m.view, 680, 580)
	for _, label := range []string{"每个连接最近 20 条记录中的已完成同步", "按连接与读取范围", "按连接失败次数", "按连接的成功平均耗时"} {
		if !preview.HasText(label) {
			t.Fatalf("missing live usage label %q", label)
		}
	}
	previousLanguage := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	for _, size := range [][2]int{{680, 580}, {1190, 730}} {
		preview.SetSize(size[0], size[1])
		if !preview.HasText("Read scope by connection") || !preview.HasText("Average successful duration by connection") {
			t.Fatalf("missing English sync metrics at %v", size)
		}
	}
}

func TestSyncUsageReadsActualConnectionHistory(t *testing.T) {
	dir, vault := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(vault, "tasks.md"), []byte("- [ ] Task\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runtime, err := server.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	id, err := runtime.Service.SaveWorkbench(common.WorkbenchConnection{Name: "Real Vault", Kind: common.WorkbenchObsidianTasks, Vault: vault})
	if err != nil {
		t.Fatal(err)
	}
	remote := services.NewRemote(config.SocketPath(dir))
	deadline := time.Now().Add(5 * time.Second)
	var snapshots []common.WorkbenchSnapshot
	for time.Now().Before(deadline) {
		snapshots, err = remote.WorkbenchConnections()
		if err != nil {
			t.Fatal(err)
		}
		for _, snapshot := range snapshots {
			if snapshot.ID == id && len(summarizeSyncUsage([]common.WorkbenchSnapshot{snapshot})) > 0 {
				m := newFramework()
				m.live, m.liveConnections = remote, snapshots
				m.useAdaptiveLayout()
				m.page, m.usageTab = usagePage, 2
				preview := ui.NewTester(m.view, 680, 580)
				if !preview.HasText("Real Vault · 全范围") || !preview.HasText("同步次数") {
					t.Fatal("actual connection history was not rendered")
				}
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no completed sync through remote API: %+v", snapshots)
}

func TestSyncUsageEmptyAndUnavailable(t *testing.T) {
	m := newFramework()
	m.live = services.NewRemote("")
	m.useAdaptiveLayout()
	m.page, m.usageTab = usagePage, 2
	preview := ui.NewTester(m.view, 680, 580)
	if !preview.HasText("暂无同步记录") {
		t.Fatal("missing empty sync state")
	}
	click(t, preview, "查看连接器")
	if m.page != connectionsPage {
		t.Fatal("empty state did not open connections")
	}
	m.page, m.liveError = usagePage, true
	preview.Frame()
	if !preview.HasText("无法读取同步数据") {
		t.Fatal("missing unavailable sync state")
	}
}

func TestHostedUsageReadsUTCReportAndRenders(t *testing.T) {
	runtime, err := server.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	remote := services.NewRemote(runtime.SocketPath)
	m := newFramework()
	m.hosted, m.live = true, remote
	m.useAdaptiveLayout()
	m.navigate(usagePage)

	for tab := range usageViews {
		m.usageTab = tab
		q := m.usageReport.query(tab, time.Now())
		report, err := connectorCall[common.WorkbenchUsage](remote, "workbench.usage", q)
		if err != nil {
			t.Fatal(err)
		}
		if report.View != usageViews[tab] || report.Timezone != "UTC" || len(report.Days) != 7 || report.To.Sub(report.From) != 7*24*time.Hour {
			t.Fatalf("invalid report: %+v", report)
		}
		m.usageReport.key, m.usageReport.data = q, report
		for _, size := range [][2]int{{1190, 730}, {860, 580}, {680, 580}} {
			view := ui.NewTester(m.view, size[0], size[1])
			if !view.HasText(tr("按日趋势 · UTC")) {
				t.Fatalf("missing %s trend at %v: %v", report.View, size, view.Texts())
			}
		}
	}
}

func TestHostedUsageQueryPreservesFiltersAndUTCMidnight(t *testing.T) {
	p := usageReport{period: 3, byScope: true, filters: common.WorkbenchSyncQuery{
		ConnectorID: "connector", ConnectionID: "connection", ScopeID: "scope", Mode: "delta", Status: "failed",
	}}
	now := time.Date(2026, 12, 18, 1, 30, 0, 0, time.FixedZone("test", 8*60*60))
	sync := p.query(2, now)
	models := p.query(0, now)
	if sync.To != "2026-12-18T00:00:00Z" || sync.From != "2026-09-19T00:00:00Z" ||
		models.From != sync.From || models.To != sync.To || sync.GroupBy != "scope" ||
		sync.ScopeID != "scope" || sync.Status != "failed" || models.ScopeID != "" || models.Status != "" {
		t.Fatalf("models %+v, sync %+v", models, sync)
	}
}

func TestHostedSyncUsageRoundsChart(t *testing.T) {
	previousLanguage := englishUI.Swap(false)
	t.Cleanup(func() { englishUI.Store(previousLanguage) })
	profile := t.TempDir()
	runtime, err := server.Open(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	db, err := sql.Open("sqlite3", filepath.Join(profile, "apilot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
		INSERT INTO workbench_connector_connections(id,connector_id,endpoint_ref,account_ref)
		VALUES('parent','github-issues','fixture','synthetic');
		INSERT INTO workbench_connections(id,version,config,connector_connection_id,scope_ref)
		VALUES('scope',1,'{}','parent','scope');
		INSERT INTO workbench_sync_runs(id,scope_id,trigger,mode,status,started_at,duration_ms)
		VALUES ('active','scope','manual','full','running','2026-12-15T09:00:00Z',NULL),
		       ('succeeded','scope','manual','full','success','2026-12-15T08:00:00Z',0),
		       ('failed','scope','manual','full','failed','2026-12-16T08:00:00Z',NULL);
	`)
	if err != nil {
		t.Fatal(err)
	}
	m := newFramework()
	m.live = services.NewRemote(runtime.SocketPath)
	m.usageTab = 2
	query := common.WorkbenchUsageQuery{View: "sync", GroupBy: "connection", WorkbenchSyncQuery: common.WorkbenchSyncQuery{
		From: "2026-12-15T00:00:00Z", To: "2026-12-17T00:00:00Z", Limit: 50,
	}}
	for _, tc := range []struct {
		status  string
		total   int64
		daily   []int64
		caption string
	}{
		{"", 3, []int64{2, 1}, "3 轮"},
		{"running", 1, []int64{1, 0}, "1 轮"},
	} {
		query.Status = tc.status
		report, err := connectorCall[common.WorkbenchUsage](m.live, "workbench.usage", query)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Groups) != 1 || report.Groups[0].Totals.Sync.Runs != tc.total || report.Groups[0].Totals.Sync.Running != 1 {
			t.Fatalf("%q group count: %+v", tc.status, report.Groups)
		}
		bar := usageMetricValue(report.Groups[0].Totals, syncRoundsMetric)
		if bar == nil || *bar != tc.total {
			t.Fatalf("%q grouped bar = %v, want %d", tc.status, bar, tc.total)
		}
		var counts []int64
		for _, day := range report.Days {
			value := usageMetricValue(day.Metrics, syncRoundsMetric)
			if value == nil {
				t.Fatalf("%q day %s has no rounds value", tc.status, day.Day)
			}
			counts = append(counts, *value)
		}
		if !slices.Equal(counts, tc.daily) {
			t.Fatalf("%q daily rounds = %v, want %v", tc.status, counts, tc.daily)
		}
		t.Logf("%q: grouped bar %d, daily runs %v", tc.status, *bar, counts)
		m.usageReport.key, m.usageReport.data = query, report
		m.usageReport.metric = syncResultMetric
		view := ui.NewTester(m.liveUsageBody, 680, 580)
		if !view.HasText(tr("轮次")) {
			t.Fatalf("%q: API returned %d runs across %v, but no rounds chart is selectable", tc.status, tc.total, counts)
		}
		click(t, view, tr("轮次"))
		if !view.HasText(tr("按连接")+" · "+tr("轮次")) || !view.HasText(tc.caption) || !view.HasText("● "+tr("轮次")) {
			t.Fatalf("%q chart: %v", tc.status, view.Texts())
		}
		if tc.status == "running" {
			click(t, view, tr("同步日志"))
			if m.connectorRuns == nil || m.connectorRuns.query != query.WorkbenchSyncQuery {
				t.Fatalf("log did not keep the running usage query")
			}
			runs, err := connectorCall[connectorItems[common.WorkbenchSyncRun]](m.live, "workbench.sync.list", m.connectorRuns.query)
			if err != nil || len(runs.Items) != 1 || runs.Items[0].ID != "active" || runs.Items[0].Status != "running" {
				t.Fatalf("filtered log: %+v, %v", runs, err)
			}
		}
	}
}
