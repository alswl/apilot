package services

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

func TestConnectorQueuedWriteAcrossFullRefresh(t *testing.T) {
	prepareDevelopmentConnector(t, "fixture")
	for _, tc := range []struct {
		scenario  string
		runStatus string
		wantState string
		send      bool
	}{
		{"pending", "success", common.WorkbenchOperationConfirmed, true},
		{"selective", "success", common.WorkbenchOperationNotExecuted, false},
		{"auth_resolve", "auth_required", common.WorkbenchOperationNotExecuted, false},
		{"reauthorized", "success", common.WorkbenchOperationNotExecuted, false},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			dir := t.TempDir()
			s, err := openService(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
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
			authorize := func(parent string) common.WorkbenchConnectorAuthorization {
				t.Helper()
				auth, err := s.StartWorkbenchConnectorAuthorization(common.WorkbenchConnectorLoginInput{ConnectorID: "fixture", ConnectionID: parent})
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
					t.Fatalf("authorization: %+v", auth)
				}
				return auth
			}
			auth := authorize("")
			saved, err := s.SaveWorkbenchConnectorConnection(ctx, common.WorkbenchConnectorSaveInput{
				AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
				Scopes: []common.WorkbenchConnectorSelection{{Config: map[string]any{"project": "PAY"}, WriteEnabled: true}},
			})
			if err != nil || len(saved.Scopes) != 1 {
				t.Fatalf("save: %+v %v", saved, err)
			}
			id := saved.Scopes[0].ScopeID
			store, err := s.managedConnectorStore()
			if err != nil {
				t.Fatal(err)
			}
			runAfter := func(previous string) common.WorkbenchSyncRun {
				t.Helper()
				var run *common.WorkbenchSyncRun
				wait(func() bool {
					run, err = store.WorkbenchConnectorLastRun(id)
					if err != nil {
						t.Fatal(err)
					}
					return run != nil && run.ID != previous && run.FinishedAt != nil
				})
				return *run
			}
			first := runAfter("")
			members, err := store.WorkbenchConnectorMembers(id)
			if err != nil || len(members) != 2 {
				t.Fatalf("initial members: %+v %v", members, err)
			}
			var a common.WorkbenchTask
			for _, member := range members {
				if member.SourceKey == "1" {
					a, err = s.WorkbenchTask(member.ID)
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			scope, err := store.WorkbenchConnectorScope(id)
			if err != nil || a.ID == "" || !scope.Config.WriteEnabled {
				t.Fatalf("writable A and scope: %+v %+v %v", a, scope, err)
			}
			patch := map[string]protocol.FieldValue{"title": protocol.Value(protocol.FieldText, "Queued A edit")}
			input := common.WorkbenchTaskWrite{RequestID: "queued-a", ConnectionID: id, SourceObjectID: a.ID, TargetVersion: a.TargetVersion, ConnectionVersion: a.ConnectionVersion, Fields: patch}
			binding := common.WorkbenchConnectorOperationBinding{
				Mutation: protocol.MutationParams{ScopeContext: scope.Context, OperationID: input.RequestID, SourceID: a.SourceKey, Number: a.NativeID,
					ExpectedVersion: a.NativeFields["source_version"], Patch: patch,
					Baseline: map[string]protocol.FieldValue{"title": protocol.Value(protocol.FieldText, a.Title)}},
				ConfigRevision: scope.ConfigRevision, MappingRevision: scope.MappingRevision, AuthGeneration: scope.AuthGeneration,
				PackageDigest: s.registeredConnector(scope.ConnectorID).release.PackageDigest,
			}
			op, inserted, err := s.store.(managedOperationStore).AdmitWorkbenchConnectorOperation(input, id, workbenchFingerprint(input), binding, nil)
			if err != nil || !inserted || op.Phase != common.WorkbenchOperationAccepted {
				t.Fatalf("queue: %+v %v", op, err)
			}
			const createID = "uncertain-create"
			if tc.scenario == "pending" {
				// A create with a lost response can have native evidence before
				// the corresponding local task ID is linked to the receipt.
				create := common.WorkbenchTaskWrite{RequestID: createID, ConnectionID: id, ConnectionVersion: a.ConnectionVersion, Title: "Existing B"}
				creation := binding
				creation.Mutation = protocol.MutationParams{ScopeContext: scope.Context, OperationID: createID, Create: patch}
				managed := s.store.(managedOperationStore)
				operations := s.store.(workbenchTaskOperationStore)
				if _, _, err := managed.AdmitWorkbenchConnectorOperation(create, id, workbenchFingerprint(create), creation, nil); err != nil {
					t.Fatal(err)
				}
				claimed, err := operations.ClaimWorkbenchTaskOperation(createID)
				if err != nil {
					t.Fatal(err)
				}
				receipt := claimed.Receipt
				receipt.SyncState, receipt.Reason = common.WorkbenchOperationNeedsReview, "Synthetic guarded B source reason"
				receipt.Evidence = &protocol.MutationEvidence{SourceID: "2", Number: "PAY-2"}
				if err := operations.AdvanceWorkbenchTaskOperation(createID, claimed.Phase, receipt.SyncState, receipt); err != nil {
					t.Fatal(err)
				}
			}
			entered, resume := make(chan struct{}), make(chan struct{})
			defer func() {
				select {
				case <-resume:
				default:
					close(resume)
				}
			}()
			var sent bool
			call := func(ctx context.Context, process *integrations.WorkbenchConnectorProcess, id, method string, params any, notify func(protocol.Message) error, guard func(func() error) error) (protocol.MutationResult, error) {
				return callWorkbenchConnectorGuarded[protocol.MutationResult](ctx, process, id, method, params, notify, func(send func() error) error {
					close(entered)
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-resume:
					}
					return guard(func() error {
						sent = true
						return send()
					})
				})
			}
			type completion struct {
				receipt common.WorkbenchTaskReceipt
				err     error
			}
			finished := make(chan completion, 1)
			go func() {
				receipt, err := s.runConnectorOperationWithCall(ctx, op, false, call)
				finished <- completion{receipt, err}
			}()
			select {
			case <-entered:
			case result := <-finished:
				t.Fatalf("never reached dispatch: %+v %v", result.receipt, result.err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			fixture := []byte(`{"verification_case":"` + tc.scenario + `"}`)
			if err := os.WriteFile(filepath.Join(dir, "connectors", "fixture", "fixture.json"), fixture, 0600); err != nil {
				t.Fatal(err)
			}
			if tc.scenario == "reauthorized" {
				authorize(saved.ConnectionID)
				current, err := store.WorkbenchConnectorScope(id)
				if err != nil || current.AuthGeneration == scope.AuthGeneration {
					t.Fatalf("expected a new authorization generation: %+v %v", current, err)
				}
			} else if _, err := s.StartWorkbenchConnectorSync(saved.ConnectionID, true); err != nil {
				t.Fatal(err)
			}
			run := runAfter(first.ID)
			if run.Status != tc.runStatus {
				t.Fatalf("concurrent refresh: %+v", run)
			}
			if tc.scenario == "pending" {
				before, err := s.WorkbenchTask(a.ID)
				if err != nil || before.TargetVersion != a.TargetVersion || run.PendingVerificationCount == nil || *run.PendingVerificationCount != 1 {
					t.Fatalf("expected unchanged A and pending B: %+v %+v %v", before, run, err)
				}
			}
			if tc.scenario == "pending" {
				snapshot, err := s.WorkbenchSyncDetails(id)
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, receipt := range snapshot.PendingWrites {
					if receipt.RequestID == createID {
						found = true
						if receipt.Evidence != nil || receipt.Reason != "" || receipt.Conflict != nil {
							t.Errorf("sync aggregate disclosed evidence for a pending member: %+v", receipt)
						}
					}
				}
				if !found {
					t.Error("sync aggregate omitted the visible creation receipt")
				}
				for _, inspect := range []func() (common.WorkbenchTaskReceipt, error){
					func() (common.WorkbenchTaskReceipt, error) { return s.WorkbenchTaskOperationReceipt(createID) },
					func() (common.WorkbenchTaskReceipt, error) { return s.ReconcileWorkbenchTaskOperation(ctx, createID) },
				} {
					receipt, err := inspect()
					if err != nil || receipt.SyncState != common.WorkbenchOperationNeedsReview || receipt.Evidence != nil || receipt.Reason != "" {
						t.Errorf("individual pending creation receipt: %+v %v", receipt, err)
					}
				}
			}
			close(resume)
			select {
			case result := <-finished:
				if result.err != nil || result.receipt.SyncState != tc.wantState || sent != tc.send {
					t.Fatalf("queued A after %s: state=%s sent=%v reason=%q err=%v", tc.scenario, result.receipt.SyncState, sent, result.receipt.Reason, result.err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			trace, err := os.ReadFile(filepath.Join(dir, "connectors", "fixture", "requests.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(trace, []byte(`"method":"tasks.reconcile"`)) {
				t.Fatal("reconciliation reached the connector while B was pending")
			}
			mutations := bytes.Count(trace, []byte(`"method":"tasks.mutate"`))
			if (tc.send && mutations != 1) || (!tc.send && mutations != 0) {
				t.Fatalf("unexpected real mutation count: %d", mutations)
			}
			if tc.send {
				updated, err := s.WorkbenchTask(a.ID)
				if err != nil || updated.Title != "Queued A edit" {
					t.Fatalf("queued write did not publish A: %+v %v", updated, err)
				}
			}
		})
	}
}
