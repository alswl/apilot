package services

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

func TestConnectorLateCreateKeepsPendingEvidencePrivate(t *testing.T) {
	prepareDevelopmentConnector(t, "fixture")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	dir := t.TempDir()
	s, err := openService(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	namespace := filepath.Join(dir, "connectors", "fixture")
	configure := func(data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(namespace, "fixture.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(namespace, 0700); err != nil {
		t.Fatal(err)
	}
	configure(`{"verification_case":"pending"}`)
	wait := func(check func() bool) {
		t.Helper()
		for !check() {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(15 * time.Millisecond):
			}
		}
	}
	auth, err := s.StartWorkbenchConnectorAuthorization(common.WorkbenchConnectorLoginInput{ConnectorID: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	wait(func() bool {
		auth, err = s.WorkbenchConnectorAuthorization(auth.ID)
		if err != nil {
			t.Fatal(err)
		}
		return auth.Status != "waiting"
	})
	if auth.Status != "authorized" {
		t.Fatalf("authorization status %s", auth.Status)
	}
	saved, err := s.SaveWorkbenchConnectorConnection(ctx, common.WorkbenchConnectorSaveInput{
		AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
		Scopes: []common.WorkbenchConnectorSelection{{Config: map[string]any{"project": "PAY"}, WriteEnabled: true}},
	})
	if err != nil || len(saved.Scopes) != 1 {
		t.Fatalf("connect fixture: %+v %v", saved, err)
	}
	scopeID := saved.Scopes[0].ScopeID
	store, err := s.managedConnectorStore()
	if err != nil {
		t.Fatal(err)
	}
	var previous string
	waitRun := func(count int) {
		t.Helper()
		wait(func() bool {
			run, err := store.WorkbenchConnectorLastRun(scopeID)
			if err != nil {
				t.Fatal(err)
			}
			if run == nil || run.ID == previous || run.FinishedAt == nil {
				return false
			}
			if run.Status != "success" || run.PendingVerificationCount == nil || *run.PendingVerificationCount != count {
				t.Fatalf("expected successful full sync with %d pending: %+v", count, run)
			}
			previous = run.ID
			return true
		})
	}
	waitRun(0)
	members, err := store.WorkbenchConnectorMembers(scopeID)
	if err != nil || len(members) != 1 || members[0].SourceKey != "1" {
		t.Fatalf("expected only A initially: %+v %v", members, err)
	}
	scope, err := store.WorkbenchConnectorScope(scopeID)
	if err != nil {
		t.Fatal(err)
	}
	configure(`{"verification_case":"baseline","write_result":"late_create"}`)
	release := filepath.Join(namespace, "verification-release")
	defer func() { _ = os.WriteFile(release, nil, 0600) }()
	input := common.WorkbenchTaskWrite{RequestID: "late-create", ConnectionID: scopeID,
		ConnectionVersion: scope.Config.Version, Title: "Created B"}
	if receipt, err := s.SubmitWorkbenchTaskOperation(input); err != nil {
		t.Fatalf("submit creation: %+v %v", receipt, err)
	}
	operations := s.store.(workbenchTaskOperationStore)
	load := func() common.WorkbenchTaskOperation {
		t.Helper()
		op, err := operations.WorkbenchTaskOperation(input.RequestID)
		if err != nil {
			t.Fatal(err)
		}
		return op
	}
	wait(func() bool {
		op := load()
		return op.Phase == common.WorkbenchOperationDispatching && op.Receipt.SourceObjectID == "" &&
			op.Receipt.Evidence != nil && op.Receipt.Evidence.SourceID == "2"
	})
	if _, err := s.StartWorkbenchConnectorSync(saved.ConnectionID, true); err != nil {
		t.Fatal(err)
	}
	waitRun(0)
	members, err = store.WorkbenchConnectorMembers(scopeID)
	if err != nil || len(members) != 2 {
		t.Fatalf("created B missing from full sync: %+v %v", members, err)
	}
	configure(`{"verification_case":"pending"}`)
	if _, err := s.StartWorkbenchConnectorSync(saved.ConnectionID, true); err != nil {
		t.Fatal(err)
	}
	waitRun(1)
	if err := os.WriteFile(release, nil, 0600); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return load().Phase == common.WorkbenchOperationNeedsReview })
	if receipt := load().Receipt; receipt.SourceObjectID != "" || receipt.Evidence == nil || receipt.Evidence.SourceID != "2" {
		t.Errorf("late settlement lost the internal pending member association: %+v", receipt)
	}

	assertRestricted := func(receipt common.WorkbenchTaskReceipt, err error) {
		t.Helper()
		if err != nil || receipt.RequestID != input.RequestID || receipt.ConnectionID != scopeID ||
			receipt.SyncState != common.WorkbenchOperationNeedsReview || receipt.SourceObjectID != "" ||
			receipt.Conflict != nil || receipt.Evidence != nil || receipt.Reason != "" {
			t.Errorf("pending public receipt is not restricted: %+v %v", receipt, err)
		}
	}
	assertRestricted(s.WorkbenchTaskOperationReceipt(input.RequestID))
	assertRestricted(s.SubmitWorkbenchTaskOperation(input))
	assertRestricted(s.ReconcileWorkbenchTaskOperation(ctx, input.RequestID))
	snapshot, err := s.WorkbenchSyncDetails(scopeID)
	if err != nil || len(snapshot.PendingWrites) != 1 {
		t.Fatalf("expected the queued receipt in the sync aggregate: %+v %v", snapshot.PendingWrites, err)
	}
	assertRestricted(snapshot.PendingWrites[0], nil)
	trace, err := os.ReadFile(filepath.Join(namespace, "requests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if mutations, reconciles := bytes.Count(trace, []byte(`"method":"tasks.mutate"`)), bytes.Count(trace, []byte(`"method":"tasks.reconcile"`)); mutations != 1 || reconciles != 0 {
		t.Errorf("pending connector RPC counts: mutate=%d reconcile=%d", mutations, reconciles)
	}

	configure(`{"verification_case":"present"}`)
	if _, err := s.StartWorkbenchConnectorSync(saved.ConnectionID, true); err != nil {
		t.Fatal(err)
	}
	waitRun(0)
	var id string
	for _, member := range members {
		if member.SourceKey == "2" {
			id = member.ID
		}
	}
	receipt, err := s.ReconcileWorkbenchTaskOperation(ctx, input.RequestID)
	if err != nil || id == "" || receipt.SourceObjectID != id || receipt.SyncState != common.WorkbenchOperationConfirmed {
		t.Fatalf("verified B did not settle the original create: %+v %v", receipt, err)
	}
	trace, err = os.ReadFile(filepath.Join(namespace, "requests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if mutations, reconciles := bytes.Count(trace, []byte(`"method":"tasks.mutate"`)), bytes.Count(trace, []byte(`"method":"tasks.reconcile"`)); mutations != 1 || reconciles != 1 {
		t.Fatalf("recovered connector RPC counts: mutate=%d reconcile=%d", mutations, reconciles)
	}
}
