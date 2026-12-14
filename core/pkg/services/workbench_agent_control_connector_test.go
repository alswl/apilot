package services

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

func TestWorkbenchAgentControlConnectorPartial(t *testing.T) {
	prepareDevelopmentConnector(t, "github-issues")
	manifest := os.Getenv("APILOT_DEV_CONNECTOR_MANIFEST")
	t.Setenv("APILOT_DEV_CONNECTOR_MANIFEST", "")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	s, err := openService(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	namespace := filepath.Join(dir, "connectors", "github-issues")
	if err = os.MkdirAll(namespace, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(manifest))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := integrations.LoadWorkbenchConnectorPackage(filepath.Join(root, filepath.Base(manifest)), root)
	if err != nil {
		t.Fatal(err)
	}
	process := integrations.NewWorkbenchConnectorProcess(pkg, namespace)
	defer process.Close()
	desc, err := process.Describe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	release := common.WorkbenchConnectorRelease{ConnectorID: "github-issues", ReleaseVersion: pkg.Manifest.ReleaseVersion, ProtocolVersion: 1, PackageDigest: pkg.Digest}
	s.managedConnectors.Store(release.ConnectorID, &managedConnectorRelease{process: process, release: release, description: desc})
	if err := s.store.(interface {
		RegisterWorkbenchPluginRelease(string, *common.WorkbenchConnectorRelease) error
	}).RegisterWorkbenchPluginRelease(s.managedPluginID(release.ConnectorID), &release); err != nil {
		t.Fatal(err)
	}
	configure := func(config string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(namespace, "fixture.json"), []byte(config), 0600); err != nil {
			t.Fatal(err)
		}
	}
	configure(`{"reject_write_task":"PAY-2","lose_write_task":"OPS-1"}`)
	wait := func(f func() bool) {
		t.Helper()
		for !f() {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(15 * time.Millisecond):
			}
		}
	}
	auth, err := s.StartWorkbenchConnectorAuthorization(common.WorkbenchConnectorLoginInput{ConnectorID: "github-issues"})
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
		t.Fatalf("fixture authorization: %s", auth.Status)
	}
	saved, err := s.SaveWorkbenchConnectorConnection(ctx, common.WorkbenchConnectorSaveInput{
		AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
		Scopes: []common.WorkbenchConnectorSelection{
			{Config: map[string]any{"project": "PAY"}, WriteEnabled: true},
			{Config: map[string]any{"project": "OPS"}, WriteEnabled: true},
		},
	})
	if err != nil || len(saved.Scopes) != 2 {
		t.Fatalf("fixture scopes: %+v %v", saved, err)
	}
	store, err := s.managedConnectorStore()
	if err != nil {
		t.Fatal(err)
	}
	objects := map[string]string{}
	wait(func() bool {
		for _, scope := range saved.Scopes {
			members, err := store.WorkbenchConnectorMembers(scope.ScopeID)
			if err != nil {
				t.Fatal(err)
			}
			for _, member := range members {
				objects[member.NativeID] = member.ID
			}
		}
		return len(objects) == 4
	})
	ids := []string{objects["PAY-1"], objects["PAY-2"], objects["OPS-1"]}
	d, err := s.CreateWorkbenchAgentDelegation(ids)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := s.WorkbenchAgentAccess(d)
	if err != nil {
		t.Fatal(err)
	}
	var actions []common.WorkbenchAgentStateAction
	for _, id := range ids {
		actions = append(actions, common.WorkbenchAgentStateAction{ObjectID: id, State: "done"})
	}
	p, err := agent.Propose(ctx, "batch", actions)
	if err != nil || p.Proposal.Impact != "high" || p.Proposal.CumulativeWrites != 3 {
		t.Fatalf("batch: %+v %v", p, err)
	}
	if _, err = s.DecideWorkbenchAgentProposal(ctx, d, "batch", p.Proposal.Digest, true); err != nil {
		t.Fatal(err)
	}
	var result common.WorkbenchAgentControlResult
	wait(func() bool {
		result, err = s.WorkbenchAgentProposal(d, "batch")
		if err != nil {
			t.Fatal(err)
		}
		return result.Outcomes[0].Status == "succeeded" && result.Outcomes[1].Status == "failed" &&
			result.Outcomes[2].Phase == common.WorkbenchOperationNeedsReview
	})
	logCounts := func(mutate, reconcile int) {
		t.Helper()
		log, err := os.ReadFile(filepath.Join(namespace, "requests.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		m, r := bytes.Count(log, []byte(`"method":"tasks.mutate"`)), bytes.Count(log, []byte(`"method":"tasks.reconcile"`))
		if m != mutate || r != reconcile {
			t.Fatalf("RPC count: mutate=%d reconcile=%d", m, r)
		}
	}
	logCounts(3, 0)
	if _, err = agent.Propose(ctx, "batch", actions); err != nil {
		t.Fatal(err)
	}
	logCounts(3, 0)
	result, err = s.ReconcileWorkbenchAgentProposal(ctx, d, "batch")
	if err != nil || result.Outcomes[2].Status != "succeeded" {
		t.Fatalf("readback: %+v %v", result, err)
	}
	logCounts(3, 1)
	t.Log("Connector batch: success, rejection and lost response; explicit readback settled the pending item with no mutation replay")
	configure(`{"read_only_task":"OPS-2"}`)
	readOnly, err := s.CreateWorkbenchAgentDelegation([]string{objects["OPS-2"]})
	if err != nil {
		t.Fatal(err)
	}
	access, err := s.WorkbenchAgentAccess(readOnly)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = access.Propose(ctx, "capability-denied", []common.WorkbenchAgentStateAction{{ObjectID: objects["OPS-2"], State: "done"}}); err == nil || common.ProtocolError(err).Code != "FORBIDDEN" {
		t.Fatalf("read-only metadata should deny task action: %v", err)
	}
	logCounts(3, 1)
	t.Log("missing per-object Connector action denied before mutation")

}
