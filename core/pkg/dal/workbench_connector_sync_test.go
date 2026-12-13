package dal

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
)

func TestWorkbenchConnectorSyncRejectsOlderSnapshot(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	parent := common.WorkbenchConnectorConnection{ID: "parent", ConnectorID: "fixture", EndpointRef: "fixture.local", AccountRef: "account"}
	saved, err := store.SaveWorkbenchConnectorConnection(parent, []common.WorkbenchConnectorNewScope{{ID: "scope", Label: "PAY", Context: protocol.ScopeContext{
		ScopeRef: "PAY", EndpointConfig: []byte("{}"), ScopeConfig: []byte(`{"project":"PAY"}`), EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
	}}})
	if err != nil || len(saved.Scopes) != 1 {
		t.Fatalf("save: %+v %v", saved, err)
	}
	release := common.WorkbenchConnectorRelease{ConnectorID: parent.ConnectorID, ReleaseVersion: "0.1.0", ProtocolVersion: 1, PackageDigest: "hash"}
	if err := store.RegisterWorkbenchPluginRelease("fixture", &release); err != nil {
		t.Fatal(err)
	}
	scope, err := store.WorkbenchConnectorScope("scope")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	finish := now.Add(time.Millisecond)
	run := common.WorkbenchSyncRun{ID: "run", ScopeID: scope.ScopeID, Trigger: "manual", Mode: "full", Status: "running", StartedAt: now}
	if _, err := store.StartWorkbenchConnectorRun(run); err != nil {
		t.Fatal(err)
	}
	commit := common.WorkbenchConnectorSyncCommit{Scope: scope, Run: run, Release: release, PluginID: "fixture", Checkpoint: "new",
		Records: map[string]common.WorkbenchTask{"1": {ConnectionID: scope.ScopeID, SourceKey: "1", Title: "Old observation", State: "open"}}}
	commit.Run.Status, commit.Run.FinishedAt = "success", &finish
	confirmed := now.Add(500 * time.Microsecond)
	if err := store.RecordWorkbenchIfVersion(scope.Config, nil, nil, []common.WorkbenchTask{{
		ID: "confirmed-task", ConnectionID: scope.ScopeID, SourceKey: "1", Title: "Confirmed write", State: "done",
	}}, &confirmed, scope.SnapshotVersion); err != nil {
		t.Fatal(err)
	}
	if err := store.CommitWorkbenchConnectorSync(commit); err == nil || common.ProtocolError(err).Code != "STALE_REVISION" {
		t.Fatalf("stale sync commit: %v", err)
	}
	after, err := store.WorkbenchConnectorScope("scope")
	if err != nil || after.Checkpoint != "" || after.LastFullSuccess != nil || after.SnapshotVersion != scope.SnapshotVersion+1 ||
		after.LastSuccess == nil || !after.LastSuccess.Equal(confirmed) {
		t.Fatalf("progress changed: %+v %v", after, err)
	}
	tasks, err := store.WorkbenchConnectorMembers("scope")
	if err != nil || len(tasks) != 1 || tasks[0].ID != "confirmed-task" || tasks[0].Title != "Confirmed write" || tasks[0].State != "done" {
		t.Fatalf("confirmed write changed: %+v %v", tasks, err)
	}
}

func TestWorkbenchConnectorBackoffMatchesBucketsAndScopes(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	parent := common.WorkbenchConnectorConnection{ID: "parent", ConnectorID: "fixture", EndpointRef: "fixture.local", AccountRef: "account"}
	var scopes []common.WorkbenchConnectorNewScope
	for _, id := range []string{"pay", "ops"} {
		scopes = append(scopes, common.WorkbenchConnectorNewScope{ID: id, Label: id, Context: protocol.ScopeContext{
			ScopeRef: id, EndpointConfig: []byte("{}"), ScopeConfig: []byte("{}"), EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
		}})
	}
	if _, err := store.SaveWorkbenchConnectorConnection(parent, scopes); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, sample := range []struct {
		bucket, scope string
		delay         time.Duration
	}{{"read", "ops", time.Minute}, {"other", "pay", time.Hour}, {"scope:read", "ops", 2 * time.Hour}} {
		run := common.WorkbenchSyncRun{ID: sample.bucket, ScopeID: sample.scope, Trigger: "manual", Mode: "full", Status: "running", StartedAt: now}
		if _, err := store.StartWorkbenchConnectorRun(run); err != nil {
			t.Fatal(err)
		}
		retry := now.Add(sample.delay)
		run.Status, run.ErrorKind, run.RateLimitBucket, run.RetryAt = "failed", "rate_limited", sample.bucket, &retry
		if err := saveConnectorRunForTest(store, run); err != nil {
			t.Fatal(err)
		}
	}
	for _, sample := range []struct {
		scope, bucket string
		delay         time.Duration
	}{{"pay", "read", time.Minute}, {"ops", "read", 2 * time.Hour}, {"pay", "other", time.Hour}, {"pay", "READ", 0}} {
		at, err := store.WorkbenchConnectorBackoff(parent.ID, sample.scope, []string{sample.bucket})
		if err != nil || (sample.delay == 0 && at != nil) || (sample.delay != 0 && (at == nil || !at.Equal(now.Add(sample.delay)))) {
			t.Fatalf("backoff %s/%s: %v, %v", sample.scope, sample.bucket, at, err)
		}
	}
}

