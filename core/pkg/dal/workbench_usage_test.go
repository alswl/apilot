package dal

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

func TestWorkbenchUsageMigrationRollbackAndUTCWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apilot.db")
	ctx := t.Context()
	old, err := openAtSchema(path, 26)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(db *Store, query string, args ...any) {
		t.Helper()
		if _, err := db.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	scope := common.WorkbenchConversationScope{Context: "workbench"}
	conversation, err := old.CreateWorkbenchConversation(ctx, scope, 100)
	if err != nil {
		t.Fatal(err)
	}
	exec(old, "INSERT INTO workbench_connector_connections(id,connector_id,endpoint_ref,account_ref) VALUES('p','fixture','endpoint','account')")
	exec(old, "INSERT INTO workbench_connections(id,version,config,attempts,connector_connection_id,scope_ref) VALUES('s',1,'{}','[]','p','ref')")
	exec(old, `INSERT INTO workbench_sync_runs(id,scope_id,trigger,mode,status,started_at,duration_ms,usage_complete,requests)
		VALUES('previous','s','manual','delta','success','2026-11-20T00:00:00Z',0,1,0)`)
	exec(old, "CREATE TABLE workbench_usage_coverage (collision INTEGER)")
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	if failed, err := Open(path); err == nil {
		failed.Close()
		t.Fatal("expected schema 027 collision")
	}
	old, err = openAtSchema(path, 26)
	if err != nil {
		t.Fatal("failed migration advanced schema version", err)
	}
	var count int
	if err := old.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='workbench_usage_model_requests'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed migration left a partial table: %d %v", count, err)
	}
	exec(old, "DROP TABLE workbench_usage_coverage")
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	now := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	q := common.WorkbenchUsageQuery{View: "models", WorkbenchSyncQuery: common.WorkbenchSyncQuery{Limit: 50}}
	get := func(from, to time.Time) common.WorkbenchUsage {
		t.Helper()
		got, err := db.WorkbenchUsage(ctx, q, from, to)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	previous := get(now, now.AddDate(0, 0, 1))
	if previous.Coverage != "none" || previous.Totals.Requests != nil || len(previous.Groups) != 0 {
		t.Fatal("migration invented historical usage")
	}
	if _, err := db.WorkbenchConversation(ctx, scope, conversation.ID, 0, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WorkbenchSyncRun("previous"); err != nil {
		t.Fatal(err)
	}

	exec(db, "UPDATE workbench_usage_coverage SET model_capture_since_ms=? WHERE id=1", now.UnixMilli())
	reserve := func(id string, at time.Time, model, conversationID string) {
		t.Helper()
		if err := db.ReserveWorkbenchUsage(ctx, id, at.UnixMilli(), "fixture", model, "assistant_reply", conversationID); err != nil {
			t.Fatal(err)
		}
	}
	finish := func(id, dispatch string, input *int64) {
		t.Helper()
		if err := db.FinishWorkbenchUsage(ctx, id, now.UnixMilli(), common.WorkbenchProviderUsage{Dispatch: dispatch, Outcome: "success", Input: input}); err != nil {
			t.Fatal(err)
		}
	}
	zero := int64(0)
	reserve("boundary", now, "a", conversation.ID)
	finish("boundary", "confirmed", &zero)
	reserve("pending", now.Add(time.Hour), "b", "")
	reserve("not-sent", now.Add(time.Hour), "c", "")
	finish("not-sent", "not_sent", nil)
	reserve("exclusive-end", now.AddDate(0, 0, 2), "c", "")
	finish("exclusive-end", "confirmed", nil)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}

	q.Limit = 1
	q.Offset = 1
	models := get(now.AddDate(0, 0, -1), now.AddDate(0, 0, 2))
	if len(models.Days) != 3 || models.TotalGroups != 2 || models.Groups[0].Model != "b" ||
		models.Coverage != "partial" || models.Days[0].Metrics.Requests != nil ||
		*models.Days[1].Metrics.Requests != 1 || *models.Days[1].Metrics.InputTokens.Total != 0 ||
		models.Days[1].Metrics.InputTokens.Known != 1 || *models.Days[1].Metrics.DispatchUnknown != 1 ||
		*models.Days[2].Metrics.Requests != 0 || models.Days[2].Metrics.InputTokens.Total != nil {
		t.Fatalf("wrong day or pagination results: %+v", models)
	}

	exec(db, `INSERT INTO workbench_sync_runs(id,scope_id,trigger,mode,status,started_at,usage_complete,requests)
		VALUES('partial','s','manual','delta','failed','2026-11-20T23:59:59.999999999Z',0,5),
		      ('outside','s','manual','delta','success','2026-11-21T00:00:00Z',1,6)`)
	q = common.WorkbenchUsageQuery{View: "sync", GroupBy: "scope", WorkbenchSyncQuery: common.WorkbenchSyncQuery{
		Limit: 50, ConnectionID: "p", ScopeID: "s", Mode: "delta",
	}}
	sync := get(now, now.AddDate(0, 0, 1))
	metrics := sync.Totals
	if len(sync.Groups) != 1 || sync.Groups[0].ScopeID != "s" || metrics.Sync.Runs != 2 ||
		metrics.Sync.Success != 1 || metrics.Sync.Failed != 1 || metrics.Sync.PartialRuns != 1 ||
		metrics.Sync.RequestsKnownRuns != 1 || *metrics.Requests != 0 || metrics.Sync.DurationMS.Known != 1 ||
		*metrics.Sync.DurationMS.Total != 0 {
		t.Fatalf("incorrect sync totals: %+v", metrics.Sync)
	}
	q.Status = "failed"
	failed := get(now, now.AddDate(0, 0, 1)).Totals
	if failed.Sync.Runs != 1 || failed.Requests != nil || failed.Sync.DurationMS.Total != nil {
		t.Fatalf("missing values were reported as zero: %+v", failed)
	}
}
