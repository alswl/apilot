package dal

import (
	"path/filepath"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
)

func TestWorkbenchConversationMigrationAndLeaseFence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apilot.db")
	old, err := openAtSchema(path, 24)
	if err != nil {
		t.Fatal(err)
	}
	previous := common.WorkbenchBYOKConfigRecord{Provider: "fixture", Endpoint: "https://fixture.example", Model: "fixture", ConfigVersion: "synthetic-version", CredentialRef: "synthetic-ref"}
	if err := old.SaveWorkbenchBYOKConfig(previous); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got, err := db.WorkbenchBYOKConfig(); err != nil || got != previous {
		t.Fatal("migration altered preexisting provider configuration", err)
	}
	var version int
	if err := db.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != len(migrations) {
		t.Fatalf("expected schema %d, got %d: %v", len(migrations), version, err)
	}
	ctx := t.Context()
	scope := common.WorkbenchConversationScope{Context: "workbench"}
	if items, err := db.ListWorkbenchConversations(ctx, scope, "", 10, 0); err != nil || len(items) != 0 {
		t.Fatal("migration invented historic conversations", err)
	}
	c, err := db.CreateWorkbenchConversation(ctx, scope, 100)
	if err != nil {
		t.Fatal(err)
	}
	in := common.WorkbenchConversationSend{RequestID: "old", ClientID: "client"}
	run, created, err := db.AdmitWorkbenchConversationRequest(ctx, scope, c.ID, in, 100, 110)
	if err != nil || !created {
		t.Fatal("could not seed reply", err)
	}
	if _, err := db.FinishWorkbenchConversationRequest(ctx, scope, c.ID, common.WorkbenchConversationRequest{
		ID: run.ID, Revision: run.Revision, Status: "succeeded",
	}, 111, "question", "late reply", true); err != nil {
		t.Fatal(err)
	}
	r, err := db.WorkbenchConversationRequest(ctx, scope, c.ID, "old", "client", 1)
	if err != nil || r.Status != "interrupted" {
		t.Fatal("expired lease permitted a stale commit", err)
	}
	in.RequestID, in.ExpectedRevision = "current", 1
	run, created, err = db.AdmitWorkbenchConversationRequest(ctx, scope, c.ID, in, 112, 200)
	if err != nil || !created {
		t.Fatal("could not admit replacement after lease expiry", err)
	}
	claimed, err := db.FinishWorkbenchConversationRequest(ctx, scope, c.ID, common.WorkbenchConversationRequest{
		ID: run.ID, Revision: run.Revision, Status: "succeeded",
	}, 113, "first successful question", "committed reply", true)
	if err != nil || !claimed {
		t.Fatal("first successful exchange did not claim its title", err)
	}
	in.RequestID, in.ExpectedRevision = "interrupted", 2
	if _, created, err := db.AdmitWorkbenchConversationRequest(ctx, scope, c.ID, in, 115, 200); err != nil || !created {
		t.Fatal("could not seed interrupted request", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.RecoverWorkbenchConversationRequests(); err != nil {
		t.Fatal(err)
	}
	detail, err := reopened.WorkbenchConversation(ctx, scope, c.ID, 0, 10)
	if err != nil || len(detail.Turns) != 1 || detail.Turns[0].Reply != "committed reply" || detail.Conversation.TitlePending {
		t.Fatal("restart did not retain only the committed turn and title fallback", err)
	}
	r, err = reopened.WorkbenchConversationRequest(ctx, scope, c.ID, "interrupted", "client", 3)
	if err != nil || r.Status != "interrupted" || r.Code != "host_restarted" {
		t.Fatal("host recovery failed to interrupt pending reply", err)
	}
}