func saveConnectorRunForTest(store *Store, run common.WorkbenchSyncRun) error {
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := finishConnectorRun(tx, run); err != nil {
		return err
	}
	return tx.Commit()
}

func TestWorkbenchConnectorFailedSyncDoesNotPublishHidden(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	parent := common.WorkbenchConnectorConnection{ID: "parent", ConnectorID: "fixture", EndpointRef: "endpoint", AccountRef: "account"}
	_, err = store.SaveWorkbenchConnectorConnection(parent, []common.WorkbenchConnectorNewScope{{ID: "scope", Label: "scope", Context: protocol.ScopeContext{ScopeRef: "scope", EndpointConfig: []byte("{}"), ScopeConfig: []byte("{}"), EndpointSchemaVersion: 1, ScopeSchemaVersion: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	release := common.WorkbenchConnectorRelease{ConnectorID: "fixture", ReleaseVersion: "0.1.0", ProtocolVersion: 1, PackageDigest: "hash"}
	if err := store.RegisterWorkbenchPluginRelease("fixture", &release); err != nil {
		t.Fatal(err)
	}
	scope, err := store.WorkbenchConnectorScope("scope")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.RecordWorkbenchIfVersion(scope.Config, nil, nil, []common.WorkbenchTask{{ID: "task", ConnectionID: "scope", SourceKey: "1", Title: "Retained", State: "open"}}, &now, scope.SnapshotVersion); err != nil {
		t.Fatal(err)
	}
	scope, err = store.WorkbenchConnectorScope("scope")
	if err != nil {
		t.Fatal(err)
	}
	run := common.WorkbenchSyncRun{ID: "failed", ConnectorVersion: release.ReleaseVersion, ScopeID: "scope", Trigger: "manual", Mode: "full", Status: "running", StartedAt: now}
	if _, err := store.StartWorkbenchConnectorRun(run); err != nil {
		t.Fatal(err)
	}
	run.Status = "failed"
	run.ErrorKind = "temporary"
	run.FailedStage = "read"
	run.Diagnostic = "fixture_source_unavailable"
	run.FinishedAt = &now
	commit := common.WorkbenchConnectorSyncCommit{Scope: scope, Run: run, Release: release, PluginID: "fixture", Hidden: map[string]bool{"1": true}}
	if err := store.FinishWorkbenchConnectorFailure(commit); err != nil {
		t.Fatal(err)
	}
	upgraded := release
	upgraded.ReleaseVersion = "0.2.0"
	if err := store.RegisterWorkbenchPluginRelease("fixture", &upgraded); err != nil {
		t.Fatal(err)
	}
	saved, err := store.WorkbenchSyncRun(run.ID)
	if err != nil || saved.ConnectorVersion != release.ReleaseVersion || saved.Diagnostic != run.Diagnostic ||
		saved.FailedStage != run.FailedStage || saved.ErrorKind != run.ErrorKind {
		t.Fatalf("historical failure: %+v %v", saved, err)
	}
	tasks, err := store.WorkbenchConnectorMembers("scope")
	if err != nil || len(tasks) != 1 || tasks[0].Title != "Retained" {
		t.Fatalf("tasks: %+v %v", tasks, err)
	}
}

func TestWorkbenchConnectorVerificationMigrationAndAtomicity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	store, err := openAtSchema(path, 19)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	parent := common.WorkbenchConnectorConnection{ID: "parent", ConnectorID: "fixture", EndpointRef: "endpoint", AccountRef: "account"}
	_, err = store.SaveWorkbenchConnectorConnection(parent, []common.WorkbenchConnectorNewScope{{
		ID: "scope", Label: "Scope", Context: protocol.ScopeContext{ScopeRef: "scope", EndpointConfig: []byte("{}"),
			ScopeConfig: []byte("{}"), EndpointSchemaVersion: 1, ScopeSchemaVersion: 1},
	}})
	if err != nil {
		t.Fatal(err)
	}
	release := common.WorkbenchConnectorRelease{ConnectorID: "fixture", ReleaseVersion: "0.1.0", ProtocolVersion: 1, PackageDigest: "hash"}
	if err := store.RegisterWorkbenchPluginRelease("fixture", &release); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	task := common.WorkbenchTask{ID: "b", ConnectionID: "scope", SourceKey: "2", Title: "B", State: "open",
		NativeID: "source-2", NativeFields: map[string]string{"secret": "protected"}}
	scope, err := store.WorkbenchConnectorScope("scope")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordWorkbenchIfVersion(scope.Config, nil, nil, []common.WorkbenchTask{task}, &now, scope.SnapshotVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("UPDATE workbench_connections SET access_state='available' WHERE id='scope'"); err != nil {
		t.Fatal(err)
	}
	if err := store.PutWorkbenchAnnotation(task.ID, "note", "keep"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO workbench_sync_runs(id,scope_id,trigger,mode,status,started_at)
		VALUES('historical','scope','manual','full','success',?)`, formatWorkbenchTime(&now)); err != nil {
		t.Fatal(err)
	}
	reopen := func() {
		t.Helper()
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		store, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	reopen()
	historical, err := store.WorkbenchSyncRun("historical")
	if err != nil || historical.PendingVerificationCount != nil {
		t.Fatalf("historical count: %+v %v", historical, err)
	}
	visible, err := store.WorkbenchObject(task.ID)
	if err != nil || visible.SourceVerificationPending || visible.NativeID != task.NativeID {
		t.Fatalf("pre-upgrade member: %+v %v", visible, err)
	}

	commit := func(id, mode string, records map[string]common.WorkbenchTask, pending map[string]bool, start bool) error {
		t.Helper()
		scope, err := store.WorkbenchConnectorScope("scope")
		if err != nil {
			t.Fatal(err)
		}
		run := common.WorkbenchSyncRun{ID: id, ScopeID: "scope", Trigger: "manual", Mode: mode, Status: "running", StartedAt: now}
		if start {
			if _, err := store.StartWorkbenchConnectorRun(run); err != nil {
				t.Fatal(err)
			}
		}
		run.Status, run.FinishedAt = "success", &now
		return store.CommitWorkbenchConnectorSync(common.WorkbenchConnectorSyncCommit{
			Scope: scope, Run: run, Release: release, PluginID: "fixture", Checkpoint: id, Records: records, Pending: pending,
		})
	}
	readPage := func() common.WorkbenchPage {
		t.Helper()
		page, err := store.WorkbenchPage(common.WorkbenchQuery{ScopeID: "scope", Limit: 1})
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != task.ID {
			t.Fatalf("member identity: %+v %v", page, err)
		}
		return page
	}
	initial := readPage()
	flags := map[string]bool{"2": true}
	stale, err := store.WorkbenchConnectorScope("scope")
	if err != nil {
		t.Fatal(err)
	}
	staleRun := common.WorkbenchSyncRun{ID: "stale-auth", ScopeID: "scope", Trigger: "manual", Mode: "full", Status: "running", StartedAt: now}
	if _, err := store.StartWorkbenchConnectorRun(staleRun); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("UPDATE workbench_connector_connections SET auth_generation=auth_generation+1 WHERE id='parent'"); err != nil {
		t.Fatal(err)
	}
	staleRun.Status, staleRun.FinishedAt = "success", &now
	err = store.CommitWorkbenchConnectorSync(common.WorkbenchConnectorSyncCommit{
		Scope: stale, Run: staleRun, Release: release, PluginID: "fixture", Pending: flags,
	})
	if err == nil || common.ProtocolError(err).Code != "STALE_REVISION" {
		t.Fatalf("stale authorization published: %v", err)
	}
	if err := commit("missing-run", "full", nil, flags, false); err == nil {
		t.Fatal("expected publication rollback when the run cannot finish")
	}
	if page := readPage(); page.Revision != initial.Revision || page.Items[0].SourceVerificationPending {
		t.Fatalf("rollback leaked pending state: %+v", page)
	}

	if err := commit("pending", "full", nil, flags, true); err != nil {
		t.Fatal(err)
	}
	reopen()
	pendingPage := readPage()
	if pendingPage.Revision <= initial.Revision || !pendingPage.Items[0].SourceVerificationPending || pendingPage.Items[0].NativeID != "" {
		t.Fatalf("pending after restart: %+v", pendingPage)
	}
	pendingRun, err := store.WorkbenchSyncRun("pending")
	if err != nil || pendingRun.Changed != 0 || pendingRun.PendingVerificationCount == nil || *pendingRun.PendingVerificationCount != 1 {
		t.Fatalf("pending run: %+v %v", pendingRun, err)
	}
	newTask := task
	newTask.Title = "Delta cannot clear B"
	if err := commit("delta", "delta", map[string]common.WorkbenchTask{"2": newTask}, nil, true); err != nil {
		t.Fatal(err)
	}
	if page := readPage(); page.Revision != pendingPage.Revision || page.Items[0].Title != task.Title || !page.Items[0].SourceVerificationPending {
		t.Fatalf("unexpected pending update from delta: %+v", page)
	}
	if err := commit("verified", "full", map[string]common.WorkbenchTask{"2": task}, nil, true); err != nil {
		t.Fatal(err)
	}
	verifiedRun, err := store.WorkbenchSyncRun("verified")
	if err != nil || verifiedRun.Changed != 0 || verifiedRun.PendingVerificationCount == nil || *verifiedRun.PendingVerificationCount != 0 {
		t.Fatalf("verified run: %+v %v", verifiedRun, err)
	}
	if page := readPage(); page.Revision <= pendingPage.Revision || page.Items[0].SourceVerificationPending || page.Items[0].NativeID != task.NativeID {
		t.Fatalf("identical B did not recover: %+v", page)
	}
	notes, err := store.WorkbenchAnnotations(task.ID)
	if err != nil || len(notes) != 1 || notes[0].ID != "note" || notes[0].Body != "keep" {
		t.Fatalf("annotation: %+v %v", notes, err)
	}
}
